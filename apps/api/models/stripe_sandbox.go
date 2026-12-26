package models

import (
	"time"

	"github.com/google/uuid"
)

// StripeSandbox holds a private practice checkout. Nothing here is payable,
// visible to shoppers or consumed by the order, dispatch or settlement workers.
type StripeSandbox struct {
	ChefID    uuid.UUID `gorm:"type:uuid;primaryKey"`
	Country   string    `gorm:"size:2;primaryKey"`
	AccountID string    `gorm:"not null;uniqueIndex"`
	IntentID  string
	PaidAt    *time.Time
	CreatedAt time.Time
	UpdatedAt time.Time
}
