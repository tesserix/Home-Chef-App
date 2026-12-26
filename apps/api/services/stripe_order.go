package services

import (
	"context"
	"fmt"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/homechef/api/models"
)

// ValidateStripeOrderPayment binds a Stripe capture to the stored order.
func ValidateStripeOrderPayment(order *models.Order, pi *StripePaymentIntent) error {
	if pi == nil || pi.ID == "" || order.StripePaymentIntentID != pi.ID || order.PaymentProvider != models.PaymentProviderStripe {
		return fmt.Errorf("payment does not belong to this order")
	}
	if order.StripeDirectAccount != pi.AccountContext {
		return fmt.Errorf("payment account does not match")
	}
	if pi.Status != "succeeded" {
		return fmt.Errorf("payment has not succeeded")
	}
	if pi.Livemode == (order.Mode == models.ChefModeTest) {
		return fmt.Errorf("payment environment does not match")
	}
	if order.Currency == "" || !strings.EqualFold(order.Currency, pi.Currency) {
		return fmt.Errorf("payment currency does not match")
	}
	due := ToMinor(order.Total-order.WalletApplied-order.LoyaltyApplied, order.Currency)
	if due <= 0 || pi.Amount != due || pi.AmountReceived != due {
		return fmt.Errorf("payment amount does not match")
	}
	return nil
}

// CompleteStripeOrder is the one path for a verified Stripe payment (verify, webhook, sweep).
func CompleteStripeOrder(ctx context.Context, db *gorm.DB, order *models.Order, pi *StripePaymentIntent) (bool, error) {
	if err := ValidateStripeOrderPayment(order, pi); err != nil {
		return false, err
	}
	method := pi.Method
	if method == "" {
		if pi.OffersPayTo() {
			return false, fmt.Errorf("missing Stripe payment method")
		}
		method = "card"
	}
	completed := false
	if err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Re-read after the network call. A refund, cancellation or replacement
		// intent may have won while Stripe was responding.
		var current models.Order
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&current, "id = ?", order.ID).Error; err != nil {
			return err
		}
		if err := ValidateStripeOrderPayment(&current, pi); err != nil {
			return err
		}
		if current.Status == models.OrderStatusCancelled || current.Status == models.OrderStatusRejected || current.Status == models.OrderStatusRefunded {
			return fmt.Errorf("captured funds on closed order %s require review", current.ID)
		}
		changed, err := CompleteOrderPaymentTx(tx, &current,
			map[string]interface{}{"payment_method": method},
			map[string]interface{}{
				"order_id": order.ID.String(), "order_number": order.OrderNumber,
				"amount": FromMinor(pi.AmountReceived, current.Currency),
				"amountMinor": pi.AmountReceived, "paymentIntentId": pi.ID,
				"method": method, "provider": "stripe", "currency": order.Currency,
			})
		if err != nil {
			return err
		}
		if changed {
			completed = true
			return EnqueueEvent(tx, SubjectPaymentSuccess, "payment_success", order.CustomerID, map[string]interface{}{
				"type": "payment_success", "orderId": order.ID.String(), "orderNumber": order.OrderNumber,
				"amount": FromMinor(pi.AmountReceived, order.Currency), "orderTotal": order.Total,
				"method": method, "currency": order.Currency,
			})
		}
		completed = current.PaymentStatus == models.PaymentCompleted
		return nil
	}); err != nil {
		return false, fmt.Errorf("complete stripe order: %w", err)
	}
	if completed {
		if strings.EqualFold(order.Currency, "INR") {
			MaybeGrantReward(db.WithContext(ctx), order.ID)
		}
	}
	return completed, nil
}
