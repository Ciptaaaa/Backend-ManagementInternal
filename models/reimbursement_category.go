package models

import (
	"time"

	"github.com/google/uuid"
)

type ReimbursementCategory struct {
	ID        uuid.UUID `gorm:"type:uuid;primaryKey"`
	Code      string    `gorm:"type:varchar(30);not null;uniqueIndex"`
	Name      string    `gorm:"type:varchar(100);not null"`
	MaxAmount *int64    `gorm:"type:bigint"`
	IsActive  bool      `gorm:"not null;default:true"`
	CreatedAt time.Time
	UpdatedAt time.Time
}

func (ReimbursementCategory) TableName() string { return "reimbursement_categories" }
