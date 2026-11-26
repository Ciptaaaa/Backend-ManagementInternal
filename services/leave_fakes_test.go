package services

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/Ciptaaaa/Backend-ManagementInternal/models"
	"github.com/Ciptaaaa/Backend-ManagementInternal/repository"
)

type leaveReqFake struct {
	leave            *models.LeaveRequest
	findErr          error
	statusCalls      int
	lastPatch        map[string]any
	lastFrom         models.RequestStatus
	beforeLockStatus func(context.Context)

	deductedActive int
	deductedSet    bool
}

func (f *leaveReqFake) Create(context.Context, *models.LeaveRequest) error { return nil }

func (f *leaveReqFake) FindByID(context.Context, uuid.UUID) (*models.LeaveRequest, error) {
	if f.findErr != nil {
		return nil, f.findErr
	}
	return f.leave, nil
}

func (f *leaveReqFake) FindActiveByUser(context.Context, uuid.UUID) ([]models.LeaveRequest, error) {
	return nil, nil
}

func (f *leaveReqFake) UpdateStatus(_ context.Context, _ uuid.UUID, from models.RequestStatus, patch map[string]any) (bool, error) {
	f.statusCalls++
	f.lastFrom = from
	f.lastPatch = patch
	return true, nil
}

func (f *leaveReqFake) UpdateDeducted(context.Context, uuid.UUID, int) error { return nil }

func (f *leaveReqFake) UpdateDeductedActive(_ context.Context, _ uuid.UUID, deducted int, _ time.Time) error {
	if f.leave == nil {
		return repository.ErrInvalidStatus
	}
	if f.leave.Status != models.StatusPending && f.leave.Status != models.StatusApproved {
		return repository.ErrInvalidStatus
	}
	f.deductedActive = deducted
	f.deductedSet = true
	return nil
}

func (f *leaveReqFake) UpdateRecalculatedActive(_ context.Context, _ uuid.UUID, totalDays, deductedDays int, _ time.Time) error {
	if f.leave == nil {
		return repository.ErrInvalidStatus
	}
	if f.leave.Status != models.StatusPending && f.leave.Status != models.StatusApproved {
		return repository.ErrInvalidStatus
	}
	f.leave.TotalDays = totalDays
	f.leave.DeductedDays = deductedDays
	f.deductedActive = deductedDays
	f.deductedSet = true
	return nil
}

func (f *leaveReqFake) LockActiveStatus(ctx context.Context, _ uuid.UUID) (models.RequestStatus, error) {
	f.touch(ctx, f.beforeLockStatus)
	if f.leave == nil {
		return "", repository.ErrInvalidStatus
	}
	if f.leave.Status != models.StatusPending && f.leave.Status != models.StatusApproved {
		return "", repository.ErrInvalidStatus
	}
	return f.leave.Status, nil
}

func (f *leaveReqFake) touch(ctx context.Context, hook func(context.Context)) {
	if hook != nil {
		hook(ctx)
	}
}

func (f *leaveReqFake) ListByUser(context.Context, repository.ListLeaveFilter) ([]models.LeaveRequest, int64, error) {
	return nil, 0, nil
}

func (f *leaveReqFake) ListAll(context.Context, repository.ListLeaveFilter) ([]models.LeaveRequest, int64, error) {
	return nil, 0, nil
}

func (f *leaveReqFake) ListByYear(context.Context, int) ([]models.LeaveRequest, error) {
	return nil, nil
}

func (f *leaveReqFake) CancelPendingByUser(context.Context, uuid.UUID, models.CancelReason, time.Time) (int64, error) {
	return 0, nil
}

func (f *leaveReqFake) MarkDuplicate(context.Context, uuid.UUID) error { return nil }

func (f *leaveReqFake) ListOverlapping(context.Context, uuid.UUID, time.Time, time.Time) ([]repository.OverlappingLeave, error) {
	return nil, nil
}

func (f *leaveReqFake) SetTxToken(context.Context) error { return nil }

type balanceFake struct {
	summary repository.BalanceSummary
}

func (f *balanceFake) LockForUpdate(context.Context, uuid.UUID, uuid.UUID, int) (*models.LeaveBalance, error) {
	return &models.LeaveBalance{}, nil
}

func (f *balanceFake) Summary(context.Context, uuid.UUID, uuid.UUID, int) (repository.BalanceSummary, error) {
	return f.summary, nil
}

func (f *balanceFake) SetQuota(context.Context, uuid.UUID, int) error { return nil }

type auditFakeNoop struct{}

func (auditFakeNoop) Create(context.Context, *models.AuditLog) error { return nil }
func (auditFakeNoop) List(context.Context, repository.ListAuditFilter) ([]models.AuditLog, int64, error) {
	return nil, 0, nil
}

func newLeaveSvcForTest(reqs *leaveReqFake, bal *balanceFake, now time.Time) *LeaveService {
	clock := &utilsFakeClock{now: now}
	return NewLeaveService(LeaveDeps{
		LeaveReqs: reqs,
		Balances:  bal,
		Tx:        holidayFakeTx{},
		Audit:     NewAuditService(auditFakeNoop{}, clock),
		Clock:     clock,
		Location:  jakarta,
	})
}
