package services

import (
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/homechef/api/models"
	"github.com/stretchr/testify/require"
)

type stripeStub string

func (s stripeStub) RoundTrip(*http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(s))), Header: http.Header{}}, nil
}

func TestOrderPaymentReconcile_Stripe(t *testing.T) {
	for _, tc := range []struct {
		name, status, want string
		amount             int
	}{
		{"succeeded settles", "succeeded", "completed", 30000},
		{"unpaid stays pending", "requires_payment_method", "pending", 30000},
		{"wrong amount stays pending", "succeeded", "pending", 100},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := setupReconcileDB(t)
			now := time.Now()
			o := seedStaleOrder(t, db, "stripe", "", models.ChefModeTest, now.Add(-reconcileGraceElapsed))
			require.NoError(t, db.Exec(`UPDATE orders SET stripe_payment_intent_id = 'pi_1', currency = 'AUD', total = 300 WHERE id = ?`, o.ID.String()).Error)

			stripeMu.Lock()
			stripeClients["AU:test"] = &StripeClient{secretKey: "sk_test_fixture", fetchedAt: time.Now(),
				httpClient: &http.Client{Transport: stripeStub(`{"id":"pi_1","status":"` + tc.status + `","currency":"aud","amount":` +
					strconv.Itoa(tc.amount) + `,"amount_received":` + strconv.Itoa(tc.amount) + `,"livemode":false}`)}}
			stripeMu.Unlock()
			t.Cleanup(InvalidateStripe)

			reconcileOrderPayments(t.Context(), db, now)

			var got string
			require.NoError(t, db.Raw(`SELECT payment_status FROM orders WHERE id = ?`, o.ID.String()).Scan(&got).Error)
			require.Equal(t, tc.want, got)
		})
	}
}

func TestStaleStripeCheckoutRequiresConfirmedCancellation(t *testing.T) {
	for _, status := range []string{"requires_action", "processing", "succeeded", "requires_payment_method", "canceled", "unknown"} {
		t.Run(status, func(t *testing.T) {
			db := setupReconcileDB(t)
			now := time.Now()
			o := seedStaleOrder(t, db, "stripe", "", models.ChefModeTest, now.Add(-time.Hour))
			require.NoError(t, db.Exec("UPDATE orders SET stripe_payment_intent_id='pi_1', currency='AUD' WHERE id=?", o.ID).Error)
			stripeMu.Lock()
			stripeClients["AU:test"] = &StripeClient{secretKey: "sk_test_fixture", fetchedAt: now,
				httpClient: &http.Client{Transport: stripeStub(`{"id":"pi_1","currency":"aud","amount":30000,"amount_received":0,"status":"` + status + `"}`)}}
			stripeMu.Unlock()
			t.Cleanup(InvalidateStripe)
			expired, _, _, _ := runStaleOrderScanWithDB(t.Context(), db, now)
			if status == "canceled" {
				require.Equal(t, 1, expired)
			} else {
				require.Zero(t, expired)
			}
		})
	}
}
