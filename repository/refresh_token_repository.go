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

type RefreshTokenRepository interface {
	Create(ctx context.Context, t *models.RefreshToken) error
	FindByHash(ctx context.Context, hash string) (*models.RefreshToken, error)
	Rotate(ctx context.Context, oldID, newID uuid.UUID, now time.Time) error
	Revoke(ctx context.Context, id uuid.UUID, reason models.RevokeReason, now time.Time) error
	RevokeAllForUser(ctx context.Context, userID uuid.UUID, reason models.RevokeReason, now time.Time) error
	RevokeByID(ctx context.Context, id uuid.UUID, reason models.RevokeReason, now time.Time) error
}

type refreshTokenRepository struct{ db *gorm.DB }

func (r *refreshTokenRepository) Create(ctx context.Context, t *models.RefreshToken) error {
	if err := TxFrom(ctx, r.db).Create(t).Error; err != nil {
		return fmt.Errorf("create refresh token: %w", err)
	}
	return nil
}

func (r *refreshTokenRepository) FindByHash(ctx context.Context, hash string) (*models.RefreshToken, error) {
	var t models.RefreshToken
	err := TxFrom(ctx, r.db).Where("token_hash = ?", hash).First(&t).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("find refresh token: %w", err)
	}
	return &t, nil
}

func (r *refreshTokenRepository) Rotate(ctx context.Context, oldID, newID uuid.UUID, now time.Time) error {
	res := TxFrom(ctx, r.db).Model(&models.RefreshToken{}).
		Where("id = ? AND revoked_at IS NULL", oldID).
		Updates(map[string]any{
			"revoked_at":    now,
			"revoke_reason": models.RevokeRotated,
			"replaced_by":   newID,
		})
	if res.Error != nil {
		return fmt.Errorf("rotate refresh token: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *refreshTokenRepository) Revoke(ctx context.Context, id uuid.UUID, reason models.RevokeReason, now time.Time) error {
	res := TxFrom(ctx, r.db).Model(&models.RefreshToken{}).
		Where("id = ? AND revoked_at IS NULL", id).
		Updates(map[string]any{"revoked_at": now, "revoke_reason": reason})
	if res.Error != nil {
		return fmt.Errorf("revoke refresh token: %w", res.Error)
	}
	return nil
}

func (r *refreshTokenRepository) RevokeByID(ctx context.Context, id uuid.UUID, reason models.RevokeReason, now time.Time) error {
	return r.Revoke(ctx, id, reason, now)
}

func (r *refreshTokenRepository) RevokeAllForUser(ctx context.Context, userID uuid.UUID, reason models.RevokeReason, now time.Time) error {
	err := TxFrom(ctx, r.db).Model(&models.RefreshToken{}).
		Where("user_id = ? AND revoked_at IS NULL", userID).
		Updates(map[string]any{"revoked_at": now, "revoke_reason": reason}).Error
	if err != nil {
		return fmt.Errorf("revoke all refresh tokens: %w", err)
	}
	return nil
}
