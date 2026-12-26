package services

import (
	"fmt"
	"log"
	"strings"

	"github.com/google/uuid"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/homechef/api/models"
)

type StripeDispute struct {
	ID            string `json:"id"`
	PaymentIntent string `json:"payment_intent"`
	Amount        int    `json:"amount"`
	Currency      string `json:"currency"`
	Reason        string `json:"reason"`
	Status        string `json:"status"`
}

var closedDisputeStatuses = []string{"won", "lost", "warning_closed", "prevented"}

// ApplyStripeDispute records a dispute event and parks or settles the chef's payout hold.
// Chef money already transferred is left for an operator to decide on.
func ApplyStripeDispute(db *gorm.DB, d StripeDispute) error {
	if d.ID == "" {
		return fmt.Errorf("dispute without id")
	}
	var order models.Order
	if err := db.Select("id", "payout_hold_status", "stripe_direct_account").
		Where("stripe_payment_intent_id = ? AND stripe_payment_intent_id <> ''", d.PaymentIntent).
		Limit(1).Find(&order).Error; err != nil {
		return err
	}
	if order.ID == uuid.Nil {
		log.Printf("ALERT stripe dispute %s matches no order (intent %q)", d.ID, d.PaymentIntent)
		return nil
	}

	lost := false
	err := db.Transaction(func(tx *gorm.DB) error {
		row := models.PaymentDispute{
			DisputeID: d.ID, OrderID: order.ID, Amount: FromMinor(d.Amount, d.Currency),
			Currency: strings.ToUpper(d.Currency), Reason: d.Reason, Status: d.Status,
		}
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error; err != nil {
			return err
		}
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&row, "dispute_id = ?", d.ID).Error; err != nil {
			return err
		}
		closed := isClosedDispute(d.Status)
		if isClosedDispute(row.Status) && row.Status != d.Status {
			return nil // a late event must not reopen a closed dispute
		}
		updates := map[string]any{"status": d.Status}
		if order.StripeDirectAccount != "" {
			// Stripe handles the merchant balance. There is no platform transfer to reverse.
			return tx.Model(&row).Updates(updates).Error
		}
		switch {
		case !closed && (order.PayoutHoldStatus == models.PayoutHoldReleaseEligible || order.PayoutHoldStatus == models.PayoutHoldAwaitingConfirmation):
			updates["held_from"] = order.PayoutHoldStatus
			if err := tx.Model(&models.Order{}).Where("id = ? AND payout_hold_status = ?", order.ID, order.PayoutHoldStatus).
				Update("payout_hold_status", models.PayoutHoldDisputed).Error; err != nil {
				return err
			}
		case closed && d.Status != "lost" && row.HeldFrom != "":
			if err := tx.Model(&models.Order{}).Where("id = ? AND payout_hold_status = ?", order.ID, models.PayoutHoldDisputed).
				Update("payout_hold_status", row.HeldFrom).Error; err != nil {
				return err
			}
		}
		lost = d.Status == "lost"
		return tx.Model(&row).Updates(updates).Error
	})
	if err != nil {
		return err
	}
	log.Printf("ALERT stripe dispute %s order %s status %s reason %s", d.ID, order.ID, d.Status, d.Reason)
	if lost {
		return WithholdOrReverseOrderHoldForRefund(db, order.ID, "chargeback lost "+d.ID)
	}
	return nil
}

func isClosedDispute(status string) bool {
	for _, s := range closedDisputeStatuses {
		if s == status {
			return true
		}
	}
	return false
}

// hasBlockingDispute reports a dispute that is still open or was lost.
func hasBlockingDispute(db *gorm.DB, orderID uuid.UUID) (bool, error) {
	if !db.Migrator().HasTable(&models.PaymentDispute{}) {
		return false, nil
	}
	var n int64
	err := db.Model(&models.PaymentDispute{}).
		Where("order_id = ? AND status NOT IN ?", orderID, []string{"won", "warning_closed", "prevented"}).
		Count(&n).Error
	return n > 0, err
}
