package services

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/homechef/api/models"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func seedStripeClient(t *testing.T, transport http.RoundTripper) {
	t.Helper()
	stripeMu.Lock()
	stripeClients["AU:test"] = &StripeClient{secretKey: "sk_test_fixture", fetchedAt: time.Now(), httpClient: &http.Client{Transport: transport}}
	stripeMu.Unlock()
	t.Cleanup(InvalidateStripe)
}

func seedPaidStripeOrder(t *testing.T, db *gorm.DB) *models.Order {
	t.Helper()
	o := seedStaleOrder(t, db, "stripe", "", models.ChefModeTest, time.Now())
	require.NoError(t, db.Exec(`UPDATE orders SET currency='AUD', status='cancelled', payment_status='completed', stripe_payment_intent_id='pi_1' WHERE id=?`, o.ID.String()).Error)
	require.NoError(t, db.First(o, "id = ?", o.ID).Error)
	return o
}

type orderMoney struct {
	PaymentStatus, RefundID string
	RefundAmount            float64
	Refunded                bool
}

func moneyOf(t *testing.T, db *gorm.DB, o *models.Order) (m orderMoney) {
	t.Helper()
	require.NoError(t, db.Raw(`SELECT payment_status, COALESCE(refund_id,'') AS refund_id, refund_amount, refunded_at IS NOT NULL AS refunded FROM orders WHERE id=?`, o.ID.String()).Scan(&m).Error)
	return m
}

func TestCancellationRefund_UnknownOutcomeIsKeptAndThenResolved(t *testing.T) {
	for _, tc := range []struct {
		found, status string
		want          orderMoney
	}{
		{"succeeded", "succeeded", orderMoney{"refunded", "re_1", 300, true}},
		{"failed", "failed", orderMoney{"completed", "", 0, false}},
	} {
		t.Run(tc.found, func(t *testing.T) {
			db := setupReconcileDB(t)
			o := seedPaidStripeOrder(t, db)
			seedStripeClient(t, stripeReply{err: errors.New("timeout")})

			err := RefundOrderForCancellation(o, "customer", "customer cancellation")

			require.ErrorIs(t, err, ErrRefundUnconfirmed)
			require.Equal(t, orderMoney{"refunded", "", 300, true}, moneyOf(t, db, o))
			var row models.RefundTransaction
			require.NoError(t, db.First(&row, "order_id = ?", o.ID).Error)
			require.Equal(t, models.RefundTxnPending, row.Status)
			require.Equal(t, 300.0, row.ProviderAmount)
			require.Equal(t, "pi_1", row.ProviderPaymentID)

			seedStripeClient(t, stripeFunc(func(*http.Request) string {
				return `{"data":[{"id":"re_1","status":"` + tc.found + `","metadata":{"refund_command_id":"` + row.ID.String() + `"}}]}`
			}))
			ResolvePendingStripeRefunds(t.Context(), db, time.Now().Add(5*time.Minute))

			require.NoError(t, db.First(&row, "id = ?", row.ID).Error)
			require.EqualValues(t, tc.status, row.Status)
			require.Equal(t, tc.want, moneyOf(t, db, o))
		})
	}
}

func TestDeferredCancelRefund_RetriesStripeOrders(t *testing.T) {
	db := setupReconcileDB(t)
	o := seedPaidStripeOrder(t, db)
	require.NoError(t, db.Exec(`UPDATE orders SET refund_id=?, updated_at=? WHERE id=?`, DeferredCancelRefundPrefix+"30000", time.Now().Add(-time.Hour), o.ID.String()).Error)
	var sent string
	seedStripeClient(t, stripeFunc(func(r *http.Request) string {
		body, _ := io.ReadAll(r.Body)
		sent = string(body)
		return `{"id":"re_9","status":"succeeded"}`
	}))

	require.Equal(t, 1, RetryDeferredCancelRefunds())
	require.True(t, strings.Contains(sent, "payment_intent=pi_1"), sent)
	require.Equal(t, "re_9", moneyOf(t, db, o).RefundID)
}

func TestCancellationRequiresConfirmedMatchingStripeRefund(t *testing.T) {
	for _, result := range []string{
		`{"id":"re_1","status":"pending","amount":500,"currency":"aud","payment_intent":"pi_1"}`,
		`{"id":"re_1","status":"failed","amount":500,"currency":"aud","payment_intent":"pi_1"}`,
		`{"id":"re_1","status":"succeeded","amount":500,"currency":"aud","payment_intent":"pi_other"}`,
		`{"id":"re_1","status":"succeeded","amount":500,"currency":"nzd","payment_intent":"pi_1"}`,
		`{"id":"re_1","status":"succeeded","amount":600,"currency":"aud","payment_intent":"pi_1"}`,
	} {
		client := StripeClient{secretKey: "sk_test_fixture", httpClient: &http.Client{Transport: stripeFunc(func(*http.Request) string { return result })}}
		var refund StripeRefund
		require.NoError(t, json.Unmarshal([]byte(result), &refund))
		require.Error(t, confirmedCancellationRefund(&client, &refund, "pi_1", "aud", 500))
	}
}
