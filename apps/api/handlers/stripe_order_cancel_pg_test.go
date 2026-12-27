package handlers

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/homechef/api/config"
	"github.com/homechef/api/models"
	"github.com/homechef/api/services"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func checkWeeklyStripeCancellation(t *testing.T, db *gorm.DB, order models.Order) {
	t.Helper()
	old := http.DefaultTransport
	t.Cleanup(func() {
		http.DefaultTransport = old
		services.InvalidateStripe()
		db.Exec("DELETE FROM refund_transactions WHERE order_id=?", order.ID)
		db.Exec("DELETE FROM cancellation_requests WHERE order_id=?", order.ID)
	})
	config.AppConfig.StripeMarkets = map[string]config.StripeMarketSlots{
		services.StripeMarketForCurrency(order.Currency): {Test: config.StripeCredentials{SecretKey: "sk_test_fixture"}},
	}
	services.InvalidateStripe()
	count := 0
	http.DefaultTransport = regionalStripeTransport(func(r *http.Request) (*http.Response, error) {
		require.Equal(t, "https://api.stripe.com/v1/refunds", r.URL.String())
		if order.Mode == "live" && !services.KitchenBound(order.ChefID) {
			require.Equal(t, "Bearer rk_live_" + strings.Repeat("x", 32), r.Header.Get("Authorization"))
		} else if order.Mode == "live" {
			require.Equal(t, "Bearer rk_live_fixture", r.Header.Get("Authorization"))
		} else {
			require.Equal(t, "Bearer sk_test_fixture", r.Header.Get("Authorization"))
		}
		require.Equal(t, services.RefundFullIdempotencyKey(order.ID), r.Header.Get("Idempotency-Key"))
		require.NoError(t, r.ParseForm())
		require.Equal(t, order.StripePaymentIntentID, r.Form.Get("payment_intent"))
		require.Equal(t, services.StripeSDKAccount(&order), r.Header.Get("Stripe-Account"))
		if order.StripeDirectAccount == "" {
			require.Equal(t, "true", r.Form.Get("reverse_transfer"))
		} else {
			require.False(t, r.Form.Has("reverse_transfer"))
			require.False(t, r.Form.Has("refund_application_fee"))
		}
		amount, err := strconv.Atoi(r.Form.Get("amount"))
		require.NoError(t, err)
		require.Positive(t, amount)
		require.LessOrEqual(t, amount, services.ToMinor(order.Total, order.Currency))
		count++
		body := fmt.Sprintf(`{"id":"re_weekly","payment_intent":%q,"currency":%q,"amount":%d,"status":"succeeded"}`, order.StripePaymentIntentID, strings.ToLower(order.Currency), amount)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	cancel := func(actor uuid.UUID, want int) {
		r := gin.New()
		r.POST("/orders/:id/cancel-request", func(c *gin.Context) {
			c.Set("userID", actor)
			NewCancellationHandler().RequestCancellation(c)
		})
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("POST", "/orders/"+order.ID.String()+"/cancel-request", nil))
		require.Equal(t, want, w.Code, w.Body.String())
	}
	cancel(uuid.New(), 404)
	cancel(order.CustomerID, 200)
	cancel(order.CustomerID, 409)
	require.Equal(t, 1, count)
	var refreshed models.Order
	require.NoError(t, db.First(&refreshed, order.ID).Error)
	require.Equal(t, models.OrderStatusCancelled, refreshed.Status)
	require.Equal(t, models.PaymentRefunded, refreshed.PaymentStatus)
	require.NotNil(t, refreshed.CancelledAt)
	var refunds []models.RefundTransaction
	require.NoError(t, db.Where("order_id=?", order.ID).Find(&refunds).Error)
	require.Len(t, refunds, 1)
	require.Equal(t, order.StripePaymentIntentID, refunds[0].ProviderPaymentID)
	require.Equal(t, "re_weekly", refunds[0].ProviderRefundID)
	require.Equal(t, order.Currency, refunds[0].CurrencyCode)
	require.Equal(t, refreshed.RefundAmount, refunds[0].Amount)
	require.Equal(t, models.RefundTxnSucceeded, refunds[0].Status)
}
