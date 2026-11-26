package models

import (
	"time"

	"github.com/google/uuid"
)

type LeaveRequest struct {
	ID                 uuid.UUID     `gorm:"type:uuid;primaryKey"`
	UserID             uuid.UUID     `gorm:"type:uuid;not null;index"`
	LeaveTypeID        uuid.UUID     `gorm:"type:uuid;not null"`
	ChargedLeaveTypeID uuid.UUID     `gorm:"type:uuid;not null;index"`
	LeaveYear          int           `gorm:"not null;index"`
	StartDate          time.Time     `gorm:"type:date;not null"`
	EndDate            time.Time     `gorm:"type:date;not null"`
	TotalDays          int           `gorm:"not null"`
	DeductedDays       int           `gorm:"not null"`
	CertificateDueAt   *time.Time    `gorm:"type:timestamptz"`
	DuplicateSuspected bool          `gorm:"not null;default:false"`
	Reason             string        `gorm:"type:text;not null"`
	Status             RequestStatus `gorm:"type:varchar(20);not null;index"`
	ReviewedBy         *uuid.UUID    `gorm:"type:uuid"`
	ReviewedAt         *time.Time    `gorm:"type:timestamptz"`
	ReviewNote         *string       `gorm:"type:text"`
	CancelledAt        *time.Time    `gorm:"type:timestamptz"`
	CancelReason       *CancelReason `gorm:"type:varchar(40)"`
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

func (LeaveRequest) TableName() string { return "leave_requests" }

type LeaveAttachment struct {
	ID                   uuid.UUID               `gorm:"type:uuid;primaryKey"`
	LeaveRequestID       uuid.UUID               `gorm:"type:uuid;not null;index"`
	UploadedBy           uuid.UUID               `gorm:"type:uuid;not null"`
	StoragePublicID      string                  `gorm:"type:varchar(255);not null"`
	ResourceType         string                  `gorm:"type:varchar(20);not null"`
	OriginalName         string                  `gorm:"type:varchar(120);not null"`
	MimeType             string                  `gorm:"type:varchar(100);not null"`
	SizeBytes            int64                   `gorm:"not null"`
	Width                int                     `gorm:"not null"`
	Height               int                     `gorm:"not null"`
	SHA256               string                  `gorm:"type:varchar(64);not null;index"`
	ReviewStatus         CertificateReviewStatus `gorm:"type:varchar(20);not null"`
	ReviewNote           *string                 `gorm:"type:text"`
	ReviewedBy           *uuid.UUID              `gorm:"type:uuid"`
	ReviewedAt           *time.Time              `gorm:"type:timestamptz"`
	DeletedAt            *time.Time              `gorm:"type:timestamptz"`
	DeletedBy            *uuid.UUID              `gorm:"type:uuid"`
	ReplacedByAttachment *uuid.UUID              `gorm:"type:uuid;column:replaced_by_attachment_id"`
	PurgedAt             *time.Time              `gorm:"type:timestamptz"`
	PurgeReason          *string                 `gorm:"type:varchar(40)"`
	CreatedAt            time.Time
}

func (LeaveAttachment) TableName() string { return "leave_attachments" }
