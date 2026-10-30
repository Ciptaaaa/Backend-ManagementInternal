package models

import (
	"time"

	"github.com/google/uuid"
)

type HolidayType string

const (
	HolidayNational        HolidayType = "NATIONAL"
	HolidayCollectiveLeave HolidayType = "COLLECTIVE_LEAVE"
)

type HolidaySource string

const (
	HolidaySourceAPI    HolidaySource = "API"
	HolidaySourceManual HolidaySource = "MANUAL"
)

type Holiday struct {
	ID           uuid.UUID     `gorm:"type:uuid;primaryKey"`
	Date         time.Time     `gorm:"type:date;not null;uniqueIndex"`
	Name         string        `gorm:"type:varchar(200);not null"`
	Description  string        `gorm:"type:text"`
	HolidayType  HolidayType   `gorm:"type:varchar(30);not null"`
	Source       HolidaySource `gorm:"type:varchar(20);not null"`
	IsActive     bool          `gorm:"not null;default:true"`
	IsOverridden bool          `gorm:"not null;default:false"`
	OverrideNote *string       `gorm:"type:text"`
	// ExternalID berasal dari provider, dipakai menelusuri asal data.
	ExternalID   *string    `gorm:"type:varchar(100)"`
	LastSyncedAt *time.Time `gorm:"type:timestamptz"`
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

func (Holiday) TableName() string { return "holidays" }
