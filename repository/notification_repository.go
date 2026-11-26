package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/Ciptaaaa/Backend-ManagementInternal/models"
)

type NotificationRepository interface {
	Create(ctx context.Context, n *models.Notification) error
	FindByID(ctx context.Context, id uuid.UUID) (*models.Notification, error)
	ClaimPendingDue(ctx context.Context, now time.Time, limit int) ([]models.Notification, error)
	MarkSent(ctx context.Context, id uuid.UUID, now time.Time) error
	MarkRetryOrFailed(ctx context.Context, id uuid.UUID, attempts int, nextAttempt time.Time, errMsg string, failed bool) error
	ListFailed(ctx context.Context, page, limit int) ([]models.Notification, int64, error)
	ResetForResend(ctx context.Context, id uuid.UUID, now time.Time) error
}

type notificationRepository struct{ db *gorm.DB }

func (r *notificationRepository) Create(ctx context.Context, n *models.Notification) error {
	if err := TxFrom(ctx, r.db).Create(n).Error; err != nil {
		return fmt.Errorf("create notification: %w", err)
	}
	return nil
}

func (r *notificationRepository) FindByID(ctx context.Context, id uuid.UUID) (*models.Notification, error) {
	var n models.Notification
	err := TxFrom(ctx, r.db).Where("id = ?", id).First(&n).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("find notification %s: %w", id, err)
	}
	return &n, nil
}

func (r *notificationRepository) ClaimPendingDue(ctx context.Context, now time.Time, limit int) ([]models.Notification, error) {
	var out []models.Notification
	err := TxFrom(ctx, r.db).Raw(`
		SELECT * FROM notifications
		WHERE status = 'PENDING' AND next_attempt_at <= ?
		ORDER BY next_attempt_at ASC
		LIMIT ?
		FOR UPDATE SKIP LOCKED`, now, limit).Scan(&out).Error
	if err != nil {
		return nil, fmt.Errorf("claim pending notifications: %w", err)
	}
	return out, nil
}

func (r *notificationRepository) MarkSent(ctx context.Context, id uuid.UUID, now time.Time) error {
	err := TxFrom(ctx, r.db).Model(&models.Notification{}).
		Where("id = ?", id).
		Updates(map[string]any{
			"status":     models.NotifStatusSent,
			"sent_at":    now,
			"last_error": nil,
		}).Error
	if err != nil {
		return fmt.Errorf("mark notification sent: %w", err)
	}
	return nil
}

func (r *notificationRepository) MarkRetryOrFailed(ctx context.Context, id uuid.UUID, attempts int, nextAttempt time.Time, errMsg string, failed bool) error {
	status := models.NotifStatusPending
	if failed {
		status = models.NotifStatusFailed
	}
	err := TxFrom(ctx, r.db).Model(&models.Notification{}).
		Where("id = ?", id).
		Updates(map[string]any{
			"status":          status,
			"attempts":        attempts,
			"next_attempt_at": nextAttempt,
			"last_error":      errMsg,
		}).Error
	if err != nil {
		return fmt.Errorf("update notification failure: %w", err)
	}
	return nil
}

func (r *notificationRepository) ListFailed(ctx context.Context, page, limit int) ([]models.Notification, int64, error) {
	q := TxFrom(ctx, r.db).Model(&models.Notification{}).Where("status = ?", models.NotifStatusFailed)
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("count failed notifications: %w", err)
	}
	var out []models.Notification
	err := q.Order("created_at DESC").Offset((page - 1) * limit).Limit(limit).Find(&out).Error
	if err != nil {
		return nil, 0, fmt.Errorf("list failed notifications: %w", err)
	}
	return out, total, nil
}

func (r *notificationRepository) ResetForResend(ctx context.Context, id uuid.UUID, now time.Time) error {
	res := TxFrom(ctx, r.db).Model(&models.Notification{}).
		Where("id = ?", id).
		Updates(map[string]any{
			"status":          models.NotifStatusPending,
			"next_attempt_at": now,
			"last_error":      nil,
		})
	if res.Error != nil {
		return fmt.Errorf("reset notification: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}
