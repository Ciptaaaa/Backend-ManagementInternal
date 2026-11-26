package services

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/Ciptaaaa/Backend-ManagementInternal/models"
	"github.com/Ciptaaaa/Backend-ManagementInternal/repository"
	"github.com/Ciptaaaa/Backend-ManagementInternal/storage"
)

type LeaveService struct {
	leaveTypes repository.LeaveTypeRepository
	balances   repository.LeaveBalanceRepository
	leaveReqs  repository.LeaveRequestRepository
	attach     repository.LeaveAttachmentRepository
	holidays   repository.HolidayRepository
	tx         repository.TxManager
	audit      *AuditService
	notif      *NotificationService
	clock      Clock
	files      storage.FileStorage
	loc        *time.Location
	env        string
}

type LeaveDeps struct {
	LeaveTypes repository.LeaveTypeRepository
	Balances   repository.LeaveBalanceRepository
	LeaveReqs  repository.LeaveRequestRepository
	Attach     repository.LeaveAttachmentRepository
	Holidays   repository.HolidayRepository
	Tx         repository.TxManager
	Audit      *AuditService
	Notif      *NotificationService
	Clock      Clock
	Files      storage.FileStorage
	Location   *time.Location
	// Env dipakai sebagai prefix folder penyimpanan (development/staging/production).
	Env string
}

func NewLeaveService(d LeaveDeps) *LeaveService {
	return &LeaveService{
		leaveTypes: d.LeaveTypes,
		balances:   d.Balances,
		leaveReqs:  d.LeaveReqs,
		attach:     d.Attach,
		holidays:   d.Holidays,
		tx:         d.Tx,
		audit:      d.Audit,
		notif:      d.Notif,
		clock:      d.Clock,
		files:      d.Files,
		loc:        d.Location,
		env:        d.Env,
	}
}

type LeaveTypeView struct {
	ID                  uuid.UUID `json:"id"`
	Code                string    `json:"code"`
	Name                string    `json:"name"`
	AnnualQuotaDays     *int      `json:"annual_quota_days"`
	AllowCertificate    bool      `json:"allow_certificate"`
	DeductsQuota        bool      `json:"deducts_quota"`
	MinNoticeDays       int       `json:"min_notice_days"`
	MaxConsecWithout    int       `json:"max_consecutive_days_without_certificate"`
	MaxConsecWith       *int      `json:"max_consecutive_days_with_certificate"`
	CertificateGraceDay int       `json:"certificate_grace_days"`
}

func (s *LeaveService) ListLeaveTypes(ctx context.Context) ([]LeaveTypeView, error) {
	rows, err := s.leaveTypes.ListActive(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]LeaveTypeView, 0, len(rows))
	for i := range rows {
		lt := rows[i]
		out = append(out, LeaveTypeView{
			ID:               lt.ID,
			Code:             lt.Code,
			Name:             lt.Name,
			AnnualQuotaDays:  lt.AnnualQuotaDays,
			AllowCertificate: lt.AttachmentPolicy == models.AttachmentOptional,
			DeductsQuota: lt.DeductPolicy == models.DeductAlways ||
				lt.DeductPolicy == models.DeductUnlessCertificate,
			MinNoticeDays:       lt.MinNoticeDays,
			MaxConsecWithout:    lt.MaxConsecWithout,
			MaxConsecWith:       lt.MaxConsecWith,
			CertificateGraceDay: lt.CertificateGraceDay,
		})
	}
	return out, nil
}

type BalanceView struct {
	Year             int  `json:"year"`
	TotalQuota       int  `json:"total_quota"`
	ApprovedUsed     int  `json:"approved_used"`
	PendingReserved  int  `json:"pending_reserved"`
	Remaining        int  `json:"remaining"`
	RemainingDisplay int  `json:"remaining_display"`
	IsNegative       bool `json:"is_negative"`
}

func (s *LeaveService) BalanceForUser(ctx context.Context, userID uuid.UUID, year int) ([]BalanceView, error) {
	types, err := s.leaveTypes.ListActive(ctx)
	if err != nil {
		return nil, err
	}
	var out []BalanceView
	for i := range types {
		lt := types[i]
		if lt.AnnualQuotaDays == nil {
			continue
		}
		summary, err := s.balances.Summary(ctx, userID, lt.ID, year)
		if err != nil {
			return nil, err
		}
		out = append(out, toBalanceView(year, summary))
	}
	return out, nil
}

func toBalanceView(year int, summary repository.BalanceSummary) BalanceView {
	remaining := summary.Remaining()
	display := remaining
	if display < 0 {
		display = 0
	}
	return BalanceView{
		Year:             year,
		TotalQuota:       summary.TotalQuota,
		ApprovedUsed:     summary.ApprovedUsed,
		PendingReserved:  summary.PendingReserved,
		Remaining:        remaining,
		RemainingDisplay: display,
		IsNegative:       remaining < 0,
	}
}
