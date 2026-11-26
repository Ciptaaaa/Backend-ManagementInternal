package models

import (
	"time"

	"github.com/google/uuid"
)

type Reimbursement struct {
	ID                 uuid.UUID           `gorm:"type:uuid;primaryKey"`
	UserID             uuid.UUID           `gorm:"type:uuid;not null;index"`
	CategoryID         uuid.UUID           `gorm:"type:uuid;not null;index"`
	Title              string              `gorm:"type:varchar(150);not null"`
	Description        *string             `gorm:"type:text"`
	Amount             int64               `gorm:"type:bigint;not null"`
	ApprovedAmount     *int64              `gorm:"type:bigint"`
	ExpenseDate        time.Time           `gorm:"type:date;not null"`
	Status             ReimbursementStatus `gorm:"type:varchar(20);not null"`
	DuplicateSuspected bool                `gorm:"not null;default:false"`
	ReviewedBy         *uuid.UUID          `gorm:"type:uuid"`
	ReviewedAt         *time.Time          `gorm:"type:timestamptz"`
	ReviewNote         *string             `gorm:"type:text"`
	PaidBy             *uuid.UUID          `gorm:"type:uuid"`
	PaidAt             *time.Time          `gorm:"type:timestamptz"`
	PaymentNote        *string             `gorm:"type:text"`
	CancelledAt        *time.Time          `gorm:"type:timestamptz"`
	CancelReason       *CancelReason       `gorm:"type:varchar(40)"`
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

func (Reimbursement) TableName() string { return "reimbursements" }
