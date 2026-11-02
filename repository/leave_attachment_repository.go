package repository

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/Ciptaaaa/Backend-ManagementInternal/models"
)

type LeaveAttachmentRepository interface {
	Create(ctx context.Context, a *models.LeaveAttachment) error
	FindActiveByRequest(ctx context.Context, leaveRequestID uuid.UUID) (*models.LeaveAttachment, error)
	FindActiveByID(ctx context.Context, leaveRequestID, attachmentID uuid.UUID) (*models.LeaveAttachment, error)
	// LockPendingForUpdate mengunci baris surat PENDING_REVIEW yang aktif.
	// Dipanggil SETELAH FetchActiveForUpdate memegang kunci baris surat.
	LockPendingForUpdate(ctx context.Context, leaveRequestID uuid.UUID) (bool, error)
	// FetchActiveForUpdate mengambil surat aktif TERBARU seolah transaksi ini
	// dibuka setelah transaksi lain yang menunggu giliran selesai.
	FetchActiveForUpdate(ctx context.Context, leaveRequestID uuid.UUID) (*models.LeaveAttachment, error)
	SoftDeleteActive(ctx context.Context, attachmentID, actorID, replacedBy uuid.UUID) error
	MarkReviewed(ctx context.Context, id uuid.UUID, status models.CertificateReviewStatus, note string, reviewerID uuid.UUID) error
	// HasOtherActiveHash mencari surat aktif lain dengan hash sama pada pengajuan
	// yang pengajuannya masih berjalan.
	HasOtherActiveHash(ctx context.Context, sha256 string, excludeRequestID uuid.UUID) (bool, error)
	HasSameUserContinuousHash(ctx context.Context, sha256 string, userID uuid.UUID, excludeRequestID uuid.UUID, continuousIDs []uuid.UUID) (bool, error)
}

var (
	// ErrCertificateFinal: surat sudah VALID dan tidak boleh diganti.
	ErrCertificateFinal = errors.New("certificate already valid")
	// ErrCertificateReviewed: surat sudah pernah dinilai admin.
	ErrCertificateReviewed = errors.New("certificate already reviewed")
	// ErrDuplicateActive: sudah ada surat aktif pada pengajuan yang sama.
	ErrDuplicateActive = errors.New("active attachment already exists")
)

type leaveAttachmentRepository struct{ db *gorm.DB }

func (r *leaveAttachmentRepository) Create(ctx context.Context, a *models.LeaveAttachment) error {
	if err := TxFrom(ctx, r.db).Create(a).Error; err != nil {
		return fmt.Errorf("create leave attachment: %w", err)
	}
	return nil
}

// lockPendingQuery mengunci baris surat PENDING_REVIEW yang masih aktif untuk
// satu pengajuan. Pemanggil WAJIB sudah memegang kunci baris surat (lihat
// FetchActiveForUpdate), sehingga snapshot yang dipakai adalah snapshot
// terbaru, bukan data yang dibaca sebelum menunggu.
//
// Unique index surat aktif membuat paling banyak satu baris yang cocok.
const lockPendingQuery = `
	SELECT EXISTS (
		SELECT 1 FROM leave_attachments
		WHERE leave_request_id = ? AND deleted_at IS NULL
		  AND storage_public_id <> ''
		  AND review_status = 'PENDING_REVIEW'
		FOR UPDATE
	)`

// LockPendingForUpdate mengembalikan apakah pengajuan masih memiliki
// PENDING_REVIEW aktif setelah transaksi ini memegang kunci baris suratnya.
func (r *leaveAttachmentRepository) LockPendingForUpdate(ctx context.Context, leaveRequestID uuid.UUID) (bool, error) {
	var hasPending bool
	if err := TxFrom(ctx, r.db).Raw(lockPendingQuery, leaveRequestID).Scan(&hasPending).Error; err != nil {
		return false, fmt.Errorf("lock pending attachment: %w", err)
	}
	return hasPending, nil
}

// lockActiveQuery mengunci SEMUA baris surat aktif satu pengajuan. NULL pada
// hasil "stale" berarti pengajuan belum punya surat sama sekali.
const lockActiveQuery = `
	SELECT
		(SELECT status FROM leave_requests WHERE id = $1) AS status,
		(SELECT id FROM leave_attachments
			WHERE leave_request_id = $1 AND deleted_at IS NULL
			ORDER BY id DESC LIMIT 1) AS stale
	FROM (
		SELECT 1 FROM leave_attachments
		WHERE leave_request_id = $1 AND deleted_at IS NULL
		FOR UPDATE
	) AS locked`

// FetchActiveForUpdate mengunci baris surat pengajuan lalu MENGULANG pembacaan
// pada snapshot baru. Snapshot baru inilah yang membuat keputusan "surat sudah
// VALID, tidak boleh diganti" selalu berasal dari transaksi yang sudah selesai,
// bukan data lama yang dibaca sebelum menunggu kunci.
//
// Dua langkah dipakai karena PostgreSQL tidak mengizinkan FOR UPDATE pada query
// yang memakai agregat/DISTINCT; penguncian dilakukan lewat subquery, lalu baris
// dibaca ulang dengan SELECT biasa.
func (r *leaveAttachmentRepository) FetchActiveForUpdate(ctx context.Context, leaveRequestID uuid.UUID) (*models.LeaveAttachment, error) {
	db := TxFrom(ctx, r.db)
	var lock struct {
		Status models.RequestStatus `gorm:"column:status"`
		Stale  *uuid.UUID           `gorm:"column:stale"`
	}
	if err := db.Raw(lockActiveQuery, leaveRequestID).Scan(&lock).Error; err != nil {
		return nil, fmt.Errorf("lock active attachment: %w", err)
	}
	if lock.Stale == nil {
		return nil, ErrNotFound
	}

	var a models.LeaveAttachment
	err := db.Raw(`
		SELECT id, leave_request_id, uploaded_by, storage_public_id,
			resource_type, original_name, mime_type, size_bytes, width, height,
			sha256, review_status, review_note, reviewed_by, reviewed_at,
			deleted_at, deleted_by, replaced_by_attachment_id, created_at
		FROM leave_attachments
		WHERE leave_request_id = ? AND deleted_at IS NULL
		ORDER BY id DESC LIMIT 1`, leaveRequestID).Scan(&a).Error
	if err != nil {
		return nil, fmt.Errorf("fetch active attachment: %w", err)
	}
	if a.ID == uuid.Nil {
		return nil, ErrNotFound
	}
	return &a, nil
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

// SoftDeleteActive menandai SATU baris surat sebagai terhapus. Pemanggil wajib
// sudah mengunci baris ini (ClaimActiveForUpdate); RowAffected 0 berarti baris
// berubah di luar dugaan dan transaksi dibatalkan, bukan dibiarkan lanjut.
//
// Sebelumnya filter memakai leave_request_id saja sehingga dua request replace
// bersamaan bisa saling menghapus baris yang baru saja dibuat (file yatim dan
// surat baru hilang).
func (r *leaveAttachmentRepository) SoftDeleteActive(ctx context.Context, attachmentID, actorID, replacedBy uuid.UUID) error {
	res := TxFrom(ctx, r.db).Model(&models.LeaveAttachment{}).
		Where("id = ? AND deleted_at IS NULL", attachmentID).
		Updates(map[string]any{
			"deleted_at":                gorm.Expr("now()"),
			"deleted_by":                actorID,
			"replaced_by_attachment_id": replacedBy,
		})
	if res.Error != nil {
		return fmt.Errorf("soft delete attachment: %w", res.Error)
	}
	if res.RowsAffected != 1 {
		return ErrCertificateReviewed
	}
	return nil
}

// MarkReviewed hanya mengubah baris yang masih aktif dan belum dinilai. Bila 0
// baris berubah, pemanggil membedakan "sudah dinilai" dari "sudah terhapus".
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
		return ErrCertificateReviewed
	}
	return nil
}

// isAttachmentGuardError mendeteksi penolakan trigger guard (surat VALID final
// atau bob.tx_token tidak diset) agar bisa dipetakan ke error bisnis.
func isAttachmentGuardError(err error) bool {
	msg := err.Error()
	return strings.Contains(msg, "CERTIFICATE_ALREADY_VALID") ||
		strings.Contains(msg, "bob.tx_token")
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
