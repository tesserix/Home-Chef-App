package handlers

import (
	"encoding/json"
	"strings"

	"github.com/homechef/api/models"
	"github.com/homechef/api/services"
	"gorm.io/gorm"
)

// Bind the signed event to the frozen order before any payment, refund or
// dispute mutation. A merchant can also receive unrelated payments in Stripe.
func stripeEventOwner(db *gorm.DB, kind, account, slot, market string, raw json.RawMessage) (bool, error) {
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
	if order.StripeDirectAccount != account {
		return false, nil
	}
	return account == "" || (order.PaymentProvider == models.PaymentProviderStripe &&
		order.Mode == slot && strings.EqualFold(order.Currency, services.CurrencyForCountry(market))), nil
}
