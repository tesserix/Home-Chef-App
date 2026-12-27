package models

import "time"

// PushCredential stores only authenticated ciphertext. The key is injected by ECS.
type PushCredential struct {
	Scope      string    `gorm:"primaryKey;size:128" json:"-"`
	Ciphertext []byte    `gorm:"not null" json:"-"`
	CreatedAt  time.Time `json:"-"`
	UpdatedAt  time.Time `json:"-"`
}
