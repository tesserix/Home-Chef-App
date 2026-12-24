package services

import (
	"context"
	"testing"
	"time"

	"github.com/homechef/api/models"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

type fakeChefStripe struct {
	transfers []StripeTransferRequest
	reversals []int
}

func (f *fakeChefStripe) FetchPaymentIntent(context.Context, string) (*StripePaymentIntent, error) {
	return &StripePaymentIntent{ID: "pi_1", Status: "succeeded", Currency: "aud", LatestCharge: "ch_1"}, nil
}
func (f *fakeChefStripe) CreateTransfer(r *StripeTransferRequest) (*StripeTransfer, error) {
	f.transfers = append(f.transfers, *r)
	return &StripeTransfer{ID: "tr_1", Amount: r.Amount, Currency: r.Currency, Destination: r.Destination}, nil
}
func (f *fakeChefStripe) CreateTransferReversal(_ string, amount int, _ string) error {
	f.reversals = append(f.reversals, amount)
	return nil
}

var (
	payoutMonday  = time.Date(2026, 12, 21, 2, 0, 0, 0, time.UTC)
	payoutTuesday = payoutMonday.Add(24 * time.Hour)
)

func seedDeferredOrder(t *testing.T, hold models.PayoutHoldStatus) (*gorm.DB, *models.Order) {
	t.Helper()
	db := setupReconcileDB(t)
	require.NoError(t, db.AutoMigrate(&models.ChefStripePayout{}, &models.PaymentDispute{}))
	for _, col := range []string{"subtotal", "total", "tax", "chef_tip", "driver_tip", "delivery_fee", "refund_amount", "tax_food", "chef_funded_discount", "discount"} {
		if !db.Migrator().HasColumn("orders", col) {
			require.NoError(t, db.Exec(`ALTER TABLE orders ADD COLUMN `+col+` NUMERIC DEFAULT 0`).Error)
		}
	}
	if !db.Migrator().HasColumn("orders", "payout_settled_at") {
		require.NoError(t, db.Exec(`ALTER TABLE orders ADD COLUMN payout_settled_at DATETIME`).Error)
	}
	o := seedStaleOrder(t, db, "stripe", "", models.ChefModeTest, time.Now())
	require.NoError(t, db.Exec(`UPDATE orders SET status='delivered', payment_status='completed', currency='AUD',
		subtotal=100, total=100, stripe_payment_intent_id='pi_1', payout_hold_status=? WHERE id=?`, hold, o.ID.String()).Error)
	require.NoError(t, DeferChefTransfer(db, o, "acct_1", "aud"))
	require.NoError(t, db.First(o, "id = ?", o.ID).Error)
	return db, o
}

func runPayouts(t *testing.T, db *gorm.DB, f *fakeChefStripe, now time.Time) {
	t.Helper()
	require.NoError(t, runChefStripePayouts(context.Background(), db, func(string, string) chefStripeGateway { return f }, time.Monday, now))
}

func TestChefStripePayouts_PaysOnceOnPayoutDay(t *testing.T) {
	db, o := seedDeferredOrder(t, models.PayoutHoldReleaseEligible)
	f := &fakeChefStripe{}

	runPayouts(t, db, f, payoutTuesday)
	require.Empty(t, f.transfers)
	runPayouts(t, db, f, payoutMonday)
	require.Len(t, f.transfers, 1) // paid by the first run, not a retry
	runPayouts(t, db, f, payoutMonday.Add(time.Hour))

	require.Len(t, f.transfers, 1)
	require.Equal(t, ToMinor(ChefNetPayoutFor(o), "aud"), f.transfers[0].Amount)
	require.Equal(t, "ch_1", f.transfers[0].SourceTransaction)
}

func TestChefStripePayouts_SkipsUnconfirmedAndDisputed(t *testing.T) {
	db, _ := seedDeferredOrder(t, models.PayoutHoldAwaitingConfirmation)
	f := &fakeChefStripe{}
	runPayouts(t, db, f, payoutMonday)
	require.Empty(t, f.transfers)

	db, o := seedDeferredOrder(t, models.PayoutHoldReleaseEligible)
	require.NoError(t, db.Create(&models.PaymentDispute{DisputeID: "du_1", OrderID: o.ID, Status: "needs_response"}).Error)
	runPayouts(t, db, f, payoutMonday)
	require.Empty(t, f.transfers)
}

func TestChefStripePayouts_PartialRefundReducesAndReverses(t *testing.T) {
	db, o := seedDeferredOrder(t, models.PayoutHoldReleaseEligible)
	refund := func(amount float64) {
		require.NoError(t, db.Exec(`UPDATE orders SET refund_amount=? WHERE id=?`, amount, o.ID.String()).Error)
		require.NoError(t, WithholdOrReverseOrderHoldForRefund(db, o.ID, "test"))
	}
	full := ToMinor(ChefNetPayoutFor(o), "aud")
	f := &fakeChefStripe{}

	refund(20)
	runPayouts(t, db, f, payoutMonday)
	require.Len(t, f.transfers, 1)
	sent := f.transfers[0].Amount
	require.Equal(t, full*80/100, sent)

	refund(60)
	runPayouts(t, db, f, payoutTuesday)
	runPayouts(t, db, f, payoutTuesday.Add(time.Hour))
	require.Equal(t, []int{sent / 2}, f.reversals)
}

func TestDeferredOrderRefundDoesNotReverseATransfer(t *testing.T) {
	db, o := seedDeferredOrder(t, models.PayoutHoldNone)
	row := models.RefundTransaction{OrderID: o.ID, Amount: 10, CurrencyCode: "AUD"}

	req := stripeRefundRequest(db, row, "n")

	require.False(t, req.ReverseTransfer)
	require.False(t, req.RefundApplicationFee)
}
