package handlers

import (
	"bytes"
	"encoding/base64"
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

func prepareKitchenMerchant(t *testing.T, db *gorm.DB, chef, user uuid.UUID, country string, ownerSetup bool) {
	t.Helper()
	original := http.DefaultTransport
	var setting models.PlatformSettings
	require.NoError(t, db.Where("key=?", "markets."+country+".live_enabled").First(&setting).Error)
	t.Cleanup(func() {
		http.DefaultTransport = original
		db.Model(&setting).Update("value", setting.Value)
	})
	enabled := "true"
	if ownerSetup || country == "AU" {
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
	if ownerSetup {
		t.Setenv("STRIPE_KITCHEN_ID", "")
		t.Setenv("STRIPE_KITCHEN_ACCOUNT", "")
		t.Setenv("STRIPE_VAULT_KEY", base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{4}, 32)))
		t.Setenv("STRIPE_OWNER_SETUP", "true")
		t.Cleanup(func() { db.Where("scope LIKE ?", "%"+chef.String()+"%").Delete(&models.StripeCredential{}) })
		join := func(actor uuid.UUID, country, key string, want int) {
			w := callPay(actor, "PUT", "/merchant", func(r *gin.Engine, _ *PaymentHandler) {
				r.PUT("/merchant", NewStripeConnectHandler().EnableOwnerStripe)
			}, map[string]any{"country":country, "secretKey":key, "publishableKey":"pk_live_" + strings.Repeat("x", 32),
				"webhookSecret":"whsec_" + strings.Repeat("x", 32), "account":"acct_fixture", "kitchenId":chef.String()})
			require.Equal(t, want, w.Code, w.Body.String())
			require.NotContains(t, w.Body.String(), key)
			require.NotContains(t, w.Body.String(), "whsec_")
		}
		key := "rk_live_" + strings.Repeat("x", 32)
		join(uuid.New(), country, key, 403)
		join(user, "IN", key, 422)
		join(user, country, "sk_live_" + strings.Repeat("x", 32), 422)
		join(user, country, key, 200)
		join(user, country, key, 409)
		var stored models.StripeCredential
		require.NoError(t, db.Where("scope LIKE ?", "%"+chef.String()+"%").First(&stored).Error)
		require.False(t, bytes.Contains(stored.Ciphertext, []byte(key)))
		for _, path := range []string{"/status", "/status?environment=live"} {
			w := callPay(user, "GET", path, func(r *gin.Engine, _ *PaymentHandler) {
				r.GET("/status", NewStripeConnectHandler().GetStripeConnectStatus)
			}, nil)
			require.Equal(t, 200, w.Code)
			require.Contains(t, w.Body.String(), `"connected":true`)
			require.Contains(t, w.Body.String(), `"directReady":true`)
			require.NotContains(t, w.Body.String(), key)
		}
		require.False(t, services.MarketLiveEnabled(db, country))
		require.Nil(t, services.StripeForOrder(&models.Order{ChefID:uuid.New(), Mode:"live", Currency:strings.ToUpper(services.CurrencyForCountry(country)), StripeDirectAccount:"merchant:acct_fixture"}))
		return
	}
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
