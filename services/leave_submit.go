package services

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/Ciptaaaa/Backend-ManagementInternal/models"
	"github.com/Ciptaaaa/Backend-ManagementInternal/repository"
	"github.com/Ciptaaaa/Backend-ManagementInternal/storage"
	"github.com/Ciptaaaa/Backend-ManagementInternal/utils/apperror"
)

type PreviewInput struct {
	UserID         uuid.UUID
	LeaveTypeID    uuid.UUID
	StartDate      time.Time
	EndDate        time.Time
	HasCertificate bool
}

type PreviewResult struct {
	TotalDays                  int        `json:"total_days"`
	DeductedDays               int        `json:"deducted_days"`
	StreakTotalDays            int        `json:"streak_total_days"`
	LeaveYear                  int        `json:"leave_year"`
	CertificateDueAt           *time.Time `json:"certificate_due_at"`
	RemainingAfter             int        `json:"remaining_after"`
	OverlappingColleaguesCount int        `json:"overlapping_colleagues_count"`
}

type SubmitInput struct {
	UserID      uuid.UUID
	LeaveTypeID uuid.UUID
	StartDate   time.Time
	EndDate     time.Time
	Reason      string
	Certificate *FileUpload
}

type FileUpload struct {
	FileName string
	MimeType string
	Data     []byte
}

// Preview menghitung hasil kebijakan tanpa menyimpan apa pun. Fungsi yang sama
// dengan Submit dipakai agar angka pratinjau tidak pernah berbeda dari hasil akhir.
func (s *LeaveService) Preview(ctx context.Context, in PreviewInput) (*PreviewResult, error) {
	lt, err := s.leaveTypes.FindByID(ctx, in.LeaveTypeID)
	if err != nil {
		return nil, notFoundOr(err, "Jenis cuti tidak ditemukan")
	}

	holidaySet, missing, err := s.loadHolidays(ctx, in.StartDate, in.EndDate)
	if err != nil {
		return nil, err
	}
	if len(missing) > 0 {
		return nil, holidayNotLoadedError(missing)
	}

	existing, _, err := s.consecutiveExisting(ctx, in.UserID, lt.ID, nil)
	if err != nil {
		return nil, err
	}

	hasCert := in.HasCertificate && lt.AttachmentPolicy != models.AttachmentNone

	res, err := LeavePolicy{}.Evaluate(EvaluateInput{
		Type:                toLeaveTypePolicy(lt),
		StartDate:           in.StartDate,
		EndDate:             in.EndDate,
		Now:                 s.clock.Now().In(s.loc),
		Holidays:            holidaySet,
		HasCert:             hasCert,
		ConsecutiveExisting: existing,
	})
	if err != nil {
		return nil, leavePolicyError(err)
	}

	charged, err := s.chargedType(ctx, lt)
	if err != nil {
		return nil, err
	}
	summary, err := s.balances.Summary(ctx, in.UserID, charged.ID, res.LeaveYear)
	if err != nil {
		return nil, err
	}

	return &PreviewResult{
		TotalDays:        res.TotalDays,
		DeductedDays:     res.DeductedDays,
		StreakTotalDays:  res.StreakTotalDays,
		LeaveYear:        res.LeaveYear,
		CertificateDueAt: res.CertificateDueAt,
		RemainingAfter:   summary.Remaining() - res.DeductedDays,
	}, nil
}

// Submit membuat pengajuan cuti. Evaluasi kebijakan dijalankan dua kali:
// sebelum upload agar gagal cepat, dan di dalam transaction ber-lock agar
// tidak ada race dengan submit lain milik user yang sama.
func (s *LeaveService) Submit(ctx context.Context, in SubmitInput) (*models.LeaveRequest, error) {
	lt, err := s.leaveTypes.FindByID(ctx, in.LeaveTypeID)
	if err != nil {
		return nil, notFoundOr(err, "Jenis cuti tidak ditemukan")
	}
	if in.Certificate != nil && lt.AttachmentPolicy == models.AttachmentNone {
		return nil, apperror.Unprocessable("ATTACHMENT_NOT_ALLOWED",
			"Jenis cuti ini tidak menerima lampiran")
	}

	holidaySet, missing, err := s.loadHolidays(ctx, in.StartDate, in.EndDate)
	if err != nil {
		return nil, err
	}
	if len(missing) > 0 {
		return nil, holidayNotLoadedError(missing)
	}

	hasCert := in.Certificate != nil
	existing, _, err := s.consecutiveExisting(ctx, in.UserID, lt.ID, nil)
	if err != nil {
		return nil, err
	}

	planned, err := LeavePolicy{}.Evaluate(EvaluateInput{
		Type:                toLeaveTypePolicy(lt),
		StartDate:           in.StartDate,
		EndDate:             in.EndDate,
		Now:                 s.clock.Now().In(s.loc),
		Holidays:            holidaySet,
		HasCert:             hasCert,
		ConsecutiveExisting: existing,
	})
	if err != nil {
		return nil, leavePolicyError(err)
	}

	requestID := uuid.New()
	var uploaded *storage.UploadResult
	if in.Certificate != nil {
		res, err := s.files.Upload(ctx, storage.UploadInput{
			FileName: in.Certificate.FileName,
			MimeType: in.Certificate.MimeType,
			Data:     in.Certificate.Data,
			Folder: storage.AttachmentFolder(
				s.env, in.UserID, storage.FolderSickNotes, requestID,
			),
		})
		if err != nil {
			return nil, storageError(err)
		}
		uploaded = &res
	}

	now := s.clock.Now()
	var created *models.LeaveRequest

	err = s.tx.WithTx(ctx, func(ctx context.Context) error {
		if err := s.leaveReqs.SetTxToken(ctx); err != nil {
			return err
		}

		charged, err := s.chargedType(ctx, lt)
		if err != nil {
			return err
		}
		// Lock wajib sebelum evaluasi saldo: menyerialkan submit bersamaan
		// milik user yang sama (ARCHITECTURE 4.2).
		if _, err := s.balances.LockForUpdate(ctx, in.UserID, charged.ID, planned.LeaveYear); err != nil {
			if errors.Is(err, repository.ErrLeaveTypeMissing) {
				return apperror.New("LEAVE_TYPE_NOT_CONFIGURED",
					"Jenis cuti belum dikonfigurasi dengan benar", 500)
			}
			return err
		}

		holidaySet, missing, err := s.loadHolidays(ctx, in.StartDate, in.EndDate)
		if err != nil {
			return err
		}
		if len(missing) > 0 {
			return holidayNotLoadedError(missing)
		}
		existing, consecutiveIDs, err := s.consecutiveExisting(ctx, in.UserID, lt.ID, nil)
		if err != nil {
			return err
		}

		res, err := LeavePolicy{}.Evaluate(EvaluateInput{
			Type:                toLeaveTypePolicy(lt),
			StartDate:           in.StartDate,
			EndDate:             in.EndDate,
			Now:                 s.clock.Now().In(s.loc),
			Holidays:            holidaySet,
			HasCert:             hasCert,
			ConsecutiveExisting: existing,
		})
		if err != nil {
			return leavePolicyError(err)
		}

		summary, err := s.balances.Summary(ctx, in.UserID, charged.ID, res.LeaveYear)
		if err != nil {
			return err
		}
		if err := s.ensureBalanceEnough(summary, res.DeductedDays); err != nil {
			return err
		}

		lr := &models.LeaveRequest{
			ID:                 requestID,
			UserID:             in.UserID,
			LeaveTypeID:        lt.ID,
			ChargedLeaveTypeID: charged.ID,
			LeaveYear:          res.LeaveYear,
			StartDate:          day(in.StartDate),
			EndDate:            day(in.EndDate),
			TotalDays:          res.TotalDays,
			DeductedDays:       res.DeductedDays,
			CertificateDueAt:   res.CertificateDueAt,
			Reason:             in.Reason,
			Status:             models.StatusPending,
			CreatedAt:          now,
			UpdatedAt:          now,
		}

		if uploaded != nil {
			duplicate, err := s.detectDuplicate(ctx, uploaded.SHA256, in.UserID, requestID, consecutiveIDs)
			if err != nil {
				return err
			}
			lr.DuplicateSuspected = duplicate
		}

		if err := s.leaveReqs.Create(ctx, lr); err != nil {
			if errors.Is(err, repository.ErrOverlap) {
				// Pesan menyebut pengajuan yang bentrok agar karyawan tahu
				// mana yang harus dibatalkan, bukan sekadar "beririsan".
				if msg, ok := s.describeOverlap(ctx, in.UserID, in.StartDate, in.EndDate); ok {
					return apperror.Conflict("LEAVE_OVERLAP", msg)
				}
				return apperror.Conflict("LEAVE_OVERLAP",
					"Tanggal beririsan dengan pengajuan cuti lain yang masih aktif")
			}
			return err
		}

		if uploaded != nil {
			att := &models.LeaveAttachment{
				ID:              uuid.New(),
				LeaveRequestID:  lr.ID,
				UploadedBy:      in.UserID,
				StoragePublicID: uploaded.PublicID,
				ResourceType:    uploaded.ResourceType,
				OriginalName:    sanitizeFileName(in.Certificate.FileName),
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
		}

		if err := s.audit.Record(ctx, AuditInput{
			ActorID:    &in.UserID,
			Action:     models.AuditLeaveSubmitted,
			EntityType: "leave_request",
			EntityID:   &lr.ID,
			Metadata: map[string]any{
				"status":     lr.Status,
				"total_days": lr.TotalDays,
				"leave_year": lr.LeaveYear,
			},
		}); err != nil {
			return err
		}

		created = lr
		return nil
	})
	if err != nil {
		if uploaded != nil {
			_ = s.files.Delete(ctx, storage.FileRef{
				PublicID: uploaded.PublicID, ResourceType: uploaded.ResourceType,
			})
		}
		return nil, err
	}
	return created, nil
}

// detectDuplicate menandai surat yang byte-nya identik dengan surat aktif lain.
// Hash identik milik sendiri pada pengajuan bersambung dianggap surat yang sama
// yang dilanjutkan, jadi tidak ditandai (PRD 5.3).
func (s *LeaveService) detectDuplicate(ctx context.Context, sha string, userID, requestID uuid.UUID, consecutiveIDs []uuid.UUID) (bool, error) {
	ownContinuous, err := s.attach.HasSameUserContinuousHash(ctx, sha, userID, requestID, consecutiveIDs)
	if err != nil {
		return false, err
	}
	if ownContinuous {
		return false, nil
	}
	return s.attach.HasOtherActiveHash(ctx, sha, requestID)
}

// describeOverlap menyusun pesan yang menyebut rentang pengajuan yang bentrok.
func (s *LeaveService) describeOverlap(ctx context.Context, userID uuid.UUID, start, end time.Time) (string, bool) {
	actives, err := s.leaveReqs.FindActiveByUser(ctx, userID)
	if err != nil {
		return "", false
	}
	startDay := day(start.In(s.loc))
	endDay := day(end.In(s.loc))
	for _, lr := range actives {
		otherStart := day(lr.StartDate.In(s.loc))
		otherEnd := day(lr.EndDate.In(s.loc))
		// Dua rentang beririsan bila start salah satu <= end yang lain.
		if !startDay.After(otherEnd) && !otherStart.After(endDay) {
			return fmt.Sprintf(
				"Tanggal beririsan dengan pengajuan cuti %s s/d %s yang masih %s",
				otherStart.Format("02-01-2006"),
				otherEnd.Format("02-01-2006"),
				statusLabel(lr.Status),
			), true
		}
	}
	return "", false
}

// statusLabel memberi label Bahasa Indonesia agar pesan error konsisten.
func statusLabel(s models.RequestStatus) string {
	switch s {
	case models.StatusPending:
		return "menunggu persetujuan"
	case models.StatusApproved:
		return "disetujui"
	case models.StatusRejected:
		return "ditolak"
	case models.StatusCancelled:
		return "dibatalkan"
	default:
		return string(s)
	}
}

func holidayNotLoadedError(years []int) error {
	e := apperror.Conflict("HOLIDAYS_NOT_LOADED",
		"Data hari libur untuk tahun tersebut belum tersedia. Hubungi admin.")
	details := make([]apperror.FieldError, 0, len(years))
	for _, y := range years {
		details = append(details, apperror.FieldError{
			Field:   "years",
			Message: fmt.Sprintf("%d", y),
		})
	}
	return e.WithDetails(details)
}

func storageError(err error) error {
	switch {
	case errors.Is(err, storage.ErrUnsupportedType):
		return apperror.New("UNSUPPORTED_FILE_TYPE", "Tipe file tidak didukung. Gunakan JPG atau PNG.", 415)
	case errors.Is(err, storage.ErrImageTooSmall):
		return apperror.Unprocessable("IMAGE_TOO_SMALL", "Sisi terpendek gambar minimal 600 px")
	case errors.Is(err, storage.ErrImageTooLarge):
		return apperror.Unprocessable("IMAGE_TOO_LARGE", "Dimensi gambar terlalu besar (maks 8000 px)")
	case errors.Is(err, storage.ErrFileTooLarge):
		return apperror.New("FILE_TOO_LARGE", "Ukuran file melebihi batas", 413)
	default:
		return apperror.New("STORAGE_ERROR", "Gagal menyimpan file", 502)
	}
}

func sanitizeFileName(name string) string {
	out := make([]rune, 0, len(name))
	for _, r := range name {
		if r < 32 || r == 127 {
			continue
		}
		out = append(out, r)
		if len(out) >= 120 {
			break
		}
	}
	if len(out) == 0 {
		return "file"
	}
	return string(out)
}
