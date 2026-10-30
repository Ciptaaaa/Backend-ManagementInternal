package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/Ciptaaaa/Backend-ManagementInternal/models"
)

type LeaveAttachmentRepository interface {
	Create(ctx context.Context, a *models.LeaveAttachment) error
	FindActiveByRequest(ctx context.Context, leaveRequestID uuid.UUID) (*models.LeaveAttachment, error)
	FindActiveByID(ctx context.Context, leaveRequestID, attachmentID uuid.UUID) (*models.LeaveAttachment, error)
	SoftDeleteActive(ctx context.Context, attachmentID, actorID, replacedBy uuid.UUID) (int64, error)
	MarkReviewed(ctx context.Context, id uuid.UUID, status models.CertificateReviewStatus, note string, reviewerID uuid.UUID) error
	// HasOtherActiveHash mencari surat aktif lain dengan hash sama pada pengajuan
	// yang pengajuannya masih berjalan.
	HasOtherActiveHash(ctx context.Context, sha256 string, excludeRequestID uuid.UUID) (bool, error)
	HasSameUserContinuousHash(ctx context.Context, sha256 string, userID uuid.UUID, excludeRequestID uuid.UUID, continuousIDs []uuid.UUID) (bool, error)
}

type leaveAttachmentRepository struct{ db *gorm.DB }

func (r *leaveAttachmentRepository) Create(ctx context.Context, a *models.LeaveAttachment) error {
	if err := TxFrom(ctx, r.db).Create(a).Error; err != nil {
		return fmt.Errorf("create leave attachment: %w", err)
	}
	return nil
}

func (r *leaveAttachmentRepository) FindActiveByRequest(ctx context.Context, leaveRequestID uuid.UUID) (*models.LeaveAttachment, error) {
	var a models.LeaveAttachment
	err := TxFrom(ctx, r.db).
		Where("leave_request_id = ? AND deleted_at IS NULL", leaveRequestID).
		First(&a).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("find active attachment: %w", err)
	}
	return &a, nil
}

func (r *leaveAttachmentRepository) FindActiveByID(ctx context.Context, leaveRequestID, attachmentID uuid.UUID) (*models.LeaveAttachment, error) {
	var a models.LeaveAttachment
	err := TxFrom(ctx, r.db).
		Where("id = ? AND leave_request_id = ? AND deleted_at IS NULL", attachmentID, leaveRequestID).
		First(&a).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("find attachment: %w", err)
	}
	return &a, nil
}

// SoftDeleteActive menandai SATU baris surat sebagai terhapus.
//
// Sebelumnya filter memakai leave_request_id saja sehingga dua request replace
// bersamaan bisa saling menghapus baris yang baru saja dibuat (file yatim dan
// surat baru hilang). Filter memakai id baris yang dibaca di dalam transaksi.
func (r *leaveAttachmentRepository) SoftDeleteActive(ctx context.Context, attachmentID, actorID, replacedBy uuid.UUID) (int64, error) {
	res := TxFrom(ctx, r.db).Model(&models.LeaveAttachment{}).
		Where("id = ? AND deleted_at IS NULL", attachmentID).
		Updates(map[string]any{
			"deleted_at":                gorm.Expr("now()"),
			"deleted_by":                actorID,
			"replaced_by_attachment_id": replacedBy,
		})
	if res.Error != nil {
		return 0, fmt.Errorf("soft delete attachment: %w", res.Error)
	}
	return res.RowsAffected, nil
}

func (r *leaveAttachmentRepository) MarkReviewed(ctx context.Context, id uuid.UUID, status models.CertificateReviewStatus, note string, reviewerID uuid.UUID) error {
	res := TxFrom(ctx, r.db).Model(&models.LeaveAttachment{}).
		Where("id = ? AND deleted_at IS NULL AND review_status = ?", id, models.CertificatePendingReview).
		Updates(map[string]any{
			"review_status": status,
			"review_note":   note,
			"reviewed_by":   reviewerID,
			"reviewed_at":   gorm.Expr("now()"),
		})
	if res.Error != nil {
		return fmt.Errorf("mark attachment reviewed: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *leaveAttachmentRepository) HasOtherActiveHash(ctx context.Context, sha256 string, excludeRequestID uuid.UUID) (bool, error) {
	var count int64
	err := TxFrom(ctx, r.db).Raw(`
		SELECT COUNT(1)
		FROM leave_attachments a
		JOIN leave_requests lr ON lr.id = a.leave_request_id
		WHERE a.sha256 = ?
		  AND a.deleted_at IS NULL
		  AND a.leave_request_id <> ?
		  AND lr.status NOT IN ('CANCELLED', 'REJECTED')`,
		sha256, excludeRequestID).Scan(&count).Error
	if err != nil {
		return false, fmt.Errorf("check duplicate hash: %w", err)
	}
	return count > 0, nil
}

func (r *leaveAttachmentRepository) HasSameUserContinuousHash(ctx context.Context, sha256 string, userID uuid.UUID, excludeRequestID uuid.UUID, continuousIDs []uuid.UUID) (bool, error) {
	if len(continuousIDs) == 0 {
		return false, nil
	}
	var count int64
	err := TxFrom(ctx, r.db).Raw(`
		SELECT COUNT(1)
		FROM leave_attachments a
		JOIN leave_requests lr ON lr.id = a.leave_request_id
		WHERE a.sha256 = ?
		  AND a.deleted_at IS NULL
		  AND lr.user_id = ?
		  AND a.leave_request_id <> ?
		  AND a.leave_request_id IN ?`,
		sha256, userID, excludeRequestID, continuousIDs).Scan(&count).Error
	if err != nil {
		return false, fmt.Errorf("check own continuous hash: %w", err)
	}
	return count > 0, nil
}
