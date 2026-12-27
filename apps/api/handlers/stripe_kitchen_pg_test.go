package handlers

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/homechef/api/models"
	"github.com/homechef/api/services"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func merchantFixture(country string) string {
	return fmt.Sprintf(`{"id":"acct_fixture","country":%q,"default_currency":%q,"charges_enabled":true,"payouts_enabled":true,"details_submitted":true}`, country, services.CurrencyForCountry(country))
}

func prepareKitchenMerchant(t *testing.T, db *gorm.DB, chef, user uuid.UUID, country string) {
	t.Helper()
	original := http.DefaultTransport
	var setting models.PlatformSettings
	require.NoError(t, db.Where("key=?", "markets."+country+".live_enabled").First(&setting).Error)
	t.Cleanup(func() {
		http.DefaultTransport = original
		db.Model(&setting).Update("value", setting.Value)
	})
	enabled := "true"
	if country == "AU" {
		enabled = "false"
	}
	require.NoError(t, db.Model(&models.PlatformSettings{}).Where("id=?", setting.ID).Update("value", enabled).Error)
	t.Setenv("STRIPE_KITCHEN_COUNTRY", country)
	t.Setenv("STRIPE_KITCHEN_ID", chef.String())
	t.Setenv("STRIPE_KITCHEN_ACCOUNT", "acct_fixture")
	t.Setenv("STRIPE_KITCHEN_SECRET", "rk_live_fixture")
	t.Setenv("STRIPE_KITCHEN_PUBLIC", "pk_live_fixture")
	http.DefaultTransport = regionalStripeTransport(func(r *http.Request) (*http.Response, error) {
		require.Equal(t, "https://api.stripe.com/v1/account", r.URL.String())
		require.Empty(t, r.Header.Get("Stripe-Account"))
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(merchantFixture(country)))}, nil
	})
	activate := func(want int) {
		w := callPay(user, "PUT", "/provider?environment=live", func(r *gin.Engine, _ *PaymentHandler) {
			r.PUT("/provider", NewStripeConnectHandler().SetPaymentProvider)
		}, map[string]any{"provider": "stripe", "standalone": true})
		require.Equal(t, want, w.Code, w.Body.String())
	}
	activate(409)
	t.Setenv("STRIPE_KITCHEN_WEBHOOK", "whsec_direct")
	t.Setenv("STRIPE_KITCHEN_COUNTRY", "IN")
	activate(409)
	t.Setenv("STRIPE_KITCHEN_COUNTRY", country)
	if country == "AU" {
		t.Setenv("STRIPE_AU_PILOT_KITCHEN", "")
		activate(409)
		t.Setenv("STRIPE_AU_PILOT_KITCHEN", chef.String())
		require.False(t, services.MarketLiveEnabled(db, country))
	}
	activate(200)
}
