package handlers

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/homechef/api/models"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

const merchantFixture = `{"id":"acct_fixture","country":"AU","default_currency":"aud","charges_enabled":true,"payouts_enabled":true,"details_submitted":true}`

func prepareKitchenMerchant(t *testing.T, db *gorm.DB, chef, user uuid.UUID) {
	t.Helper()
	original := http.DefaultTransport
	var setting models.PlatformSettings
	require.NoError(t, db.Where("key=?", "markets.AU.live_enabled").First(&setting).Error)
	t.Cleanup(func() {
		http.DefaultTransport = original
		db.Model(&setting).Update("value", setting.Value)
	})
	require.NoError(t, db.Model(&models.PlatformSettings{}).Where("id=?", setting.ID).Update("value", "true").Error)
	t.Setenv("STRIPE_KITCHEN_COUNTRY", "AU")
	t.Setenv("STRIPE_KITCHEN_ID", chef.String())
	t.Setenv("STRIPE_KITCHEN_ACCOUNT", "acct_fixture")
	t.Setenv("STRIPE_KITCHEN_SECRET", "rk_live_fixture")
	t.Setenv("STRIPE_KITCHEN_PUBLIC", "pk_live_fixture")
	http.DefaultTransport = regionalStripeTransport(func(r *http.Request) (*http.Response, error) {
		require.Equal(t, "https://api.stripe.com/v1/account", r.URL.String())
		require.Empty(t, r.Header.Get("Stripe-Account"))
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(merchantFixture))}, nil
	})
	activate := func(want int) {
		w := callPay(user, "PUT", "/provider?environment=live", func(r *gin.Engine, _ *PaymentHandler) {
			r.PUT("/provider", NewStripeConnectHandler().SetPaymentProvider)
		}, map[string]any{"provider": "stripe", "standalone": true})
		require.Equal(t, want, w.Code, w.Body.String())
	}
	activate(409)
	t.Setenv("STRIPE_KITCHEN_WEBHOOK", "whsec_direct")
	activate(200)
}
