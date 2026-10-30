package services

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/Ciptaaaa/Backend-ManagementInternal/models"
	"github.com/Ciptaaaa/Backend-ManagementInternal/repository"
	"github.com/Ciptaaaa/Backend-ManagementInternal/storage"
	"github.com/Ciptaaaa/Backend-ManagementInternal/utils/apperror"
)

// UpsertCertificate melampirkan atau MENGGANTI surat dokter. Satu surat aktif
// per pengajuan: surat lama di-soft-delete lalu file-nya dihapus setelah commit.
func (s *LeaveService) UpsertCertificate(ctx context.Context, actorID, leaveID uuid.UUID, file FileUpload) (*models.LeaveAttachment, error) {
	lr, err := s.leaveReqs.FindByID(ctx, leaveID)
	if err != nil {
		return nil, notFoundOr(err, "Pengajuan tidak ditemukan")
	}
	if lr.UserID != actorID {
		return nil, apperror.NotFound("Pengajuan tidak ditemukan")
	}
	if lr.Status != models.StatusPending && lr.Status != models.StatusApproved {
		return nil, apperror.Conflict("INVALID_STATUS_TRANSITION",
			"Pengajuan yang sudah selesai tidak menerima surat")
	}

	lt, err := s.leaveTypes.FindByID(ctx, lr.LeaveTypeID)
	if err != nil {
		return nil, err
	}
	if lt.AttachmentPolicy == models.AttachmentNone {
		return nil, apperror.Unprocessable("ATTACHMENT_NOT_ALLOWED",
			"Jenis cuti ini tidak menerima lampiran")
	}

	now := s.clock.Now()
	if lr.CertificateDueAt != nil && now.After(*lr.CertificateDueAt) {
		return nil, apperror.Conflict("CERTIFICATE_DEADLINE_PASSED",
			"Batas waktu unggah surat sudah lewat")
	}

	previous, err := s.attach.FindActiveByRequest(ctx, leaveID)
	if err != nil && !errors.Is(err, repository.ErrNotFound) {
		return nil, err
	}
	// Surat yang sudah VALID bersifat final (PRD 5.3). Menggantinya akan
	// menghapus bukti yang sudah diverifikasi admin dan mereset penilaian.
	if previous != nil && previous.ReviewStatus == models.CertificateValid {
		return nil, apperror.Conflict("CERTIFICATE_ALREADY_VALID",
			"Surat sudah dinyatakan valid dan tidak dapat diganti")
	}

	uploaded, err := s.files.Upload(ctx, storage.UploadInput{
		FileName: file.FileName,
		MimeType: file.MimeType,
		Data:     file.Data,
		Folder: storage.AttachmentFolder(
			s.env, actorID, storage.FolderSickNotes, leaveID,
		),
	})
	if err != nil {
		return nil, storageError(err)
	}

	newID := uuid.New()
	_, consecutiveIDs, err := s.consecutiveExisting(ctx, lr.UserID, lr.LeaveTypeID, &lr.ID)
	if err != nil {
		_ = s.deleteFile(ctx, uploaded)
		return nil, err
	}

	duplicate, err := s.detectDuplicate(ctx, uploaded.SHA256, lr.UserID, lr.ID, consecutiveIDs)
	if err != nil {
		_ = s.deleteFile(ctx, uploaded)
		return nil, err
	}

	action := models.AuditCertificateAdded
	if previous != nil {
		action = models.AuditCertificateReplaced
	}

	err = s.tx.WithTx(ctx, func(ctx context.Context) error {
		if err := s.leaveReqs.SetTxToken(ctx); err != nil {
			return err
		}
		chargedID := lr.ChargedLeaveTypeID
		if _, err := s.balances.LockForUpdate(ctx, lr.UserID, chargedID, lr.LeaveYear); err != nil {
			return err
		}

		if previous != nil {
			// Hapus HANYA baris yang kita baca sebelumnya, dan pastikan ia
			// masih aktif. Bila sudah diganti request lain, batalkan agar
			// tidak muncul dua surat aktif atau file yatim.
			n, err := s.attach.SoftDeleteActive(ctx, previous.ID, actorID, newID)
			if err != nil {
				return err
			}
			if n != 1 {
				return apperror.Conflict("CERTIFICATE_REPLACED_CONCURRENTLY",
					"Surat sudah diganti oleh permintaan lain. Muat ulang lalu coba lagi.")
			}
		} else {
			// Verifikasi ulang di dalam transaksi: bisa saja surat dibuat
			// request lain setelah pembacaan awal, sehingga insert kita
			// akan melanggar unique index surat aktif.
			if existing, err := s.attach.FindActiveByRequest(ctx, lr.ID); err == nil && existing != nil {
				return apperror.Conflict("CERTIFICATE_REPLACED_CONCURRENTLY",
					"Surat baru saja diunggah oleh permintaan lain. Muat ulang lalu coba lagi.")
			}
		}

		att := &models.LeaveAttachment{
			ID:              newID,
			LeaveRequestID:  lr.ID,
			UploadedBy:      actorID,
			StoragePublicID: uploaded.PublicID,
			ResourceType:    uploaded.ResourceType,
			OriginalName:    sanitizeFileName(file.FileName),
			MimeType:        uploaded.MimeType,
			SizeBytes:       uploaded.SizeBytes,
			Width:           uploaded.Width,
			Height:          uploaded.Height,
			SHA256:          uploaded.SHA256,
			ReviewStatus:    models.CertificatePendingReview,
			CreatedAt:       now,
		}
		if err := s.attach.Create(ctx, att); err != nil {
			return err
		}

		// Surat baru berstatus PENDING_REVIEW dianggap sah sementara sehingga
		// potongan menjadi 0 sampai admin menilainya INVALID (PRD 5.3).
		if err := s.leaveReqs.UpdateDeducted(ctx, lr.ID, 0); err != nil {
			return err
		}
		if duplicate && !lr.DuplicateSuspected {
			if err := s.markDuplicate(ctx, lr.ID); err != nil {
				return err
			}
		}

		return s.audit.Record(ctx, AuditInput{
			ActorID:    &actorID,
			Action:     action,
			EntityType: "leave_attachment",
			EntityID:   &newID,
			Metadata:   map[string]any{"leave_request_id": lr.ID},
		})
	})
	if err != nil {
		_ = s.deleteFile(ctx, uploaded)
		return nil, err
	}

	if previous != nil {
		if err := s.deleteFileByPublicID(ctx, previous.StoragePublicID, previous.ResourceType); err != nil {
			// File lama gagal dihapus: catat agar bisa dibersihkan job terjadwal.
			_ = s.audit.Record(ctx, AuditInput{
				ActorID:    &actorID,
				Action:     models.AuditAttachmentDeleteFailed,
				EntityType: "leave_attachment",
				EntityID:   &previous.ID,
				Metadata:   map[string]any{"public_id": previous.StoragePublicID, "error": err.Error()},
			})
		}
	}

	var created models.LeaveAttachment
	if err := s.tx.WithTx(ctx, func(ctx context.Context) error {
		att, err := s.attach.FindActiveByID(ctx, lr.ID, newID)
		if err != nil {
			return err
		}
		created = *att
		return nil
	}); err != nil {
		return nil, err
	}
	return &created, nil
}

type ReviewCertificateInput struct {
	AdminID                uuid.UUID
	LeaveID                uuid.UUID
	AttachmentID           uuid.UUID
	Status                 models.CertificateReviewStatus
	Note                   string
	ConfirmNegativeBalance bool
}

type ReviewCertificateResult struct {
	RemainingAfter int  `json:"remaining_after"`
	IsNegative     bool `json:"is_negative"`
}

// ReviewCertificate menilai surat VALID atau INVALID. INVALID mengembalikan
// potongan kuota; bila saldo menjadi minus wajib konfirmasi admin.
func (s *LeaveService) ReviewCertificate(ctx context.Context, in ReviewCertificateInput) (*ReviewCertificateResult, error) {
	if in.Status != models.CertificateValid && in.Status != models.CertificateInvalid {
		return nil, apperror.Validation([]apperror.FieldError{{
			Field: "status", Message: "status harus VALID atau INVALID",
		}})
	}
	if in.Status == models.CertificateInvalid && len([]rune(in.Note)) < 1 {
		return nil, apperror.Unprocessable("REVIEW_NOTE_REQUIRED",
			"Alasan wajib diisi saat menyatakan surat tidak valid")
	}

	lr, err := s.leaveReqs.FindByID(ctx, in.LeaveID)
	if err != nil {
		return nil, notFoundOr(err, "Pengajuan tidak ditemukan")
	}
	// Pemisahan tugas: admin tidak boleh menilai surat pengajuannya sendiri,
	// karena penilaian menentukan apakah kuotanya terpotong.
	if lr.UserID == in.AdminID {
		return nil, apperror.Forbidden("Anda tidak dapat menilai surat pengajuan sendiri")
	}

	var result ReviewCertificateResult
	err = s.tx.WithTx(ctx, func(ctx context.Context) error {
		if err := s.leaveReqs.SetTxToken(ctx); err != nil {
			return err
		}
		att, err := s.attach.FindActiveByID(ctx, in.LeaveID, in.AttachmentID)
		if err != nil {
			return notFoundOr(err, "Surat tidak ditemukan")
		}
		if att.ReviewStatus != models.CertificatePendingReview {
			return apperror.Conflict("INVALID_STATUS_TRANSITION", "Surat sudah pernah dinilai")
		}

		if _, err := s.balances.LockForUpdate(ctx, lr.UserID, lr.ChargedLeaveTypeID, lr.LeaveYear); err != nil {
			return err
		}

		if err := s.attach.MarkReviewed(ctx, in.AttachmentID, in.Status, in.Note, in.AdminID); err != nil {
			return err
		}

		deducted := lr.TotalDays
		if in.Status == models.CertificateValid {
			deducted = 0
		}

		if err := s.leaveReqs.UpdateDeducted(ctx, lr.ID, deducted); err != nil {
			return err
		}

		summary, err := s.balances.Summary(ctx, lr.UserID, lr.ChargedLeaveTypeID, lr.LeaveYear)
		if err != nil {
			return err
		}
		// Summary sudah membaca deducted_days terbaru, jadi tidak ada
		// penyesuaian tambahan di sini.
		remaining := summary.Remaining()
		result.RemainingAfter = remaining
		result.IsNegative = remaining < 0

		if result.IsNegative && !in.ConfirmNegativeBalance {
			return apperror.Conflict("NEGATIVE_BALANCE_CONFIRMATION_REQUIRED",
				"Penilaian ini membuat saldo cuti minus. Konfirmasi diperlukan.").
				WithDetails([]apperror.FieldError{
					{Field: "remaining_after", Message: fmt.Sprintf("%d", remaining)},
				})
		}

		if err := s.audit.Record(ctx, AuditInput{
			ActorID:    &in.AdminID,
			Action:     models.AuditCertificateReviewed,
			EntityType: "leave_attachment",
			EntityID:   &in.AttachmentID,
			Metadata:   map[string]any{"status": in.Status, "leave_request_id": lr.ID},
		}); err != nil {
			return err
		}
		if result.IsNegative {
			return s.audit.Record(ctx, AuditInput{
				ActorID:    &in.AdminID,
				Action:     models.AuditNegativeBalanceConfirmed,
				EntityType: "leave_request",
				EntityID:   &lr.ID,
				Metadata:   map[string]any{"remaining": remaining},
			})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &result, nil
}

func (s *LeaveService) markDuplicate(ctx context.Context, leaveID uuid.UUID) error {
	return s.leaveReqs.MarkDuplicate(ctx, leaveID)
}

func (s *LeaveService) deleteFile(ctx context.Context, up storage.UploadResult) error {
	return s.files.Delete(ctx, storage.FileRef{PublicID: up.PublicID, ResourceType: up.ResourceType})
}

func (s *LeaveService) deleteFileByPublicID(ctx context.Context, publicID, resourceType string) error {
	return s.files.Delete(ctx, storage.FileRef{PublicID: publicID, ResourceType: resourceType})
}
