package models

import "time"

// StripeCredential contains only authenticated ciphertext and routing metadata.
type StripeCredential struct {
	Scope      string    `gorm:"primaryKey;size:255" json:"-"`
	Ciphertext []byte    `gorm:"not null" json:"-"`
	UpdatedAt  time.Time `json:"-"`
}
