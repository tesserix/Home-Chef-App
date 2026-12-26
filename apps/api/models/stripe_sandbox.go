package models

import (
	"time"

	"github.com/google/uuid"
)

// StripeSandbox holds a private practice checkout. Only its verified account
// can be reused by the same test kitchen. Live checkout never reads this row.
type StripeSandbox struct {
	ChefID    uuid.UUID `gorm:"type:uuid;primaryKey"`
	Country   string    `gorm:"size:2;primaryKey"`
	AccountID string    `gorm:"not null;uniqueIndex"`
	IntentID  string
	PaidAt    *time.Time
	CreatedAt time.Time
	UpdatedAt time.Time
}

// StripeDirectSandbox keeps practice receipts separate from older destination charges.
type StripeDirectSandbox StripeSandbox

func (StripeDirectSandbox) TableName() string { return "stripe_direct_sandboxes" }
