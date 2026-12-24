package handlers

import (
	"errors"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/homechef/api/database"
	"github.com/homechef/api/models"
	"github.com/homechef/api/services"
)

type providerChange = func(*gorm.DB, string, string, time.Time) error

func providerCountry(c *gin.Context) (string, bool) {
	country := strings.ToUpper(strings.TrimSpace(c.Query("country")))
	if country != "AU" && country != "NZ" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "country must be AU or NZ"})
		return "", false
	}
	return country, true
}

// ListPaymentProviders returns each selectable gateway and its state for a country.
func (h *AdminHandler) ListPaymentProviders(c *gin.Context) {
	country, ok := providerCountry(c)
	if !ok {
		return
	}
	names := make([]string, 0, len(services.SelectablePaymentProviders))
	for name := range services.SelectablePaymentProviders {
		names = append(names, name)
	}
	sort.Strings(names)
	providers := make([]gin.H, 0, len(names))
	for _, name := range names {
		row, err := services.PaymentProviderState(database.DB, country, name)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Unable to load payment providers"})
			return
		}
		item := gin.H{"provider": name, "state": row.State, "available": services.SelectablePaymentProviders[name]}
		if row.State == models.PaymentProviderDisabled && row.DisabledAt != nil {
			item["keysDeletedAfter"] = row.DisabledAt.Add(services.ProviderKeyRetention)
		}
		providers = append(providers, item)
	}
	c.JSON(http.StatusOK, gin.H{"country": country, "providers": providers})
}

// ActivatePaymentProvider switches new payments to one gateway.
func (h *AdminHandler) ActivatePaymentProvider(c *gin.Context) {
	country, ok := providerCountry(c)
	if !ok {
		return
	}
	if c.Param("provider") == "stripe" && services.GetStripeFor(models.ChefModeLive, country) == nil && services.GetStripeFor(models.ChefModeTest, country) == nil {
		c.JSON(http.StatusConflict, gin.H{"error": "Enter the Stripe keys before turning it on"})
		return
	}
	h.changePaymentProvider(c, "payment.provider.activate", services.ActivatePaymentProvider)
}

// DisablePaymentProvider stops new payments and starts the 30-day key retention.
func (h *AdminHandler) DisablePaymentProvider(c *gin.Context) {
	h.changePaymentProvider(c, "payment.provider.disable", services.DisablePaymentProvider)
}

func (h *AdminHandler) changePaymentProvider(c *gin.Context, action string, apply providerChange) {
	country, ok := providerCountry(c)
	if !ok {
		return
	}
	provider := c.Param("provider")
	if err := apply(database.DB, country, provider, time.Now()); err != nil {
		if errors.Is(err, services.ErrProviderUnavailable) {
			c.JSON(http.StatusConflict, gin.H{"error": "This payment provider is not available yet"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Unable to change payment provider"})
		return
	}
	services.LogAudit(c, action, "payment_gateway", provider, nil, map[string]any{"country": country})
	h.ListPaymentProviders(c)
}
