package services

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/Ciptaaaa/Backend-ManagementInternal/models"
	"github.com/Ciptaaaa/Backend-ManagementInternal/repository"
	"github.com/Ciptaaaa/Backend-ManagementInternal/utils/apperror"
)

type RecalculateInput struct {
	AdminID                uuid.UUID
	Year                   int
	UserID                 *uuid.UUID
	ConfirmNegativeBalance bool
}

type RecalculateSkipped struct {
	LeaveRequestID uuid.UUID `json:"leave_request_id"`
	UserID         uuid.UUID `json:"user_id"`
	Reason         string    `json:"reason"`
}

type RecalculateResult struct {
	Updated   int                  `json:"updated"`
	Skipped   []RecalculateSkipped `json:"skipped"`
	Unchanged int                  `json:"unchanged"`
}

// Recalculate menghitung ulang total_days dan deducted_days pengajuan aktif
// untuk satu tahun setelah data hari libur berubah (ARCHITECTURE §4.6).
// Setiap pengajuan diproses dalam transaksinya sendiri agar tidak mengunci seluruh tabel.
func (s *LeaveService) Recalculate(ctx context.Context, in RecalculateInput) (*RecalculateResult, error) {
	if err := ensureRecalculateYear(in.Year); err != nil {
		return nil, err
	}
	start := time.Date(in.Year, 1, 1, 0, 0, 0, 0, s.loc)
	end := time.Date(in.Year, 12, 31, 0, 0, 0, 0, s.loc)
	holidaySet, missing, err := s.loadHolidays(ctx, start, end)
	if err != nil {
		return nil, err
	}
	if len(missing) > 0 {
		return nil, holidayNotLoadedError(missing)
	}

	requests, err := s.leaveReqs.ListByYear(ctx, in.Year)
	if err != nil {
		return nil, err
	}

	typesCache := make(map[uuid.UUID]*models.LeaveType)
	res := &RecalculateResult{Skipped: []RecalculateSkipped{}}

	for i := range requests {
		lr := requests[i]
		if in.UserID != nil && lr.UserID != *in.UserID {
			continue
		}

		lt, ok := typesCache[lr.LeaveTypeID]
		if !ok {
			lt, err = s.leaveTypes.FindByID(ctx, lr.LeaveTypeID)
			if err != nil {
				return nil, err
			}
			typesCache[lr.LeaveTypeID] = lt
		}

		outcome, reason, err := s.recalculateOne(ctx, lr, lt, holidaySet, in)
		if err != nil {
			return nil, err
		}
		switch outcome {
		case "updated":
			res.Updated++
		case "skipped":
			res.Skipped = append(res.Skipped, RecalculateSkipped{
				LeaveRequestID: lr.ID,
				UserID:         lr.UserID,
				Reason:         reason,
			})
		default:
			res.Unchanged++
		}
	}

	return res, nil
}

func (s *LeaveService) recalculateOne(
	ctx context.Context,
	lr models.LeaveRequest,
	lt *models.LeaveType,
	holidays *HolidaySet,
	in RecalculateInput,
) (outcome string, skipReason string, err error) {
	now := s.clock.Now()
	err = s.tx.WithTx(ctx, func(ctx context.Context) error {
		if err := s.leaveReqs.SetTxToken(ctx); err != nil {
			return err
		}
		if _, err := s.leaveReqs.LockActiveStatus(ctx, lr.ID); err != nil {
			if errors.Is(err, repository.ErrInvalidStatus) {
				outcome = "unchanged"
				return nil
			}
			return err
		}

		if lt.AnnualQuotaDays != nil &&
			(lt.DeductPolicy == models.DeductAlways || lt.DeductPolicy == models.DeductUnlessCertificate) {
			if _, err := s.balances.LockForUpdate(ctx, lr.UserID, lr.ChargedLeaveTypeID, lr.LeaveYear); err != nil {
				return err
			}
		}

		hasCert := false
		att, err := s.attach.FindActiveByRequest(ctx, lr.ID)
		if err != nil && !errors.Is(err, repository.ErrNotFound) {
			return err
		}
		if att != nil && att.ReviewStatus != models.CertificateInvalid {
			hasCert = true
		}

		newTotal := countWorkingDays(lr.StartDate.In(s.loc), lr.EndDate.In(s.loc), holidays)
		if newTotal == 0 {
			// Data historis tidak boleh berubah menjadi NO_WORKING_DAYS.
			outcome = "skipped"
			skipReason = "NO_WORKING_DAYS"
			return nil
		}

		newDeducted := recalculatedDeductedDays(lt, newTotal, hasCert)
		if newTotal == lr.TotalDays && newDeducted == lr.DeductedDays {
			outcome = "unchanged"
			return nil
		}

		if newDeducted > lr.DeductedDays && lt.AnnualQuotaDays != nil && !in.ConfirmNegativeBalance {
			summary, err := s.balances.Summary(ctx, lr.UserID, lr.ChargedLeaveTypeID, lr.LeaveYear)
			if err != nil {
				return err
			}
			delta := newDeducted - lr.DeductedDays
			if summary.Remaining()-delta < 0 {
				outcome = "skipped"
				skipReason = "NEGATIVE_BALANCE"
				return nil
			}
		}

		if err := s.leaveReqs.UpdateRecalculatedActive(ctx, lr.ID, newTotal, newDeducted, now); err != nil {
			if errors.Is(err, repository.ErrInvalidStatus) {
				outcome = "unchanged"
				return nil
			}
			return err
		}

		if err := s.audit.Record(ctx, AuditInput{
			ActorID:    &in.AdminID,
			Action:     models.AuditLeaveRecalculated,
			EntityType: "leave_request",
			EntityID:   &lr.ID,
			Metadata: map[string]any{
				"old_total_days":    lr.TotalDays,
				"new_total_days":    newTotal,
				"old_deducted_days": lr.DeductedDays,
				"new_deducted_days": newDeducted,
			},
		}); err != nil {
			return err
		}
		outcome = "updated"
		return nil
	})
	if err != nil {
		return "", "", err
	}
	return outcome, skipReason, nil
}

func recalculatedDeductedDays(lt *models.LeaveType, totalDays int, hasCert bool) int {
	switch lt.DeductPolicy {
	case models.DeductAlways:
		return totalDays
	case models.DeductUnlessCertificate:
		if hasCert {
			return 0
		}
		return totalDays
	default:
		return 0
	}
}

func ensureRecalculateYear(year int) error {
	if year < 2020 || year > 2100 {
		return apperror.Validation([]apperror.FieldError{{
			Field: "year", Message: "tahun tidak valid",
		}})
	}
	return nil
}
