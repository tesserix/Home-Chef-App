package models

import (
	"time"

	"github.com/google/uuid"
)

// PaymentDispute is a card chargeback or inquiry raised with the payment provider.
type PaymentDispute struct {
	DisputeID string    `gorm:"type:varchar(64);primaryKey" json:"disputeId"`
	OrderID   uuid.UUID `gorm:"type:uuid;index;not null" json:"orderId"`
	Amount    float64   `json:"amount"`
	Currency  string    `gorm:"type:varchar(3)" json:"currency"`
	Reason    string    `gorm:"type:varchar(64)" json:"reason"`
	Status    string    `gorm:"type:varchar(32);index" json:"status"`
	// HeldFrom is the payout state this dispute replaced, restored if it is won.
	HeldFrom  PayoutHoldStatus `gorm:"type:varchar(32)" json:"-"`
	CreatedAt time.Time        `json:"createdAt"`
	UpdatedAt time.Time        `json:"updatedAt"`
}
