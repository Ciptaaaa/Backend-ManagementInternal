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

var ErrDuplicateCategory = errors.New("duplicate reimbursement category")

type ReimbursementCategoryRepository interface {
	ListActive(ctx context.Context) ([]models.ReimbursementCategory, error)
	ListAll(ctx context.Context) ([]models.ReimbursementCategory, error)
	FindByID(ctx context.Context, id uuid.UUID) (*models.ReimbursementCategory, error)
	FindByCode(ctx context.Context, code string) (*models.ReimbursementCategory, error)
	Create(ctx context.Context, c *models.ReimbursementCategory) error
	Update(ctx context.Context, c *models.ReimbursementCategory) error
}

type reimbursementCategoryRepository struct{ db *gorm.DB }

func (r *reimbursementCategoryRepository) ListActive(ctx context.Context) ([]models.ReimbursementCategory, error) {
	var out []models.ReimbursementCategory
	if err := TxFrom(ctx, r.db).Where("is_active = ?", true).Order("code").Find(&out).Error; err != nil {
		return nil, fmt.Errorf("list active categories: %w", err)
	}
	return out, nil
}

func (r *reimbursementCategoryRepository) ListAll(ctx context.Context) ([]models.ReimbursementCategory, error) {
	var out []models.ReimbursementCategory
	if err := TxFrom(ctx, r.db).Order("code").Find(&out).Error; err != nil {
		return nil, fmt.Errorf("list all categories: %w", err)
	}
	return out, nil
}

func (r *reimbursementCategoryRepository) FindByID(ctx context.Context, id uuid.UUID) (*models.ReimbursementCategory, error) {
	var c models.ReimbursementCategory
	err := TxFrom(ctx, r.db).Where("id = ?", id).First(&c).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("find category %s: %w", id, err)
	}
	return &c, nil
}

func (r *reimbursementCategoryRepository) FindByCode(ctx context.Context, code string) (*models.ReimbursementCategory, error) {
	var c models.ReimbursementCategory
	err := TxFrom(ctx, r.db).Where("code = ?", code).First(&c).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("find category code %s: %w", code, err)
	}
	return &c, nil
}

func (r *reimbursementCategoryRepository) Create(ctx context.Context, c *models.ReimbursementCategory) error {
	if err := TxFrom(ctx, r.db).Create(c).Error; err != nil {
		if isUniqueViolation(err, "") {
			return ErrDuplicateCategory
		}
		return fmt.Errorf("create category: %w", err)
	}
	return nil
}

func (r *reimbursementCategoryRepository) Update(ctx context.Context, c *models.ReimbursementCategory) error {
	if err := TxFrom(ctx, r.db).Save(c).Error; err != nil {
		if isUniqueViolation(err, "") {
			return ErrDuplicateCategory
		}
		return fmt.Errorf("update category: %w", err)
	}
	return nil
}

type ListReimbursementFilter struct {
	UserID     *uuid.UUID
	CategoryID *uuid.UUID
	Status     *models.ReimbursementStatus
	DateFrom   *time.Time
	DateTo     *time.Time
	Duplicate  *bool
	Page       int
	Limit      int
}

type ReimbursementRepository interface {
	Create(ctx context.Context, r *models.Reimbursement) error
	FindByID(ctx context.Context, id uuid.UUID) (*models.Reimbursement, error)
	ListByUser(ctx context.Context, f ListReimbursementFilter) ([]models.Reimbursement, int64, error)
	ListAll(ctx context.Context, f ListReimbursementFilter) ([]models.Reimbursement, int64, error)
	UpdateStatus(ctx context.Context, id uuid.UUID, from []models.ReimbursementStatus, patch map[string]any) (bool, error)
	CancelPendingByUser(ctx context.Context, userID uuid.UUID, reason models.CancelReason, now time.Time) (int64, error)
}

type reimbursementRepository struct{ db *gorm.DB }

func (r *reimbursementRepository) Create(ctx context.Context, item *models.Reimbursement) error {
	if err := TxFrom(ctx, r.db).Create(item).Error; err != nil {
		return fmt.Errorf("create reimbursement: %w", err)
	}
	return nil
}

func (r *reimbursementRepository) FindByID(ctx context.Context, id uuid.UUID) (*models.Reimbursement, error) {
	var item models.Reimbursement
	err := TxFrom(ctx, r.db).Where("id = ?", id).First(&item).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("find reimbursement %s: %w", id, err)
	}
	return &item, nil
}

func (r *reimbursementRepository) ListByUser(ctx context.Context, f ListReimbursementFilter) ([]models.Reimbursement, int64, error) {
	q := TxFrom(ctx, r.db).Model(&models.Reimbursement{}).Where("user_id = ?", *f.UserID)
	return r.list(ctx, q, f)
}

func (r *reimbursementRepository) ListAll(ctx context.Context, f ListReimbursementFilter) ([]models.Reimbursement, int64, error) {
	q := TxFrom(ctx, r.db).Model(&models.Reimbursement{})
	if f.UserID != nil {
		q = q.Where("user_id = ?", *f.UserID)
	}
	return r.list(ctx, q, f)
}

func (r *reimbursementRepository) list(ctx context.Context, q *gorm.DB, f ListReimbursementFilter) ([]models.Reimbursement, int64, error) {
	if f.CategoryID != nil {
		q = q.Where("category_id = ?", *f.CategoryID)
	}
	if f.Status != nil {
		q = q.Where("status = ?", *f.Status)
	}
	if f.DateFrom != nil {
		q = q.Where("expense_date >= ?", *f.DateFrom)
	}
	if f.DateTo != nil {
		q = q.Where("expense_date <= ?", *f.DateTo)
	}
	if f.Duplicate != nil {
		q = q.Where("duplicate_suspected = ?", *f.Duplicate)
	}

	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("count reimbursements: %w", err)
	}

	var out []models.Reimbursement
	err := q.Order("created_at DESC").
		Offset((f.Page - 1) * f.Limit).
		Limit(f.Limit).
		Find(&out).Error
	if err != nil {
		return nil, 0, fmt.Errorf("list reimbursements: %w", err)
	}
	return out, total, nil
}

func (r *reimbursementRepository) UpdateStatus(ctx context.Context, id uuid.UUID, from []models.ReimbursementStatus, patch map[string]any) (bool, error) {
	res := TxFrom(ctx, r.db).Model(&models.Reimbursement{}).
		Where("id = ? AND status IN ?", id, from).
		Updates(patch)
	if res.Error != nil {
		return false, fmt.Errorf("update reimbursement status: %w", res.Error)
	}
	return res.RowsAffected == 1, nil
}

func (r *reimbursementRepository) CancelPendingByUser(ctx context.Context, userID uuid.UUID, reason models.CancelReason, now time.Time) (int64, error) {
	res := TxFrom(ctx, r.db).Model(&models.Reimbursement{}).
		Where("user_id = ? AND status = ?", userID, models.ReimbStatusPending).
		Updates(map[string]any{
			"status":        models.ReimbStatusCancelled,
			"cancelled_at":  now,
			"cancel_reason": reason,
			"updated_at":    now,
		})
	if res.Error != nil {
		return 0, fmt.Errorf("cancel pending reimbursements: %w", res.Error)
	}
	return res.RowsAffected, nil
}

type ReimbursementAttachmentRepository interface {
	CreateBatch(ctx context.Context, items []models.ReimbursementAttachment) error
	ListByReimbursement(ctx context.Context, reimbursementID uuid.UUID) ([]models.ReimbursementAttachment, error)
	FindByID(ctx context.Context, reimbursementID, attachmentID uuid.UUID) (*models.ReimbursementAttachment, error)
	HasOtherActiveHashes(ctx context.Context, hashes []string, excludeReimbursementID uuid.UUID) (bool, error)
}

type reimbursementAttachmentRepository struct{ db *gorm.DB }

func (r *reimbursementAttachmentRepository) CreateBatch(ctx context.Context, items []models.ReimbursementAttachment) error {
	if len(items) == 0 {
		return nil
	}
	if err := TxFrom(ctx, r.db).Create(&items).Error; err != nil {
		return fmt.Errorf("create reimbursement attachments: %w", err)
	}
	return nil
}

func (r *reimbursementAttachmentRepository) ListByReimbursement(ctx context.Context, reimbursementID uuid.UUID) ([]models.ReimbursementAttachment, error) {
	var out []models.ReimbursementAttachment
	err := TxFrom(ctx, r.db).
		Where("reimbursement_id = ?", reimbursementID).
		Order("created_at ASC").
		Find(&out).Error
	if err != nil {
		return nil, fmt.Errorf("list reimbursement attachments: %w", err)
	}
	return out, nil
}

func (r *reimbursementAttachmentRepository) FindByID(ctx context.Context, reimbursementID, attachmentID uuid.UUID) (*models.ReimbursementAttachment, error) {
	var a models.ReimbursementAttachment
	err := TxFrom(ctx, r.db).
		Where("id = ? AND reimbursement_id = ?", attachmentID, reimbursementID).
		First(&a).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("find reimbursement attachment: %w", err)
	}
	return &a, nil
}

func (r *reimbursementAttachmentRepository) HasOtherActiveHashes(ctx context.Context, hashes []string, excludeReimbursementID uuid.UUID) (bool, error) {
	if len(hashes) == 0 {
		return false, nil
	}
	var count int64
	err := TxFrom(ctx, r.db).Raw(`
		SELECT COUNT(1)
		FROM reimbursement_attachments a
		JOIN reimbursements r ON r.id = a.reimbursement_id
		WHERE a.sha256 IN ?
		  AND a.reimbursement_id <> ?
		  AND r.status NOT IN ('CANCELLED', 'REJECTED')`,
		hashes, excludeReimbursementID).Scan(&count).Error
	if err != nil {
		return false, fmt.Errorf("check duplicate receipt hash: %w", err)
	}
	return count > 0, nil
}
