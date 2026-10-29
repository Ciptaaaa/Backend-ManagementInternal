package models

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

type AuditLog struct {
	ID         uuid.UUID       `gorm:"type:uuid;primaryKey"`
	ActorID    *uuid.UUID      `gorm:"type:uuid;index"`
	Action     AuditAction     `gorm:"type:varchar(60);not null;index"`
	EntityType string          `gorm:"type:varchar(40)"`
	EntityID   *uuid.UUID      `gorm:"type:uuid"`
	Metadata   json.RawMessage `gorm:"type:jsonb"`
	IP         string          `gorm:"type:varchar(45)"`
	CreatedAt  time.Time       `gorm:"index"`
}

func (AuditLog) TableName() string { return "audit_logs" }
