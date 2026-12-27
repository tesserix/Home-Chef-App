package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/homechef/api/database"
	"github.com/homechef/api/models"
	"github.com/homechef/api/middleware"
	"github.com/homechef/api/services"
)

// The existing owner-only kitchen scope is enforced by the router. A status
// read never activates checkout or creates a Stripe account.
func kitchenStripeWorkspace(c *gin.Context, chef *models.ChefProfile, activate bool) bool {
	route := services.KitchenRoute(chef.ID)
	bound := services.IsKitchenRoute(chef.StripeAccountID)
	if !services.KitchenBound(chef.ID) && bound {
		route = chef.StripeAccountID
	}
	if !bound && services.OwnerProfileEligible(chef) {
		c.Header("Cache-Control", "no-store")
		if activate || c.Request.Method != http.MethodGet {
			c.AbortWithStatus(409)
			return true
		}
		actor, ok := middleware.GetUserID(c)
		if !ok || actor != chef.UserID {
			c.AbortWithStatus(403)
			return true
		}
		if !services.PaymentProviderActive(database.DB, chef.PayoutCountry, "stripe") {
			c.JSON(200, gin.H{"country": chef.PayoutCountry, "standalone":true, "liveBlocker":"provider_disabled"})
			return true
		}
		c.JSON(200, gin.H{"country":chef.PayoutCountry, "ownerSetup":true, "standalone":true,
			"kitchenId":chef.ID.String(), "accountId":chef.StripeAccountID, "kitchenName":chef.BusinessName})
		return true
	}
	if !activate && !bound && (!services.KitchenBound(chef.ID) || chef.Mode != models.ChefModeLive) {
		return false
	}
	c.Header("Cache-Control", "no-store")
	if c.Request.Method != http.MethodGet && !activate {
		c.JSON(409, gin.H{"error": "Use the existing Stripe account in payment settings"})
		return true
	}
	db := database.DB.WithContext(c.Request.Context())
	blocker := services.KitchenStripeStatus(c.Request.Context(), chef)
	if blocker == "" && (!services.KitchenLiveEnabled(db, chef.PayoutCountry, chef.ID, route) || !services.PaymentProviderActive(db, chef.PayoutCountry, "stripe")) {
		blocker = "provider_disabled"
	}
	ready := blocker == ""
	if !activate {
		c.JSON(200, gin.H{
			"country": chef.PayoutCountry, "standalone": true, "connected": bound,
			"directCharges": true, "directReady": ready, "liveAvailable": ready, "liveBlocker": blocker,
			"chargesEnabled": ready, "payoutsEnabled": ready, "detailsSubmitted": ready,
			"paymentProvider": chef.PaymentProvider,
		})
		return true
	}
	if !ready || c.Query("environment") != "live" || len(c.QueryArray("environment")) != 1 {
		c.JSON(409, gin.H{"error": "Check live account and webhook readiness", "liveBlocker": blocker})
		return true
	}
	result := db.Model(&models.ChefProfile{}).
		Where("id = ? AND mode = 'live' AND is_verified AND payout_country = ? AND COALESCE(stripe_account_id, '') = ?", chef.ID, chef.PayoutCountry, chef.StripeAccountID).
		Updates(map[string]any{"stripe_account_id": route, "payment_provider": "stripe",
			"stripe_charges_enabled": true, "stripe_payouts_enabled": true})
	if result.Error != nil || result.RowsAffected != 1 {
		c.JSON(409, gin.H{"error": "Refresh the kitchen before activation"})
		return true
	}
	services.LogAudit(c, "stripe.merchant.enabled", "chef", chef.ID.String(), nil, gin.H{"country": chef.PayoutCountry})
	c.JSON(200, gin.H{"paymentProvider": "stripe"})
	return true
}
