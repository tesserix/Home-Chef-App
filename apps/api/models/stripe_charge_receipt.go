package models

import (
	"time"

	"github.com/google/uuid"
)

// StripeChargeReceipt tracks the original charge only. Refunds and disputes
// are separate transactions. A nil ConfirmedAt means amounts are unknown.
type StripeChargeReceipt struct {
	OrderID     uuid.UUID `gorm:"type:uuid;primaryKey"`
	ChefID      uuid.UUID `gorm:"type:uuid;not null;index"`
	Account     string
	Intent      string
	Mode        string
	Currency    string
	GrossMinor  int
	FeeMinor    int
	NetMinor    int
	RetryAt     time.Time
	ConfirmedAt *time.Time
}
