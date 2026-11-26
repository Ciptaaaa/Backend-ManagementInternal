package services

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/Ciptaaaa/Backend-ManagementInternal/dto"
	"github.com/Ciptaaaa/Backend-ManagementInternal/models"
	"github.com/Ciptaaaa/Backend-ManagementInternal/repository"
	"github.com/Ciptaaaa/Backend-ManagementInternal/utils/apperror"
)

type DecideInput struct {
	AdminID uuid.UUID
	LeaveID uuid.UUID
	Note    string
	// ConfirmNegativeBalance wajib true bila approve akan membuat saldo minus.
	// Tanpa ini, admin bisa menyetujui lebih banyak cuti daripada kuota
	// tanpa peringatan (PRD 5.4).
	ConfirmNegativeBalance bool
}

// CancelInput sengaja TIDAK memuat role. Endpoint ini hanya untuk pemilik
// pengajuan; pembatalan oleh admin memakai CancelByAdmin agar reason wajib,
// cancel_reason benar, dan audit mencerminkan aktornya.
type CancelInput struct {
	ActorID uuid.UUID
	LeaveID uuid.UUID
}

type AdminCancelInput struct {
	AdminID uuid.UUID
	LeaveID uuid.UUID
	Reason  string
}

// Approve memindahkan pengajuan PENDING ke APPROVED. Saldo tidak dihitung ulang
// (PENDING -> APPROVED hanya memindahkan jumlah antar kolom), tetapi sisa
// kuota TETAP diperiksa: pengajuan bisa ditahan saat kondisi kuota berbeda, dan
// admin tidak boleh menyetujui sampai saldo minus tanpa konfirmasi (PRD 5.4).
func (s *LeaveService) Approve(ctx context.Context, in DecideInput) (*models.LeaveRequest, error) {
	lr, err := s.leaveReqs.FindByID(ctx, in.LeaveID)
	if err != nil {
		return nil, notFoundOr(err, "Pengajuan tidak ditemukan")
	}
	if lr.UserID == in.AdminID {
		return nil, apperror.Forbidden("Anda tidak dapat menyetujui pengajuan sendiri")
	}

	now := s.clock.Now()
	err = s.tx.WithTx(ctx, func(ctx context.Context) error {
		ok, err := s.leaveReqs.UpdateStatus(ctx, lr.ID, models.StatusPending, map[string]any{
			"status":      models.StatusApproved,
			"reviewed_by": in.AdminID,
			"reviewed_at": now,
			"review_note": nullableNote(in.Note),
			"updated_at":  now,
		})
		if err != nil {
			return err
		}
		if !ok {
			return apperror.Conflict("INVALID_STATUS_TRANSITION",
				"Pengajuan sudah diproses admin lain")
		}

		// Periksa sisa kuota setelah status berubah. UpdateStatus sudah
		// memegang baris leave_requests, dan Summary membaca baris yang sama
		// di dalam transaksi ini sehingga nilainya konsisten.
		summary, err := s.balances.Summary(ctx, lr.UserID, lr.ChargedLeaveTypeID, lr.LeaveYear)
		if err != nil {
			return err
		}
		if remaining := summary.Remaining(); remaining < 0 {
			if !in.ConfirmNegativeBalance {
				return apperror.Conflict("NEGATIVE_BALANCE_CONFIRMATION_REQUIRED",
					"Persetujuan ini membuat saldo cuti minus. Konfirmasi diperlukan.").
					WithDetails([]apperror.FieldError{
						{Field: "remaining_after", Message: fmt.Sprintf("%d", remaining)},
					})
			}
			if err := s.audit.Record(ctx, AuditInput{
				ActorID:    &in.AdminID,
				Action:     models.AuditNegativeBalanceConfirmed,
				EntityType: "leave_request",
				EntityID:   &lr.ID,
				Metadata:   map[string]any{"remaining": remaining, "source": "approve"},
			}); err != nil {
				return err
			}
		}

		return s.audit.Record(ctx, AuditInput{
			ActorID:    &in.AdminID,
			Action:     models.AuditLeaveApproved,
			EntityType: "leave_request",
			EntityID:   &lr.ID,
		})
	})
	if err != nil {
		return nil, err
	}
	if s.notif != nil {
		s.notif.EnqueueBestEffort(ctx, models.NotifLeaveDecided, lr.UserID, "leave_request", lr.ID, map[string]any{
			"status": models.StatusApproved,
		})
	}
	return s.leaveReqs.FindByID(ctx, lr.ID)
}

func (s *LeaveService) Reject(ctx context.Context, in DecideInput) (*models.LeaveRequest, error) {
	if strings.TrimSpace(in.Note) == "" {
		return nil, apperror.Unprocessable("REVIEW_NOTE_REQUIRED",
			"Alasan penolakan wajib diisi")
	}
	lr, err := s.leaveReqs.FindByID(ctx, in.LeaveID)
	if err != nil {
		return nil, notFoundOr(err, "Pengajuan tidak ditemukan")
	}
	if lr.UserID == in.AdminID {
		return nil, apperror.Forbidden("Anda tidak dapat menolak pengajuan sendiri")
	}

	now := s.clock.Now()
	err = s.tx.WithTx(ctx, func(ctx context.Context) error {
		ok, err := s.leaveReqs.UpdateStatus(ctx, lr.ID, models.StatusPending, map[string]any{
			"status":      models.StatusRejected,
			"reviewed_by": in.AdminID,
			"reviewed_at": now,
			"review_note": in.Note,
			"updated_at":  now,
		})
		if err != nil {
			return err
		}
		if !ok {
			return apperror.Conflict("INVALID_STATUS_TRANSITION",
				"Pengajuan sudah diproses admin lain")
		}
		return s.audit.Record(ctx, AuditInput{
			ActorID:    &in.AdminID,
			Action:     models.AuditLeaveRejected,
			EntityType: "leave_request",
			EntityID:   &lr.ID,
			Metadata:   map[string]any{"note": in.Note},
		})
	})
	if err != nil {
		return nil, err
	}
	if s.notif != nil {
		s.notif.EnqueueBestEffort(ctx, models.NotifLeaveDecided, lr.UserID, "leave_request", lr.ID, map[string]any{
			"status": models.StatusRejected,
			"note":   in.Note,
		})
	}
	return s.leaveReqs.FindByID(ctx, lr.ID)
}

// CancelByOwner membatalkan pengajuan milik sendiri. Cuti APPROVED hanya boleh
// dibatalkan sebelum tanggal mulai; saldo kembali otomatis karena dihitung.
// Hanya pemilik yang diizinkan; admin memakai CancelByAdmin.
func (s *LeaveService) CancelByOwner(ctx context.Context, in CancelInput) (*models.LeaveRequest, error) {
	lr, err := s.leaveReqs.FindByID(ctx, in.LeaveID)
	if err != nil {
		return nil, notFoundOr(err, "Pengajuan tidak ditemukan")
	}
	// 404 (bukan 403) agar keberadaan pengajuan milik orang lain tidak bocor.
	if lr.UserID != in.ActorID {
		return nil, apperror.NotFound("Pengajuan tidak ditemukan")
	}

	now := s.clock.Now()
	today := day(now.In(s.loc))

	switch lr.Status {
	case models.StatusPending:
	case models.StatusApproved:
		if !day(lr.StartDate.In(s.loc)).After(today) {
			return nil, apperror.Conflict("LEAVE_ALREADY_STARTED",
				"Cuti yang sudah dimulai tidak dapat dibatalkan")
		}
	default:
		return nil, apperror.Conflict("INVALID_STATUS_TRANSITION",
			"Pengajuan dengan status ini tidak dapat dibatalkan")
	}

	err = s.tx.WithTx(ctx, func(ctx context.Context) error {
		// reviewed_by/reviewed_at sengaja tidak diisi: pembatalan oleh pemilik
		// bukan peninjauan admin, dan mengisinya membuat kolom reviewer
		// menampilkan karyawan yang bukan peninjau (termasuk saat kolom itu
		// dipakai untuk membuktikan admin tidak menyetujui pengajuannya sendiri).
		ok, err := s.leaveReqs.UpdateStatus(ctx, lr.ID, lr.Status, map[string]any{
			"status":        models.StatusCancelled,
			"cancelled_at":  now,
			"cancel_reason": models.CancelByEmployee,
			"updated_at":    now,
		})
		if err != nil {
			return err
		}
		if !ok {
			return apperror.Conflict("INVALID_STATUS_TRANSITION",
				"Status pengajuan sudah berubah")
		}
		return s.audit.Record(ctx, AuditInput{
			ActorID:    &in.ActorID,
			Action:     models.AuditLeaveCancelledByOwner,
			EntityType: "leave_request",
			EntityID:   &lr.ID,
		})
	})
	if err != nil {
		return nil, err
	}
	return s.leaveReqs.FindByID(ctx, lr.ID)
}

// CancelByAdmin membatalkan pengajuan karyawan, mis. saat resign atau salah
// input. Alasan wajib. Cuti APPROVED hanya bisa dibatalkan sebelum mulai.
func (s *LeaveService) CancelByAdmin(ctx context.Context, in AdminCancelInput) (*models.LeaveRequest, error) {
	if strings.TrimSpace(in.Reason) == "" {
		return nil, apperror.Unprocessable("REVIEW_NOTE_REQUIRED", "Alasan wajib diisi")
	}
	lr, err := s.leaveReqs.FindByID(ctx, in.LeaveID)
	if err != nil {
		return nil, notFoundOr(err, "Pengajuan tidak ditemukan")
	}

	now := s.clock.Now()
	today := day(now.In(s.loc))

	switch lr.Status {
	case models.StatusPending:
	case models.StatusApproved:
		if !day(lr.StartDate.In(s.loc)).After(today) {
			return nil, apperror.Conflict("LEAVE_ALREADY_STARTED",
				"Cuti yang sudah dimulai tidak dapat dibatalkan")
		}
	default:
		return nil, apperror.Conflict("INVALID_STATUS_TRANSITION",
			"Pengajuan dengan status ini tidak dapat dibatalkan")
	}

	err = s.tx.WithTx(ctx, func(ctx context.Context) error {
		ok, err := s.leaveReqs.UpdateStatus(ctx, lr.ID, lr.Status, map[string]any{
			"status":        models.StatusCancelled,
			"cancelled_at":  now,
			"cancel_reason": models.CancelByAdmin,
			"reviewed_by":   in.AdminID,
			"reviewed_at":   now,
			"review_note":   in.Reason,
			"updated_at":    now,
		})
		if err != nil {
			return err
		}
		if !ok {
			return apperror.Conflict("INVALID_STATUS_TRANSITION",
				"Status pengajuan sudah berubah")
		}
		return s.audit.Record(ctx, AuditInput{
			ActorID:    &in.AdminID,
			Action:     models.AuditLeaveCancelledByAdmin,
			EntityType: "leave_request",
			EntityID:   &lr.ID,
			Metadata:   map[string]any{"reason": in.Reason},
		})
	})
	if err != nil {
		return nil, err
	}
	return s.leaveReqs.FindByID(ctx, lr.ID)
}

type LeaveDetail struct {
	Request     *models.LeaveRequest
	Attachments []models.LeaveAttachment
	// Conflicts hanya diisi untuk admin: nama karyawan lain pada rentang sama.
	Conflicts      []LeaveConflict
	ConflictsCount int
}

type LeaveConflict struct {
	UserID string
	Name   string
}

// Detail mengembalikan pengajuan beserta surat aktif. Data konflik diisi
// pemanggil (controller) sesuai role agar nama rekan tidak bocor ke karyawan.
func (s *LeaveService) Detail(ctx context.Context, actorID uuid.UUID, role models.Role, leaveID uuid.UUID) (*models.LeaveRequest, []models.LeaveAttachment, error) {
	lr, err := s.leaveReqs.FindByID(ctx, leaveID)
	if err != nil {
		return nil, nil, notFoundOr(err, "Pengajuan tidak ditemukan")
	}
	if role != models.RoleAdmin && lr.UserID != actorID {
		return nil, nil, apperror.NotFound("Pengajuan tidak ditemukan")
	}
	if att, err := s.attach.FindActiveByRequest(ctx, leaveID); err == nil {
		return lr, []models.LeaveAttachment{*att}, nil
	} else if !errors.Is(err, repository.ErrNotFound) {
		return nil, nil, err
	}
	return lr, nil, nil
}

func (s *LeaveService) ListMine(ctx context.Context, userID uuid.UUID, q dto.LeaveListQuery) ([]models.LeaveRequest, int64, error) {
	f := repository.ListLeaveFilter{
		UserID:      &userID,
		Status:      q.Status,
		Duplicate:   q.DuplicateSuspect,
		CertPending: q.CertPending,
		Page:        q.Page,
		Limit:       q.Limit,
	}
	return s.leaveReqs.ListByUser(ctx, f)
}

func (s *LeaveService) ListAll(ctx context.Context, q dto.LeaveListQuery) ([]models.LeaveRequest, int64, error) {
	f := repository.ListLeaveFilter{
		UserID:      q.UserID,
		Status:      q.Status,
		Duplicate:   q.DuplicateSuspect,
		CertPending: q.CertPending,
		Page:        q.Page,
		Limit:       q.Limit,
	}
	return s.leaveReqs.ListAll(ctx, f)
}

// Conflicts mengembalikan karyawan lain yang cuti pada rentang beririsan.
// Hanya jumlah yang boleh dikirim ke karyawan; nama khusus admin (PRD 5.2).
func (s *LeaveService) Conflicts(ctx context.Context, lr *models.LeaveRequest, includeNames bool) ([]LeaveConflict, error) {
	others, err := s.leaveReqs.ListOverlapping(ctx, lr.UserID, lr.StartDate, lr.EndDate)
	if err != nil {
		return nil, err
	}
	out := make([]LeaveConflict, 0, len(others))
	for _, o := range others {
		conflict := LeaveConflict{UserID: o.UserID.String()}
		if includeNames {
			conflict.Name = o.UserName
		}
		out = append(out, conflict)
	}
	return out, nil
}

func nullableNote(note string) any {
	if strings.TrimSpace(note) == "" {
		return nil
	}
	return note
}
