package services

import (
	"context"
	"log"
	"time"

	"github.com/homechef/api/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func receiptKey(o *models.Order) models.StripeChargeReceipt {
	return models.StripeChargeReceipt{
		OrderID: o.ID, ChefID: o.ChefID, Mode: o.Mode, Currency: o.Currency,
		Account: o.StripeDirectAccount, Intent: o.StripePaymentIntentID,
	}
}

func storedReceipt(db *gorm.DB, o *models.Order) *models.StripeReceipt {
	var row models.StripeChargeReceipt
	if db.Where("order_id = ? AND confirmed_at IS NOT NULL", o.ID).Limit(1).Find(&row).RowsAffected != 1 ||
		row.ChefID != o.ChefID || row.Account != o.StripeDirectAccount || row.Intent != o.StripePaymentIntentID ||
		row.Currency != o.Currency || row.Mode != o.Mode || row.GrossMinor != ToMinor(o.Total-o.WalletApplied-o.LoyaltyApplied, o.Currency) ||
		row.FeeMinor < 0 || row.GrossMinor-row.FeeMinor != row.NetMinor {
		return nil
	}
	fee, net := FromMinor(row.FeeMinor, row.Currency), FromMinor(row.NetMinor, row.Currency)
	return &models.StripeReceipt{Status: "confirmed", Gross: FromMinor(row.GrossMinor, row.Currency), Fee: &fee, Net: &net}
}

// Never replace a confirmed charge with a delayed or failed response.
func saveReceipt(db *gorm.DB, o *models.Order, receipt *models.StripeReceipt, now time.Time) error {
	if receipt == nil || receipt.Status != "confirmed" {
		return nil
	}
	row := receiptKey(o)
	row.ConfirmedAt = &now
	row.GrossMinor = ToMinor(receipt.Gross, o.Currency)
	row.FeeMinor = ToMinor(*receipt.Fee, o.Currency)
	row.NetMinor = ToMinor(*receipt.Net, o.Currency)
	return db.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "order_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"confirmed_at", "gross_minor", "fee_minor", "net_minor"}),
		Where: clause.Where{Exprs: []clause.Expression{gorm.Expr(`stripe_charge_receipts.confirmed_at IS NULL
			AND stripe_charge_receipts.chef_id = excluded.chef_id AND stripe_charge_receipts.account = excluded.account
			AND stripe_charge_receipts.intent = excluded.intent AND stripe_charge_receipts.mode = excluded.mode
			AND stripe_charge_receipts.currency = excluded.currency`)}},
	}).Create(&row).Error
}

func VendorReceipt(ctx context.Context, db *gorm.DB, o *models.Order) *models.StripeReceipt {
	if !HasDirectReceipt(o) {
		return nil
	}
	db = db.WithContext(ctx)
	if cached := storedReceipt(db, o); cached != nil {
		return cached
	}
	receipt := DirectReceipt(ctx, o)
	if err := saveReceipt(db, o, receipt, time.Now().UTC()); err != nil {
		log.Print("stripe receipt: unable to persist verified charge")
	}
	return receipt
}

// Piggyback on the payment sweep. Claim each due order atomically before
// contacting Stripe so duplicate SQS deliveries do not multiply retries.
func syncStripeReceipts(ctx context.Context, db *gorm.DB, now time.Time, fetch func(context.Context, *models.Order) *models.StripeReceipt) error {
	db = db.WithContext(ctx)
	var orders []models.Order
	if err := db.Select("orders.*").Joins("LEFT JOIN stripe_charge_receipts r ON r.order_id = orders.id").
		Where("orders.payment_provider = ? AND orders.payment_status IN ?", models.PaymentProviderStripe, []models.PaymentStatus{models.PaymentCompleted, models.PaymentRefunded}).
		Where("orders.currency IN ('AUD','NZD') AND orders.stripe_direct_account <> '' AND substr(orders.stripe_payment_intent_id,1,3) = 'pi_'").
		Where("r.order_id IS NULL OR (r.confirmed_at IS NULL AND r.retry_at <= ?)", now).
		Order("orders.created_at, orders.id").Limit(25).Find(&orders).Error; err != nil {
		return err
	}
	claimed, confirmed := 0, 0
	for i := range orders {
		o := &orders[i]
		row := receiptKey(o)
		row.RetryAt = now.Add(8 * time.Hour)
		result := db.Clauses(clause.OnConflict{
			Columns: []clause.Column{{Name: "order_id"}},
			DoUpdates: clause.AssignmentColumns([]string{"retry_at"}),
			Where: clause.Where{Exprs: []clause.Expression{gorm.Expr("stripe_charge_receipts.confirmed_at IS NULL AND stripe_charge_receipts.retry_at <= ?", now)}},
		}).Create(&row)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			continue
		}
		claimed++
		receipt := fetch(ctx, o)
		if err := saveReceipt(db, o, receipt, now); err != nil {
			return err
		}
		if receipt != nil && receipt.Status == "confirmed" {
			confirmed++
		}
	}
	if claimed > 0 {
		log.Printf("stripe receipt sync: claimed=%d confirmed=%d", claimed, confirmed)
	}
	return nil
}
