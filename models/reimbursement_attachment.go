package models

import (
	"time"

	"github.com/google/uuid"
)

type ReimbursementAttachment struct {
	ID              uuid.UUID `gorm:"type:uuid;primaryKey"`
	ReimbursementID uuid.UUID `gorm:"type:uuid;not null;index"`
	UploadedBy      uuid.UUID `gorm:"type:uuid;not null"`
	StoragePublicID string    `gorm:"type:varchar(255);not null"`
	ResourceType    string    `gorm:"type:varchar(20);not null"`
	OriginalName    string    `gorm:"type:varchar(120);not null"`
	MimeType        string    `gorm:"type:varchar(100);not null"`
	SizeBytes       int64     `gorm:"not null"`
	Width           int       `gorm:"not null"`
	Height          int       `gorm:"not null"`
	SHA256          string    `gorm:"type:varchar(64);not null;index"`
	CreatedAt       time.Time
}

func (ReimbursementAttachment) TableName() string { return "reimbursement_attachments" }
