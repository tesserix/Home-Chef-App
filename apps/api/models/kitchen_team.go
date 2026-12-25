package models

import (
	"time"

	"github.com/google/uuid"
)

// KitchenMember supplements the existing owner on ChefProfile.
type KitchenMember struct {
	KitchenID uuid.UUID `gorm:"type:uuid;primaryKey"`
	UserID    uuid.UUID `gorm:"type:uuid;primaryKey;index"`
	Role      string    `gorm:"not null;check:role IN ('owner','chef')"`
	CreatedAt time.Time
	UpdatedAt time.Time
}

type KitchenInvite struct {
	ID        uuid.UUID `gorm:"type:uuid;primaryKey"`
	KitchenID uuid.UUID `gorm:"type:uuid;not null;uniqueIndex:idx_kitchen_recipient"`
	Email     string    `gorm:"not null;uniqueIndex:idx_kitchen_recipient"`
	Role      string    `gorm:"not null;check:role IN ('owner','chef')"`
	Digest    string    `gorm:"uniqueIndex;not null" json:"-"`
	Inviter   uuid.UUID `gorm:"type:uuid;not null"`
	ExpiresAt time.Time `gorm:"not null"`
	CreatedAt time.Time
	UpdatedAt time.Time
}

type KitchenEvent struct {
	ID        uuid.UUID `gorm:"type:uuid;primaryKey"`
	KitchenID uuid.UUID `gorm:"type:uuid;not null;index"`
	Actor     uuid.UUID `gorm:"type:uuid;not null"`
	Target    uuid.UUID `gorm:"type:uuid;not null"`
	Action    string    `gorm:"not null"`
	Role      string
	CreatedAt time.Time
}
