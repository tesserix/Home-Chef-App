package services

import (
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/homechef/api/models"
	"github.com/stretchr/testify/require"
)

func TestStripeRejected(t *testing.T) {
	for status, want := range map[int]bool{400: true, 402: true, 404: true, 409: false, 429: false, 500: false, 503: false} {
		require.Equal(t, want, StripeRejected(&StripeAPIError{Status: status}), "status %d", status)
	}
	require.False(t, StripeRejected(errors.New("stripe request failed: timeout")))
}

type stripeFunc func(*http.Request) string

func (f stripeFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(f(r))), Header: http.Header{}}, nil
}

func TestResolvePendingStripeRefunds(t *testing.T) {
	for _, tc := range []struct {
		name, found, wantStatus string
		age                     time.Duration
		wantCreates             int
		wantPayment             string
	}{
		{"found succeeded", "succeeded", "succeeded", time.Hour, 0, "refunded"},
		{"found failed releases", "failed", "failed", time.Hour, 0, "completed"},
		{"missing is sent again", "", "succeeded", time.Hour, 1, "refunded"},
		{"missing and old waits for review", "", "pending", 48 * time.Hour, 0, "refunded"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := setupReconcileDB(t)
			if !db.Migrator().HasColumn("orders", "refund_amount") {
				require.NoError(t, db.Exec(`ALTER TABLE orders ADD COLUMN refund_amount real DEFAULT 0`).Error)
			}
			if !db.Migrator().HasColumn("orders", "refund_id") {
				require.NoError(t, db.Exec(`ALTER TABLE orders ADD COLUMN refund_id text DEFAULT ''`).Error)
			}
			now := time.Now()
			o := seedStaleOrder(t, db, "stripe", "", models.ChefModeTest, now)
			require.NoError(t, db.Exec(`UPDATE orders SET currency='AUD', payment_status='refunded', refund_amount=30, stripe_payment_intent_id='pi_1' WHERE id=?`, o.ID.String()).Error)
			id := uuid.New()
			require.NoError(t, db.Create(&models.RefundTransaction{ID: id, OrderID: o.ID, Provider: "stripe", ProviderPaymentID: "pi_1",
				Amount: 30, CurrencyCode: "AUD", Status: models.RefundTxnPending, IdempotencyKey: "refund:x:0", ScopeID: directRefundScope, CreatedAt: now.Add(-tc.age)}).Error)

			creates := 0
			stripeMu.Lock()
			stripeClients["AU:test"] = &StripeClient{secretKey: "sk_test_fixture", fetchedAt: now,
				httpClient: &http.Client{Transport: stripeFunc(func(r *http.Request) string {
					if r.Method == http.MethodPost {
						creates++
						return `{"id":"re_1","status":"succeeded"}`
					}
					if tc.found == "" {
						return `{"data":[]}`
					}
					return `{"data":[{"id":"re_1","status":"` + tc.found + `","metadata":{"refund_command_id":"` + id.String() + `"}}]}`
				})}}
			stripeMu.Unlock()
			t.Cleanup(InvalidateStripe)

			ResolvePendingStripeRefunds(t.Context(), db, now)

			var status, payment string
			require.NoError(t, db.Raw(`SELECT status FROM refund_transactions WHERE id=?`, id.String()).Scan(&status).Error)
			require.NoError(t, db.Raw(`SELECT payment_status FROM orders WHERE id=?`, o.ID.String()).Scan(&payment).Error)
			require.Equal(t, tc.wantStatus, status)
			require.Equal(t, tc.wantPayment, payment)
			require.Equal(t, tc.wantCreates, creates)
		})
	}
}

type stripeReply struct {
	status int
	body   string
	err    error
}

func (s stripeReply) RoundTrip(*http.Request) (*http.Response, error) {
	if s.err != nil {
		return nil, s.err
	}
	return &http.Response{StatusCode: s.status, Body: io.NopCloser(strings.NewReader(s.body)), Header: http.Header{}}, nil
}

func TestSendStripeRefund(t *testing.T) {
	for _, tc := range []struct {
		name        string
		reply       stripeReply
		unconfirmed bool
		rejected    bool
		status      string
	}{
		{"accepted", stripeReply{status: 200, body: `{"id":"re_1","status":"succeeded"}`}, false, false, "succeeded"},
		{"rejected", stripeReply{status: 400, body: `{}`}, false, true, "failed"},
		{"server error", stripeReply{status: 500, body: `{}`}, true, false, "pending"},
		{"timeout", stripeReply{err: errors.New("deadline exceeded")}, true, false, "pending"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := setupReconcileDB(t)
			client := &StripeClient{secretKey: "sk_test_fixture", httpClient: &http.Client{Transport: tc.reply}}
			order := uuid.New()

			_, err := SendStripeRefund(db, client, "ORD-1", "pi_1", models.RefundTransaction{OrderID: order, Amount: 30, CurrencyCode: "AUD", IdempotencyKey: "refund:k:0"})

			require.Equal(t, tc.unconfirmed, errors.Is(err, ErrRefundUnconfirmed))
			require.Equal(t, tc.rejected, StripeRejected(err))
			var status string
			require.NoError(t, db.Raw(`SELECT status FROM refund_transactions WHERE order_id=?`, order.String()).Scan(&status).Error)
			require.Equal(t, tc.status, status)
		})
	}
}

func TestResolverResendsTheOriginalRequestAndIgnoresOtherFlows(t *testing.T) {
	db := setupReconcileDB(t)
	now := time.Now()
	o := seedStaleOrder(t, db, "stripe", "", models.ChefModeTest, now)
	var posts []string
	stripeMu.Lock()
	stripeClients["AU:test"] = &StripeClient{secretKey: "sk_test_fixture", fetchedAt: now,
		httpClient: &http.Client{Transport: stripeFunc(func(r *http.Request) string {
			if r.Method != http.MethodPost {
				return `{"data":[]}`
			}
			body, _ := io.ReadAll(r.Body)
			posts = append(posts, string(body))
			return `{"id":"re_1","status":"succeeded"}`
		})}}
	client := stripeClients["AU:test"]
	stripeMu.Unlock()
	t.Cleanup(InvalidateStripe)
	require.NoError(t, db.Exec(`UPDATE orders SET currency='AUD' WHERE id=?`, o.ID.String()).Error)
	// The first send is lost on the way out.
	lost := &StripeClient{secretKey: "sk_test_fixture", httpClient: &http.Client{Transport: stripeReply{err: errors.New("timeout")}}}
	row := models.RefundTransaction{OrderID: o.ID, Amount: 30, CurrencyCode: "AUD", Reason: "cold food", Actor: "admin", IdempotencyKey: "refund:direct:0"}
	_, err := SendStripeRefund(db, lost, o.OrderNumber, "pi_1", row)
	require.ErrorIs(t, err, ErrRefundUnconfirmed)
	require.NoError(t, db.Create(&models.RefundTransaction{ID: uuid.New(), OrderID: o.ID, Provider: "stripe", ProviderPaymentID: "pi_1",
		Amount: 5, Status: models.RefundTxnPending, IdempotencyKey: "refund:other:0", ScopeID: "cancel", CreatedAt: now.Add(-time.Hour)}).Error)

	ResolvePendingStripeRefunds(t.Context(), db, now.Add(5*time.Minute))

	require.Len(t, posts, 1, "only the direct refund is resent")
	_, err = SendStripeRefund(db, client, o.OrderNumber, "pi_1", models.RefundTransaction{OrderID: o.ID, Amount: 30, CurrencyCode: "AUD",
		Reason: "cold food", Actor: "admin", IdempotencyKey: "refund:direct:1"})
	require.NoError(t, err)
	strip := regexp.MustCompile(`refund_command_id%5D=[0-9a-f-]+`)
	require.Equal(t, strip.ReplaceAllString(posts[1], ""), strip.ReplaceAllString(posts[0], ""))
}
