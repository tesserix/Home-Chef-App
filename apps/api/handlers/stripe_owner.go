package handlers

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/homechef/api/config"
	"github.com/homechef/api/database"
	"github.com/homechef/api/middleware"
	"github.com/homechef/api/models"
	"github.com/homechef/api/services"
	"gorm.io/gorm"
)

func (h *StripeConnectHandler) EnableOwnerStripe(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	actor, ok := middleware.GetUserID(c)
	owner, scoped := middleware.KitchenUserID(c)
	if !ok || !scoped || actor == uuid.Nil || actor != owner {
		c.AbortWithStatus(403)
		return
	}
	if secretMutationPaused(c) {
		return
	}
	var input struct {
		KitchenID uuid.UUID `json:"kitchenId"`
		Country string `json:"country"`
		Account string `json:"account"`
		Secret string `json:"secretKey"`
		Public string `json:"publishableKey"`
		Webhook string `json:"webhookSecret"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 4096))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF {
		c.AbortWithStatus(400)
		return
	}
	ctx := c.Request.Context()
	db := database.DB.WithContext(ctx)
	var chef models.ChefProfile
	if db.Where("user_id=? AND id=?", actor, input.KitchenID).First(&chef).Error != nil {
		c.AbortWithStatus(403)
		return
	}
	if !services.OwnerProfileEligible(&chef) || !services.PaymentProviderActive(db, chef.PayoutCountry, "stripe") {
		c.AbortWithStatus(409)
		return
	}
	keys := config.StripeCredentials{KeyID: input.Account, SecretKey: input.Secret, PublishableKey: input.Public, WebhookSecret: input.Webhook}
	if input.Country != chef.PayoutCountry || (chef.StripeAccountID != "" && chef.StripeAccountID != input.Account) ||
		!services.VerifyOwnerKeys(ctx, keys, input.Country) {
		c.AbortWithStatus(422)
		return
	}
	route := services.OwnerRoute(keys.KeyID)
	err := db.Transaction(func(tx *gorm.DB) error {
		result := tx.Model(&models.ChefProfile{}).
			Where("id=? AND user_id=? AND is_verified AND mode='live' AND payout_country=? AND COALESCE(stripe_account_id,'')=?",
				chef.ID, actor, input.Country, chef.StripeAccountID).
			Updates(map[string]any{"stripe_account_id":route, "payment_provider":"stripe", "stripe_charges_enabled":true, "stripe_payouts_enabled":true})
		if result.Error != nil || result.RowsAffected != 1 { return errors.New("kitchen changed") }
		if err := services.SaveOwnerKeys(tx, chef.ID, input.Country, keys); err != nil { return err }
		if !services.KitchenLiveEnabled(tx, input.Country, chef.ID, route) || !services.PaymentProviderActive(tx, input.Country, "stripe") {
			return errors.New("checkout unavailable")
		}
		return nil
	})
	if err != nil {
		c.AbortWithStatus(409)
		return
	}
	services.LogAudit(c, "stripe.merchant.enabled", "chef", chef.ID.String(), nil, gin.H{"country":input.Country})
	c.JSON(200, gin.H{"connected":true})
}
