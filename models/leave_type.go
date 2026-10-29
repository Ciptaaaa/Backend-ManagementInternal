package models

import (
	"time"

	"github.com/google/uuid"
)

type AttachmentPolicy string

const (
	AttachmentNone     AttachmentPolicy = "NONE"
	AttachmentOptional AttachmentPolicy = "OPTIONAL"
)

type DeductPolicy string

const (
	DeductAlways            DeductPolicy = "ALWAYS"
	DeductUnlessCertificate DeductPolicy = "UNLESS_CERTIFICATE"
)

type LeaveType struct {
	ID                  uuid.UUID        `gorm:"type:uuid;primaryKey"`
	Code                string           `gorm:"type:varchar(30);not null;uniqueIndex"`
	Name                string           `gorm:"type:varchar(100);not null"`
	AnnualQuotaDays     *int             `gorm:"type:int"`
	MaxConsecWithout    int              `gorm:"type:int;not null"`
	MaxConsecWith       *int             `gorm:"type:int"`
	AttachmentPolicy    AttachmentPolicy `gorm:"type:varchar(20);not null"`
	DeductPolicy        DeductPolicy     `gorm:"type:varchar(30);not null"`
	DeductFromLeaveType *uuid.UUID       `gorm:"type:uuid"`
	CertificateGraceDay int              `gorm:"type:int;not null;default:0"`
	BackdateDays        int              `gorm:"type:int;not null;default:0"`
	MaxAdvanceDays      *int             `gorm:"type:int"`
	MinNoticeDays       int              `gorm:"type:int;not null;default:0"`
	IsActive            bool             `gorm:"not null;default:true"`
	CreatedAt           time.Time
	UpdatedAt           time.Time
}

func (LeaveType) TableName() string { return "leave_types" }
