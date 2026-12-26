package handlers

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/homechef/api/config"
	"github.com/homechef/api/database"
	"github.com/homechef/api/middleware"
	"github.com/homechef/api/models"
	"github.com/homechef/api/services"
)

func (h *StripeConnectHandler) StripeCredentials(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	actor, ok := middleware.GetUserID(c)
	owner, scoped := middleware.KitchenUserID(c)
	if !ok || !scoped || actor == uuid.Nil || actor != owner {
		c.AbortWithStatus(http.StatusForbidden)
		return
	}
	db := database.DB.WithContext(c.Request.Context())
	var chef models.ChefProfile
	if db.Select("id", "mode", "payout_country", "stripe_account_id").Where("user_id = ?", owner).First(&chef).Error != nil ||
		(chef.PayoutCountry != "AU" && chef.PayoutCountry != "NZ") || !strings.HasPrefix(chef.StripeAccountID, "acct_") ||
		(chef.Mode != "test" && chef.Mode != "live") {
		c.AbortWithStatus(http.StatusConflict)
		return
	}
	configured, err := services.VendorStripeConfigured(db, chef.ID, chef.PayoutCountry, chef.Mode, chef.StripeAccountID)
	if err != nil {
		c.AbortWithStatus(http.StatusServiceUnavailable)
		return
	}
	if c.Request.Method == http.MethodGet {
		c.JSON(http.StatusOK, gin.H{"configured": configured, "mode": chef.Mode})
		return
	}
	if secretMutationPaused(c) {
		return
	}
	var input struct {
		SecretKey string `json:"secretKey"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 2048))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF ||
		!strings.HasPrefix(input.SecretKey, "rk_"+chef.Mode+"_") || len(input.SecretKey) < 24 || strings.ContainsAny(input.SecretKey, " \t\r\n") {
		c.AbortWithStatus(http.StatusBadRequest)
		return
	}
	if !services.VerifyVendorStripeAccount(c.Request.Context(), input.SecretKey, chef.StripeAccountID, chef.PayoutCountry) {
		c.AbortWithStatus(http.StatusUnprocessableEntity)
		return
	}
	keys := config.StripeCredentials{SecretKey: input.SecretKey}
	if err := services.SaveVendorStripeCredentials(db, chef.ID, chef.PayoutCountry, chef.Mode, chef.StripeAccountID, keys); err != nil {
		c.AbortWithStatus(http.StatusServiceUnavailable)
		return
	}
	services.LogAudit(c, "stripe.credentials.saved", "chef", chef.ID.String(), nil, gin.H{"mode": chef.Mode})
	c.JSON(http.StatusOK, gin.H{"configured": true, "mode": chef.Mode})
}
