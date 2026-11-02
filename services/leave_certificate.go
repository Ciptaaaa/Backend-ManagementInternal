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
//
// Pemeriksaan keputusan (pengajuan masih aktif, surat belum VALID, belum ada
// penggantian bersamaan) dilakukan di dalam transaksi SETELAH baris surat aktif
// dikunci. Membaca nilai itu di luar transaksi membuka dua celah: dua request
// sama-sama melihat "belum ada surat" lalu sama-sama upload (satu file yatim),
// dan surat yang baru dinilai VALID admin bisa tergantikan.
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

	// Pre-check cepat agar surat yang jelas final tidak perlu diunggah sama
	// sekali (hemat biaya storage). Pemeriksaan yang mengikat tetap di dalam
	// transaksi, karena status bisa berubah sebelum upload selesai.
	current, err := s.attach.FindActiveByRequest(ctx, leaveID)
	if err != nil && !errors.Is(err, repository.ErrNotFound) {
		return nil, err
	}
	if current != nil && current.ReviewStatus == models.CertificateValid {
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

	var (
		previous *models.LeaveAttachment
		newID    uuid.UUID
		action   = models.AuditCertificateAdded
	)
	err = s.tx.WithTx(ctx, func(ctx context.Context) error {
		if err := s.leaveReqs.SetTxToken(ctx); err != nil {
			return err
		}

		// Kunci baris surat pengajuan ini SEDINI MUNGKIN. Penguncian inilah yang
		// menyerialkan unggah, ganti, dan penilaian surat untuk pengajuan yang
		// sama; tanpa itu, dua request bisa sama-sama melihat "belum ada surat".
		active, err := s.attach.FetchActiveForUpdate(ctx, lr.ID)
		if errors.Is(err, repository.ErrNotFound) {
			active = nil
		} else if err != nil {
			return err
		}
		if _, err := s.attach.LockPendingForUpdate(ctx, lr.ID); err != nil {
			return err
		}

		// Surat VALID bersifat final (PRD 5.3); menggantinya akan menghapus
		// bukti yang sudah diverifikasi admin dan mereset penilaian.
		if active != nil && active.ReviewStatus == models.CertificateValid {
			return apperror.Conflict("CERTIFICATE_ALREADY_VALID",
				"Surat sudah dinyatakan valid dan tidak dapat diganti")
		}
		previous = active

		if _, err := s.leaveReqs.LockActiveStatus(ctx, lr.ID); err != nil {
			return leaveActiveStatusError(err)
		}

		chargedID := lr.ChargedLeaveTypeID
		if _, err := s.balances.LockForUpdate(ctx, lr.UserID, chargedID, lr.LeaveYear); err != nil {
			return err
		}

		att := &models.LeaveAttachment{
			ID:              uuid.New(),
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
		if previous != nil {
			// Hapus hanya baris yang sudah dikunci; baris lama tetap tersimpan
			// (soft delete) untuk jejak audit.
			if err := s.attach.SoftDeleteActive(ctx, previous.ID, actorID, att.ID); err != nil {
				return err
			}
		}
		if err := s.attach.Create(ctx, att); err != nil {
			return err
		}
		newID = att.ID

		// Surat baru PENDING_REVIEW dianggap sah sementara sehingga potongan
		// menjadi 0 sampai admin menilainya INVALID (PRD 5.3).
		if err := s.leaveReqs.UpdateDeductedActive(ctx, lr.ID, 0, now); err != nil {
			return leaveActiveStatusError(err)
		}
		if duplicate && !lr.DuplicateSuspected {
			if err := s.markDuplicate(ctx, lr.ID); err != nil {
				return err
			}
		}

		if previous != nil {
			action = models.AuditCertificateReplaced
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

	now := s.clock.Now()
	var result ReviewCertificateResult
	err = s.tx.WithTx(ctx, func(ctx context.Context) error {
		if err := s.leaveReqs.SetTxToken(ctx); err != nil {
			return err
		}

		// Urutan lock sama dengan UpsertCertificate: baris surat pengajuan
		// lebih dulu, baru status pengajuan dan saldo.
		active, err := s.attach.FetchActiveForUpdate(ctx, in.LeaveID)
		if errors.Is(err, repository.ErrNotFound) {
			return apperror.Conflict("INVALID_STATUS_TRANSITION",
				"Surat sudah diganti dan tidak lagi aktif")
		}
		if err != nil {
			return err
		}
		hasPending, err := s.attach.LockPendingForUpdate(ctx, in.LeaveID)
		if err != nil {
			return err
		}
		if !hasPending {
			return apperror.Conflict("INVALID_STATUS_TRANSITION",
				"Surat sudah diganti dan tidak lagi aktif")
		}
		if active.ID != in.AttachmentID {
			return apperror.Conflict("INVALID_STATUS_TRANSITION",
				"Surat sudah diganti dan tidak lagi aktif")
		}
		if active.ReviewStatus == models.CertificateValid {
			return apperror.Conflict("CERTIFICATE_ALREADY_VALID",
				"Surat sudah dinyatakan valid dan tidak dapat diganti")
		}
		if active.ReviewStatus != models.CertificatePendingReview {
			return apperror.Conflict("INVALID_STATUS_TRANSITION", "Surat sudah pernah dinilai")
		}

		if _, err := s.leaveReqs.LockActiveStatus(ctx, in.LeaveID); err != nil {
			return leaveActiveStatusError(err)
		}
		if _, err := s.balances.LockForUpdate(ctx, lr.UserID, lr.ChargedLeaveTypeID, lr.LeaveYear); err != nil {
			return err
		}

		if err := s.attach.MarkReviewed(ctx, in.AttachmentID, in.Status, in.Note, in.AdminID); err != nil {
			if errors.Is(err, repository.ErrCertificateReviewed) {
				return apperror.Conflict("INVALID_STATUS_TRANSITION",
					"Surat sudah pernah dinilai atau sudah diganti")
			}
			return err
		}

		deducted := lr.TotalDays
		if in.Status == models.CertificateValid {
			deducted = 0
		}

		if err := s.leaveReqs.UpdateDeductedActive(ctx, lr.ID, deducted, now); err != nil {
			return leaveActiveStatusError(err)
		}

		summary, err := s.balances.Summary(ctx, lr.UserID, lr.ChargedLeaveTypeID, lr.LeaveYear)
		if err != nil {
			return err
		}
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

// leaveActiveStatusError memetakan pengajuan yang berubah status di tengah
// transaksi (mis. dibatalkan bersamaan) menjadi konflik, bukan menulis status
// akhir yang salah.
func leaveActiveStatusError(err error) error {
	if errors.Is(err, repository.ErrInvalidStatus) {
		return apperror.Conflict("INVALID_STATUS_TRANSITION",
			"Status pengajuan sudah berubah. Muat ulang lalu coba lagi.")
	}
	return err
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
