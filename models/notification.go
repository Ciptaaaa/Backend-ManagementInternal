package models

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

type Notification struct {
	ID              uuid.UUID          `gorm:"type:uuid;primaryKey"`
	Kind            NotificationKind   `gorm:"type:varchar(40);not null"`
	RecipientUserID uuid.UUID          `gorm:"type:uuid;not null;index"`
	EntityType      string             `gorm:"type:varchar(40);not null"`
	EntityID        uuid.UUID          `gorm:"type:uuid;not null"`
	Payload         json.RawMessage    `gorm:"type:jsonb;not null;default:'{}'"`
	Status          NotificationStatus `gorm:"type:varchar(20);not null"`
	Attempts        int                `gorm:"not null;default:0"`
	NextAttemptAt   time.Time          `gorm:"type:timestamptz;not null"`
	LastError       *string            `gorm:"type:text"`
	SentAt          *time.Time         `gorm:"type:timestamptz"`
	CreatedAt       time.Time
}

func (Notification) TableName() string { return "notifications" }
