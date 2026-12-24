package models

import "time"

const (
	PaymentProviderActiveState = "active"
	PaymentProviderDisabled    = "disabled"
	PaymentProviderPurged      = "purged"
)

// PaymentProviderState records which gateway takes new payments in a country.
type PaymentProviderState struct {
	Country    string `gorm:"type:varchar(2);primaryKey"`
	Provider   string `gorm:"type:varchar(16);primaryKey"`
	State      string `gorm:"type:varchar(12);not null"`
	DisabledAt *time.Time
	UpdatedAt  time.Time
}
