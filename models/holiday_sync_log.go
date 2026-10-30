package models

import (
	"time"

	"github.com/google/uuid"
)

// HolidaySyncStatus menandai hasil satu percobaan sinkronisasi.
type HolidaySyncStatus string

const (
	HolidaySyncSuccess HolidaySyncStatus = "SUCCESS"
	// EMPTY berarti sumber membalas sukses tetapi tanpa data. Diperlakukan
	// sebagai kegagalan agar cache tidak terhapus.
	HolidaySyncEmpty  HolidaySyncStatus = "EMPTY"
	HolidaySyncFailed HolidaySyncStatus = "FAILED"
)

// HolidaySyncLog mencatat riwayat sinkronisasi hari libur.
type HolidaySyncLog struct {
	ID                 uuid.UUID         `gorm:"type:uuid;primaryKey"`
	Year               int               `gorm:"not null;index"`
	Status             HolidaySyncStatus `gorm:"type:varchar(20);not null"`
	Provider           string            `gorm:"type:varchar(40);not null"`
	ItemsReceived      int               `gorm:"not null;default:0"`
	ItemsRejected      int               `gorm:"not null;default:0"`
	ItemsUpserted      int               `gorm:"not null;default:0"`
	Error              *string           `gorm:"type:text"`
	NeedsRecalculation bool              `gorm:"not null;default:false"`
	CreatedAt          time.Time
}

func (HolidaySyncLog) TableName() string { return "holidays_sync_log" }
