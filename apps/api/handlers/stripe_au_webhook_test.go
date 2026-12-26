package handlers

import (
	"crypto/hmac"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/homechef/api/config"
	"github.com/homechef/api/services"
	"github.com/stretchr/testify/require"
)

func TestAUWebhookAuthenticatesBeforeSettlement(t *testing.T) {
	db := setupPayDB(t)
	old := config.AppConfig
	config.AppConfig = &config.Config{StripeMarkets: map[string]config.StripeMarketSlots{
		"AU": {Test: config.StripeCredentials{SecretKey: "sk_test_fixture", WebhookSecret: "whsec_fixture"}},
	}}
	services.InvalidateStripe()
	t.Cleanup(func() { config.AppConfig = old; services.InvalidateStripe() })
	customer := payUser(t, db, "customer")
	chef := payChef(t, db, payUser(t, db, "chef"))
	id := payOrderOn(t, db, "stripe", customer, chef, "pending", 10, "", "")
	require.NoError(t, db.Exec("UPDATE orders SET mode='test', currency='AUD', stripe_payment_intent_id='pi_webhook' WHERE id=?", id).Error)
	intent := &services.StripePaymentIntent{ID: "pi_webhook", Amount: 1000, AmountReceived: 1000, Currency: "aud", Status: "succeeded", Method: "payto"}
	h := &PaymentHandler{stripe: &stripeGatewayStub{intent: intent}}
	r := gin.New()
	r.POST("/api/webhooks/stripe", h.StripeWebhook)
	send := func(live bool, currency, signingKey string, at time.Time) int {
		body := fmt.Sprintf(`{"id":"evt_test","type":"payment_intent.succeeded","livemode":%t,"data":{"object":{"id":"pi_webhook","amount":1000,"amount_received":1000,"currency":"%s","status":"succeeded","payment_method_types":["card","payto"]}}}`, live, currency)
		req := httptest.NewRequest(http.MethodPost, "/api/webhooks/stripe?market=AU&mode=test", strings.NewReader(body))
		mac := hmac.New(sha256.New, []byte(signingKey))
		fmt.Fprintf(mac, "%d.%s", at.Unix(), body)
		req.Header.Set("Stripe-Signature", fmt.Sprintf("t=%d,v1=%x", at.Unix(), mac.Sum(nil)))
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w.Code
	}
	now := time.Now()
	require.Equal(t, 401, send(false, "aud", "wrong", now))
	require.Equal(t, 401, send(false, "aud", "whsec_fixture", now.Add(-time.Hour)))
	require.Equal(t, 422, send(true, "aud", "whsec_fixture", now))
	require.Equal(t, 422, send(false, "nzd", "whsec_fixture", now))
	require.Equal(t, "pending", paymentStatusOf(t, db, id))
	for range 2 {
		require.Equal(t, 200, send(false, "aud", "whsec_fixture", now))
	}
	require.Equal(t, "completed", paymentStatusOf(t, db, id))
	require.Equal(t, "payto", orderColumn(t, db, id, "payment_method"))
	require.EqualValues(t, 1, countOutbox(t, db, "orders.paid"))
	require.EqualValues(t, 1, countOutbox(t, db, services.SubjectChefNewOrder))
}
