package handlers

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestStripeRefundWebhookStampsOnlySucceededRefunds(t *testing.T) {
	db := setupPayDB(t)
	cust := payUser(t, db, "customer")
	chef := payChef(t, db, payUser(t, db, "chef"))
	orderID := payOrder(t, db, cust, chef, "completed", 500, "", "")
	setStripeIntent(t, db, orderID, "pi_r")
	refundedAt := func() (n int64) {
		require.NoError(t, db.Raw(`SELECT COUNT(*) FROM orders WHERE id = ? AND refunded_at IS NOT NULL`, orderID.String()).Scan(&n).Error)
		return n
	}
	send := func(status string) {
		b, err := json.Marshal(map[string]any{"id": "re_1", "payment_intent": "pi_r", "status": status})
		require.NoError(t, err)
		require.NoError(t, (&PaymentHandler{}).handleStripeRefund(b))
	}

	send("pending")
	require.Zero(t, refundedAt(), "a pending refund is not refunded")
	send("succeeded")
	require.EqualValues(t, 1, refundedAt())
	send("failed")
	require.Zero(t, refundedAt(), "a refund that later fails is no longer refunded")
}

func TestStripeRefundWebhookReportsDatabaseErrors(t *testing.T) {
	db := setupPayDB(t)
	require.NoError(t, db.Exec(`DROP TABLE orders`).Error)
	err := (&PaymentHandler{}).handleStripeRefund(json.RawMessage(`{"id":"re_1","payment_intent":"pi_r","status":"succeeded"}`))
	require.Error(t, err, "Stripe must retry when the write fails")
}

func TestStripeFailureAndAccountWebhooksReportDatabaseErrors(t *testing.T) {
	db := setupPayDB(t)
	require.NoError(t, db.Exec(`DROP TABLE orders`).Error)
	require.NoError(t, db.Exec(`DROP TABLE chef_profiles`).Error)
	h := &PaymentHandler{}
	require.Error(t, h.handleStripePaymentFailed(json.RawMessage(`{"id":"pi_x","currency":"aud"}`)))
	require.Error(t, h.handleStripeAccountUpdated(json.RawMessage(`{"id":"acct_1","country":"AU"}`)))
}
