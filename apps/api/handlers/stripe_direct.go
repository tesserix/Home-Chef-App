package handlers

import (
	"context"
	"errors"
	"time"
	"encoding/json"
	"strings"

	"github.com/google/uuid"
	"github.com/homechef/api/models"
	"github.com/homechef/api/services"
	"gorm.io/gorm"
)

// Bind the signed event to the frozen order before any payment, refund or
// dispute mutation. A merchant can also receive unrelated payments in Stripe.
func stripeEventOwner(db *gorm.DB, kind, account, slot, market string, raw json.RawMessage, kitchen uuid.UUID) (bool, error) {
	var obj struct {
		ID string `json:"id"`
		PaymentIntent string `json:"payment_intent"`
	}
	if err := json.Unmarshal(raw, &obj); err != nil {
		return false, err
	}
	intent := obj.PaymentIntent
	switch kind {
	case "account.updated":
		return account == "" || obj.ID == account, nil
	case "payment_intent.succeeded", "payment_intent.payment_failed":
		intent = obj.ID
	case "charge.refunded", "refund.created", "refund.updated", "refund.failed",
		"charge.dispute.created", "charge.dispute.updated", "charge.dispute.closed":
	default:
		return true, nil
	}
	if intent == "" {
		return false, nil
	}
	var order models.Order
	res := db.Where("stripe_payment_intent_id = ?", intent).Limit(1).Find(&order)
	if res.Error != nil || res.RowsAffected == 0 {
		return false, res.Error
	}
	if kitchen != uuid.Nil && order.ChefID != kitchen {
		return false, nil
	}
	if kitchen == uuid.Nil && services.IsKitchenRoute(account) && services.KitchenRoute(order.ChefID) != account {
		return false, nil
	}
	if order.StripeDirectAccount != account {
		return false, nil
	}
	return account == "" || (order.PaymentProvider == models.PaymentProviderStripe &&
		order.Mode == slot && strings.EqualFold(order.Currency, services.CurrencyForCountry(market))), nil
}

func syncMerchantRefund(ctx context.Context, db *gorm.DB, account string, raw json.RawMessage) error {
	var event stripeRefundEvent
	if err := json.Unmarshal(raw, &event); err != nil {
		return err
	}
	var order models.Order
	db = db.WithContext(ctx)
	if err := db.First(&order, "stripe_direct_account = ? AND stripe_payment_intent_id = ?", account, event.PaymentIntent).Error; err != nil {
		return err
	}
	total, id, err := services.StripeForOrder(&order).MerchantRefundTotal(ctx, &order)
	if err != nil {
		return err
	}
	if total == 0 {
		if event.Status == "succeeded" {
			return errors.New("refund not visible yet")
		}
		return nil
	}
	// A larger local reservation may be in flight. Its command owns release.
	amount := services.FromMinor(total, order.Currency)
	updates := map[string]any{"refund_amount": amount, "refund_id": id}
	if total == services.ToMinor(order.Total, order.Currency) {
		updates["refunded_at"] = gorm.Expr("COALESCE(refunded_at, ?)", time.Now().UTC())
		updates["payment_status"] = models.PaymentRefunded
	}
	return db.Model(&models.Order{}).
		Where("id = ? AND stripe_direct_account = ? AND stripe_payment_intent_id = ? AND COALESCE(refund_amount, 0) <= ?",
			order.ID, account, event.PaymentIntent, amount).Updates(updates).Error
}
