package handlers

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/homechef/api/config"
	"github.com/homechef/api/models"
	"github.com/homechef/api/services"
	"github.com/stretchr/testify/require"
)

func TestRegionalPrivateStripePractice(t *testing.T) {
	db := regionalDriverDB(t)
	owner := regionalDriverUser(t, db)
	other := regionalDriverUser(t, db)
	chef := uuid.New()
	require.NoError(t, db.Exec("INSERT INTO chef_profiles(id,user_id,business_name,payout_country,stripe_account_id) VALUES (?,?,?,'AU','acct_untouched')", chef, owner, chef.String()).Error)
	old := http.DefaultTransport
	t.Cleanup(func() {
		http.DefaultTransport = old
		services.InvalidateStripe()
		db.Where("chef_id=?", chef).Delete(&models.StripeDirectSandbox{})
		db.Where("chef_id=?", chef).Delete(&models.StripeSandbox{})
		db.Exec("DELETE FROM chef_profiles WHERE id=?", chef)
	})
	r := gin.New()
	actor := owner
	r.Use(func(c *gin.Context) { c.Set("userID", actor) })
	h := NewStripeConnectHandler()
	r.GET("/sandbox", h.Sandbox)
	r.POST("/sandbox/:action", h.Sandbox)
	call := func(action string, code int) string {
		w := httptest.NewRecorder()
		method := "POST"
		if action == "" {
			method = "GET"
		}
		r.ServeHTTP(w, httptest.NewRequest(method, "/sandbox"+action, nil))
		require.Equal(t, code, w.Code, w.Body.String())
		return w.Body.String()
	}
	services.InvalidateStripe()
	require.Contains(t, call("", 200), `"configured":false`)
	call("/connect", 503)
	config.AppConfig.StripeMarkets = map[string]config.StripeMarketSlots{
		"AU": {Test: config.StripeCredentials{SecretKey: "rk_test_fixture"}},
	}
	var payments int
	direct := false
	http.DefaultTransport = regionalStripeTransport(func(r *http.Request) (*http.Response, error) {
		require.Equal(t, "api.stripe.com", r.Host)
		require.NoError(t, r.ParseForm())
		var result string
		switch r.URL.Path {
		case "/v2/core/accounts":
			if direct {
				var request map[string]any
				require.NoError(t, json.NewDecoder(r.Body).Decode(&request))
				require.Equal(t, "full", request["dashboard"])
				require.NotContains(t, request["configuration"], "recipient")
				require.Equal(t, "direct+"+chef.String()+"-au@example.com", request["contact_email"])
				result = `{"id":"acct_direct","identity":{"country":"AU"},"livemode":false}`
				break
			}
			require.Equal(t, "POST", r.Method)
			require.Equal(t, "2026-12-16.endive", r.Header.Get("Stripe-Version"))
			require.Equal(t, "fe3dr-practice-"+chef.String()+"-AU", r.Header.Get("Idempotency-Key"))
			var payload map[string]any
			require.NoError(t, json.NewDecoder(r.Body).Decode(&payload))
			require.Equal(t, "sandbox+"+chef.String()+"-au@example.com", payload["contact_email"])
			require.Equal(t, "AU", payload["identity"].(map[string]any)["country"])
			require.Equal(t, "express", payload["dashboard"])
			configs, err := json.Marshal(payload["configuration"])
			require.NoError(t, err)
			require.JSONEq(t, `{"merchant":{"capabilities":{"card_payments":{"requested":true}}},"recipient":{"capabilities":{"stripe_balance":{"stripe_transfers":{"requested":true}}}}}`, string(configs))
			result = `{"id":"acct_private","identity":{"country":"AU"},"livemode":false}`
		case "/v1/account_links":
			if direct {
				require.Equal(t, "acct_direct", r.Form.Get("account"))
			} else {
				require.Equal(t, "acct_private", r.Form.Get("account"))
			}
			result = `{"url":"https://connect.stripe.com/test"}`
		case "/v1/accounts/acct_private":
			result = `{"id":"acct_private","country":"AU","charges_enabled":true}`
		case "/v1/accounts/acct_direct":
			result = `{"id":"acct_direct","country":"AU","charges_enabled":true,"payouts_enabled":true,"controller":{"fees":{"payer":"account"},"losses":{"payments":"stripe"},"stripe_dashboard":{"type":"full"}}}`
		case "/v1/payment_intents":
			if direct {
				payments++
				require.Equal(t, "acct_direct", r.Header.Get("Stripe-Account"))
				require.False(t, r.Form.Has("on_behalf_of"))
				require.False(t, r.Form.Has("transfer_data[destination]"))
				result = `{"id":"pi_direct","currency":"aud","amount":1250,"amount_received":1250,"status":"succeeded","livemode":false}`
				break
			}
			payments++
			require.Equal(t, "pm_card_visa", r.Form.Get("payment_method"))
			require.Equal(t, "acct_private", r.Form.Get("transfer_data[destination]"))
			require.NotEmpty(t, r.Header.Get("Idempotency-Key"))
			result = `{"id":"pi_fixture","currency":"aud","amount":1250,"amount_received":1250,"status":"succeeded","on_behalf_of":"acct_private","livemode":false}`
		default:
			t.Fatalf("unexpected Stripe path %s", r.URL.Path)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(result))}, nil
	})
	call("/checkout", 409)
	call("/connect", 200)
	actor = other
	call("/checkout", 403)
	actor = owner
	require.Contains(t, call("/checkout", 200), `"paid":true`)
	require.Contains(t, call("/checkout", 200), `"paid":true`)
	require.Equal(t, 1, payments)
	direct = true
	t.Setenv("STRIPE_AU_TEST_DIRECT_CHARGES", "true")
	call("/checkout", 409)
	call("/connect", 200)
	for range 2 {
		require.Contains(t, call("/checkout", 200), `"paid":true`)
	}
	require.Equal(t, 2, payments)
	var profile models.ChefProfile
	require.NoError(t, db.First(&profile, chef).Error)
	require.Equal(t, "acct_untouched", profile.StripeAccountID)
	require.False(t, profile.IsTestMode())
	var count int64
	require.NoError(t, db.Model(&models.Order{}).Where("chef_id=?", chef).Count(&count).Error)
	require.Zero(t, count)
}
