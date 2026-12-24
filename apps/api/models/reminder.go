package models

import "time"

// ReminderClaim makes each timed reminder send once.
type ReminderClaim struct {
	SubjectID string    `gorm:"type:varchar(128);primaryKey"`
	Kind      string    `gorm:"type:varchar(32);primaryKey"`
	Attempt   int       `gorm:"primaryKey;autoIncrement:false"`
	CreatedAt time.Time `gorm:"autoCreateTime"`
}

// SLATimer is a waiting clock fed by NATS events.
type SLATimer struct {
	Kind         string `gorm:"type:varchar(32);primaryKey"`
	SubjectID    string `gorm:"type:varchar(128);primaryKey"`
	Payload      string `gorm:"type:text;not null;default:''"`
	Since        time.Time
	AwaitingChef bool `gorm:"not null;default:false"`
	Active       bool `gorm:"not null;index"`
	UpdatedAt    time.Time
}
