package models

import (
	"time"

	"github.com/google/uuid"
)

// ChefStripePayout exists for orders whose chef share the platform keeps and transfers later.
type ChefStripePayout struct {
	OrderID     uuid.UUID `gorm:"type:uuid;primaryKey"`
	ChefID      uuid.UUID `gorm:"type:uuid;index;not null"`
	Destination string    `gorm:"type:varchar(64);not null"`
	Currency    string    `gorm:"type:varchar(3);not null"`
	Mode        string    `gorm:"type:varchar(8)"`
	// Status: held, pending, paid, skipped or review_required.
	Status         string `gorm:"type:varchar(16);not null;index"`
	Amount         int
	RefundedAtSend float64
	TransferID     string `gorm:"type:varchar(64)"`
	FirstAttemptAt *time.Time
	Reversed       int
	ReversalTarget int
	ReversalAt     *time.Time
	CreatedAt      time.Time
	UpdatedAt      time.Time
}
