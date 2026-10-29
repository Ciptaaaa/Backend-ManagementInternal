package repository

import (
	"context"
	"encoding/json"
	"fmt"

	"gorm.io/gorm"

	"github.com/Ciptaaaa/Backend-ManagementInternal/models"
)

type ListAuditFilter struct {
	Action     *models.AuditAction
	EntityType string
	EntityID   *string
	Page       int
	Limit      int
}

type AuditLogRepository interface {
	Create(ctx context.Context, log *models.AuditLog) error
	List(ctx context.Context, f ListAuditFilter) ([]models.AuditLog, int64, error)
}

type auditLogRepository struct{ db *gorm.DB }

func (r *auditLogRepository) Create(ctx context.Context, log *models.AuditLog) error {
	if err := TxFrom(ctx, r.db).Create(log).Error; err != nil {
		return fmt.Errorf("create audit log: %w", err)
	}
	return nil
}

func (r *auditLogRepository) List(ctx context.Context, f ListAuditFilter) ([]models.AuditLog, int64, error) {
	q := TxFrom(ctx, r.db).Model(&models.AuditLog{})
	if f.Action != nil {
		q = q.Where("action = ?", *f.Action)
	}
	if f.EntityType != "" {
		q = q.Where("entity_type = ?", f.EntityType)
	}
	if f.EntityID != nil {
		q = q.Where("entity_id = ?", *f.EntityID)
	}

	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("count audit logs: %w", err)
	}

	var logs []models.AuditLog
	err := q.Order("created_at DESC").
		Offset((f.Page - 1) * f.Limit).
		Limit(f.Limit).
		Find(&logs).Error
	if err != nil {
		return nil, 0, fmt.Errorf("list audit logs: %w", err)
	}
	return logs, total, nil
}

func MarshalMetadata(v any) (json.RawMessage, error) {
	if v == nil {
		return nil, nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("marshal metadata: %w", err)
	}
	return b, nil
}
