package services

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/Ciptaaaa/Backend-ManagementInternal/models"
	"github.com/Ciptaaaa/Backend-ManagementInternal/repository"
	"github.com/Ciptaaaa/Backend-ManagementInternal/utils/apperror"
)

// leavePolicyError memetakan PolicyError ke kode error HTTP resmi.
func leavePolicyError(err error) error {
	var pe *PolicyError
	if !errors.As(err, &pe) {
		return err
	}
	switch pe.Code {
	case "LEAVE_OVERLAP":
		return apperror.Conflict(pe.Code, pe.Message)
	case "CERTIFICATE_DEADLINE_PASSED", "LEAVE_ALREADY_STARTED", "NEGATIVE_BALANCE_CONFIRMATION_REQUIRED":
		return apperror.Conflict(pe.Code, pe.Message)
	case "HOLIDAYS_NOT_LOADED":
		return apperror.Conflict(pe.Code, pe.Message)
	default:
		return apperror.Unprocessable(pe.Code, pe.Message)
	}
}

// toLeaveTypePolicy mengubah baris tabel menjadi parameter fungsi murni.
// NULL pada batas dengan surat tetap NULL agar tidak menjadi batas nol.
func toLeaveTypePolicy(lt *models.LeaveType) LeaveTypePolicy {
	return LeaveTypePolicy{
		Code:                lt.Code,
		AnnualQuotaDays:     lt.AnnualQuotaDays,
		MaxConsecWithout:    lt.MaxConsecWithout,
		MaxConsecWith:       lt.MaxConsecWith,
		AllowAttachment:     lt.AttachmentPolicy == models.AttachmentOptional,
		DeductsQuota:        lt.DeductPolicy == models.DeductAlways || lt.DeductPolicy == models.DeductUnlessCertificate,
		CertificateGraceDay: lt.CertificateGraceDay,
		BackdateDays:        lt.BackdateDays,
		MaxAdvanceDays:      lt.MaxAdvanceDays,
		MinNoticeDays:       lt.MinNoticeDays,
	}
}

// loadHolidays membangun HolidaySet untuk rentang tahun yang dibutuhkan dan
// menandai tahun mana yang datanya belum ada.
func (s *LeaveService) loadHolidays(ctx context.Context, start, end time.Time) (*HolidaySet, []int, error) {
	years := yearsBetween(start, end)
	rows, err := s.holidays.ListActiveByYears(ctx, years)
	if err != nil {
		return nil, nil, err
	}
	loaded, err := s.holidays.LoadedYears(ctx, years)
	if err != nil {
		return nil, nil, err
	}

	set := NewHolidaySet()
	for y, ok := range loaded {
		if ok {
			set.MarkYearLoaded(y)
		}
	}
	for _, h := range rows {
		set.Add(h.Date.In(s.loc))
	}

	missing := make([]int, 0, len(years))
	for _, y := range years {
		if !set.LoadedYears[y] {
			missing = append(missing, y)
		}
	}
	return set, missing, nil
}

func yearsBetween(start, end time.Time) []int {
	var out []int
	for y := start.Year(); y <= end.Year(); y++ {
		out = append(out, y)
	}
	return out
}

// consecutiveExisting mengambil pengajuan aktif sejenis yang mungkin bersambung.
func (s *LeaveService) consecutiveExisting(ctx context.Context, userID, leaveTypeID uuid.UUID, excludeID *uuid.UUID) ([]ExistingLeave, []uuid.UUID, error) {
	active, err := s.leaveReqs.FindActiveByUser(ctx, userID)
	if err != nil {
		return nil, nil, err
	}
	var out []ExistingLeave
	var ids []uuid.UUID
	for _, lr := range active {
		if lr.LeaveTypeID != leaveTypeID {
			continue
		}
		if excludeID != nil && lr.ID == *excludeID {
			continue
		}
		out = append(out, ExistingLeave{
			StartDate: lr.StartDate.In(s.loc),
			EndDate:   lr.EndDate.In(s.loc),
			TotalDays: lr.TotalDays,
		})
		ids = append(ids, lr.ID)
	}
	return out, ids, nil
}

// chargedType menentukan jenis kuota yang dibebani pengajuan.
func (s *LeaveService) chargedType(ctx context.Context, lt *models.LeaveType) (*models.LeaveType, error) {
	if lt.DeductFromLeaveType == nil {
		return lt, nil
	}
	target, err := s.leaveTypes.FindByID(ctx, *lt.DeductFromLeaveType)
	if err != nil {
		return nil, fmt.Errorf("charged leave type: %w", err)
	}
	return target, nil
}

func (s *LeaveService) ensureBalanceEnough(summary repository.BalanceSummary, deducted int) error {
	if deducted > summary.Remaining() {
		return apperror.Unprocessable("INSUFFICIENT_LEAVE_BALANCE",
			"Sisa kuota cuti tidak mencukupi. Lampirkan surat dokter bila memungkinkan.")
	}
	return nil
}
