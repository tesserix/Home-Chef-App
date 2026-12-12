package models

import (
	"github.com/google/uuid"
	"time"
)

// DriverStripePayout freezes a courier transfer independently of mutable profiles.
type DriverStripePayout struct {
	DeliveryID     uuid.UUID `gorm:"type:uuid;primaryKey"`
	OrderID        uuid.UUID `gorm:"type:uuid;not null;index"`
	Amount         int       `gorm:"not null"`
	Currency       string    `gorm:"type:varchar(3);not null"`
	Destination    string    `gorm:"not null"`
	Mode           string    `gorm:"type:varchar(4);not null"`
	Status         string    `gorm:"not null;index"`
	TransferID     string
	Attempts       int
	FirstAttemptAt *time.Time
	UpdatedAt      time.Time
	CreatedAt      time.Time
}
