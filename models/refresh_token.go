package models

import (
	"time"

	"github.com/google/uuid"
)

type RefreshToken struct {
	ID           uuid.UUID `gorm:"type:uuid;primaryKey"`
	UserID       uuid.UUID `gorm:"type:uuid;not null;index"`
	TokenHash    string    `gorm:"type:varchar(64);not null;uniqueIndex"`
	ExpiresAt    time.Time `gorm:"not null"`
	RevokedAt    *time.Time
	ReplacedBy   *uuid.UUID    `gorm:"type:uuid"`
	RevokeReason *RevokeReason `gorm:"type:varchar(40)"`
	UserAgent    string        `gorm:"type:varchar(255)"`
	IP           string        `gorm:"type:varchar(45)"`
	CreatedAt    time.Time
}

func (RefreshToken) TableName() string { return "refresh_tokens" }

func (t *RefreshToken) IsActive() bool {
	return t.RevokedAt == nil && time.Now().Before(t.ExpiresAt)
}
