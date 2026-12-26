package services

import (
	"testing"
	"time"

	"github.com/homechef/api/models"
	"github.com/stretchr/testify/require"
)

func TestApplyStripeDispute(t *testing.T) {
	open := StripeDispute{ID: "du_1", PaymentIntent: "pi_1", Amount: 30000, Currency: "aud", Reason: "fraudulent", Status: "needs_response"}
	with := func(status string) StripeDispute { d := open; d.Status = status; return d }
	for _, tc := range []struct {
		name, hold string
		events     []StripeDispute
		want       string
	}{
		{"direct merchant handles loss", "release_eligible", []StripeDispute{open, with("lost")}, "release_eligible"},
		{"open holds the payout", "release_eligible", []StripeDispute{open, open}, "disputed"},
		{"won restores it", "release_eligible", []StripeDispute{open, with("won")}, "release_eligible"},
		{"lost withholds it", "awaiting_customer_confirmation", []StripeDispute{open, with("lost")}, "withheld"},
		{"late open does not reopen", "release_eligible", []StripeDispute{with("won"), open}, "release_eligible"},
		{"won leaves another dispute's hold", "disputed", []StripeDispute{open, with("won")}, "disputed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := setupReconcileDB(t)
			require.NoError(t, db.AutoMigrate(&models.PaymentDispute{}))
			o := seedStaleOrder(t, db, "stripe", "", models.ChefModeTest, time.Now())
			require.NoError(t, db.Exec(`UPDATE orders SET stripe_payment_intent_id='pi_1', payout_hold_status=? WHERE id=?`, tc.hold, o.ID.String()).Error)

			if tc.name == "direct merchant handles loss" {
				require.NoError(t, db.Exec("UPDATE orders SET stripe_direct_account='acct_vendor' WHERE id=?", o.ID.String()).Error)
			}
			for _, e := range tc.events {
				require.NoError(t, ApplyStripeDispute(db, e))
			}

			var hold string
			require.NoError(t, db.Raw(`SELECT payout_hold_status FROM orders WHERE id=?`, o.ID.String()).Scan(&hold).Error)
			require.Equal(t, tc.want, hold)
			var n int64
			require.NoError(t, db.Model(&models.PaymentDispute{}).Count(&n).Error)
			require.EqualValues(t, 1, n)
		})
	}
}

func TestOrderRefundBlocks_OpenOrLostDispute(t *testing.T) {
	for status, want := range map[string]bool{"needs_response": true, "lost": true, "won": false, "warning_closed": false} {
		t.Run(status, func(t *testing.T) {
			db := setupReconcileDB(t)
			require.NoError(t, db.AutoMigrate(&models.PaymentDispute{}))
			o := seedStaleOrder(t, db, "stripe", "", models.ChefModeTest, time.Now())
			require.NoError(t, db.Exec(`UPDATE orders SET payment_status='completed', status='delivered' WHERE id=?`, o.ID.String()).Error)
			require.NoError(t, db.Create(&models.PaymentDispute{DisputeID: "du_1", OrderID: o.ID, Status: status}).Error)

			blocked, err := orderRefundBlocks(db, o.ID)

			require.NoError(t, err)
			require.Equal(t, want, blocked)
		})
	}
}
