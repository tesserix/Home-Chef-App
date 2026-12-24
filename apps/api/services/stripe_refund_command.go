package services

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/homechef/api/models"
	"github.com/homechef/api/services/orderrefund"
	"github.com/homechef/api/services/refundreserve"
	"gorm.io/gorm"
)

const (
	refundCommandMetaKey = "refund_command_id"
	refundResolveAfter   = 2 * time.Minute
	// Stripe may forget an idempotency key after 24h, so stop resending before then.
	refundResendWindow = 23 * time.Hour
	// Only this flow's attempts are resolved here; the cancellation path keeps its own.
	directRefundScope = "direct"
)

// BeginStripeRefund records the attempt before Stripe is called, so a crash or timeout is recoverable.
func BeginStripeRefund(db *gorm.DB, row models.RefundTransaction) (uuid.UUID, error) {
	var existing models.RefundTransaction
	if err := db.Where("idempotency_key = ?", row.IdempotencyKey).Limit(1).Find(&existing).Error; err != nil {
		return uuid.Nil, err
	}
	if existing.ID != uuid.Nil {
		if existing.Status != models.RefundTxnFailed {
			return uuid.Nil, fmt.Errorf("refund %s is already %s", existing.ID, existing.Status)
		}
		return existing.ID, db.Model(&models.RefundTransaction{}).Where("id = ?", existing.ID).Updates(map[string]any{
			"status": models.RefundTxnPending, "amount": row.Amount, "reason": row.Reason, "actor": row.Actor,
			"failure_reason": "", "completed_at": nil, "created_at": time.Now(),
		}).Error
	}
	row.ID, row.Provider, row.Status = uuid.New(), string(models.PaymentProviderStripe), models.RefundTxnPending
	return row.ID, db.Create(&row).Error
}

// FinishRefund closes a pending attempt; it reports whether this call was the one that did.
func FinishRefund(db *gorm.DB, id uuid.UUID, status models.RefundTxnStatus, refundID, failure string) (bool, error) {
	res := db.Model(&models.RefundTransaction{}).Where("id = ? AND status = ?", id, models.RefundTxnPending).
		Updates(map[string]any{"status": status, "provider_refund_id": refundID, "failure_reason": failure, "completed_at": time.Now()})
	return res.RowsAffected == 1, res.Error
}

// A resend under the same key must be identical, so every send is built from the record.
func stripeRefundRequest(db *gorm.DB, row models.RefundTransaction, orderNumber string) *StripeRefundRequest {
	transferred := !IsChefTransferDeferred(db, row.OrderID)
	amount := row.ProviderAmount
	if amount == 0 {
		amount = row.Amount
	}
	return &StripeRefundRequest{
		IdempotencyKey: row.IdempotencyKey, PaymentIntent: row.ProviderPaymentID,
		Amount: ToMinor(amount, strings.ToLower(row.CurrencyCode)), Reason: "requested_by_customer",
		ReverseTransfer: transferred, RefundApplicationFee: transferred,
		Metadata: map[string]string{
			"order_id": row.OrderID.String(), "order_number": orderNumber,
			"reason": row.Reason, "initiated_by": row.Actor, refundCommandMetaKey: row.ID.String(),
		},
	}
}

// stampLedgerStripeSend returns nil when the refund has no ledger row.
func stampLedgerStripeSend(db *gorm.DB, key, intentID, currency string, amount float64) (*models.RefundTransaction, error) {
	var row models.RefundTransaction
	if !db.Migrator().HasTable(&row) {
		return nil, nil
	}
	if err := db.Where("idempotency_key = ? AND status = ?", key, models.RefundTxnPending).Limit(1).Find(&row).Error; err != nil {
		return nil, err
	}
	if row.ID == uuid.Nil {
		return nil, nil
	}
	row.ProviderPaymentID, row.CurrencyCode, row.ProviderAmount = intentID, strings.ToUpper(currency), amount
	return &row, db.Model(&models.RefundTransaction{}).Where("id = ?", row.ID).Updates(map[string]any{
		"provider_payment_id": intentID, "currency_code": row.CurrencyCode, "provider_amount": amount,
	}).Error
}

// ResolvePendingStripeRefunds asks Stripe what happened to attempts with no known outcome.
func ResolvePendingStripeRefunds(ctx context.Context, db *gorm.DB, now time.Time) {
	var rows []models.RefundTransaction
	if err := db.WithContext(ctx).Where("provider = ? AND (scope_id = ? OR provider_amount > 0) AND status = ? AND created_at < ?",
		models.PaymentProviderStripe, directRefundScope, models.RefundTxnPending, now.Add(-refundResolveAfter)).
		Limit(sweepBatchLimit).Find(&rows).Error; err != nil {
		log.Printf("stripe-refund-resolve: load failed: %v", err)
		return
	}
	for _, row := range rows {
		if err := resolveStripeRefund(ctx, db, row, now); err != nil {
			log.Printf("stripe-refund-resolve: attempt %s: %v", row.ID, err)
		}
	}
}

func resolveStripeRefund(ctx context.Context, db *gorm.DB, row models.RefundTransaction, now time.Time) error {
	var order models.Order
	if err := db.Select("id", "mode", "currency", "order_number").First(&order, "id = ?", row.OrderID).Error; err != nil {
		return err
	}
	client := GetStripeFor(order.Mode, StripeMarketForCurrency(order.Currency))
	if client == nil {
		return fmt.Errorf("stripe gateway not configured")
	}
	found, err := client.findRefund(ctx, row.ProviderPaymentID, row.ID)
	if err != nil {
		return err
	}
	if found == nil {
		if now.Sub(row.CreatedAt) > refundResendWindow {
			log.Printf("ALERT stripe-refund-resolve: attempt %s for order %s needs review", row.ID, row.OrderID)
			return nil
		}
		found, err = client.CreateRefund(stripeRefundRequest(db, row, order.OrderNumber))
		if StripeRejected(err) {
			return releaseFailedRefund(db, row, err.Error())
		}
		if err != nil {
			return err
		}
	}
	if found.Status == "failed" || found.Status == "canceled" {
		return releaseFailedRefund(db, row, "stripe refund "+found.Status)
	}
	return settleRefund(db, row, found.ID)
}

func settleRefund(db *gorm.DB, row models.RefundTransaction, refundID string) error {
	settled := false
	err := db.Transaction(func(tx *gorm.DB) error {
		done, err := FinishRefund(tx, row.ID, models.RefundTxnSucceeded, refundID, "")
		if err != nil || !done {
			return err
		}
		settled = true
		updates := map[string]any{"refund_id": refundID}
		// The stuck-refund job finalizes direct refunds; the cancellation path has no other finisher.
		if row.ScopeID != directRefundScope {
			var o models.Order
			if err := tx.Select("total", "refund_amount").First(&o, "id = ?", row.OrderID).Error; err != nil {
				return err
			}
			updates["payment_status"] = models.PaymentCompleted
			if ToPaise(o.RefundAmount) >= ToPaise(o.Total) {
				updates["payment_status"], updates["refunded_at"] = models.PaymentRefunded, time.Now()
			}
		}
		return tx.Model(&models.Order{}).Where("id = ?", row.OrderID).Updates(updates).Error
	})
	if err != nil || !settled || row.ScopeID == directRefundScope {
		return err
	}
	return WithholdOrReverseOrderHoldForRefund(db, row.OrderID, row.Reason)
}

func releaseFailedRefund(db *gorm.DB, row models.RefundTransaction, reason string) error {
	return db.Transaction(func(tx *gorm.DB) error {
		done, err := FinishRefund(tx, row.ID, models.RefundTxnFailed, "", reason)
		if err != nil || !done {
			return err
		}
		var o models.Order
		if err := tx.Select("refunded_at").First(&o, "id = ?", row.OrderID).Error; err != nil {
			return err
		}
		if o.RefundedAt != nil {
			refundreserve.ReleaseFullRefundReservation(tx, row.OrderID, row.Amount)
		} else {
			ReleaseRefundReservation(tx, row.OrderID, row.Amount)
		}
		return nil
	})
}

func (c *StripeClient) findRefund(ctx context.Context, intentID string, commandID uuid.UUID) (*StripeRefund, error) {
	q := url.Values{"payment_intent": {intentID}, "limit": {"100"}}
	body, err := c.doFormRequestContext(ctx, "GET", "/refunds?"+q.Encode(), nil, "")
	if err != nil {
		return nil, err
	}
	var list struct {
		Data []struct {
			StripeRefund
			Metadata map[string]string `json:"metadata"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &list); err != nil {
		return nil, fmt.Errorf("failed to parse refunds: %w", err)
	}
	for _, r := range list.Data {
		if r.Metadata[refundCommandMetaKey] == commandID.String() {
			return &r.StripeRefund, nil
		}
	}
	return nil, nil
}

// ErrRefundUnconfirmed means Stripe may have refunded; the money must stay reserved.
var ErrRefundUnconfirmed = orderrefund.ErrUnconfirmed

// SendStripeRefund records the attempt, sends it, and classifies the outcome.
func SendStripeRefund(db *gorm.DB, client *StripeClient, orderNumber, intentID string, row models.RefundTransaction) (*StripeRefund, error) {
	row.ProviderPaymentID, row.ScopeID = intentID, directRefundScope
	id, err := BeginStripeRefund(db, row)
	if err != nil {
		return nil, fmt.Errorf("record refund attempt: %w", err)
	}
	row.ID = id
	refund, err := client.CreateRefund(stripeRefundRequest(db, row, orderNumber))
	switch {
	case StripeRejected(err):
		if _, ferr := FinishRefund(db, id, models.RefundTxnFailed, "", err.Error()); ferr != nil {
			log.Printf("stripe refund %s: mark failed: %v", id, ferr)
		}
		return nil, err
	case err != nil:
		return nil, fmt.Errorf("%w: %v", ErrRefundUnconfirmed, err)
	}
	// A lost write leaves the row pending, so the resolver settles it.
	if _, err := FinishRefund(db, id, models.RefundTxnSucceeded, refund.ID, ""); err != nil {
		log.Printf("stripe refund %s: mark succeeded: %v", id, err)
	}
	return refund, nil
}
