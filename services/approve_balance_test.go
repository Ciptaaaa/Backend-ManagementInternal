package services

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Ciptaaaa/Backend-ManagementInternal/models"
	"github.com/Ciptaaaa/Backend-ManagementInternal/repository"
)

// Regresi C1: Approve dulu tidak memeriksa sisa kuota sehingga admin bisa
// menyetujui 15 hari pada kuota 12 dan saldo menjadi -3 tanpa peringatan.
// Sekarang approve wajib konfirmasi bila hasilnya minus.

// fakeBalanceRepo mengembalikan ringkasan saldo yang ditentukan.
type fakeBalanceRepo struct {
	summary BalanceSummaryForTest
}

type BalanceSummaryForTest struct {
	TotalQuota, ApprovedUsed, PendingReserved int
}

func (f *fakeBalanceRepo) LockForUpdate(context.Context, uuid.UUID, uuid.UUID, int) (*models.LeaveBalance, error) {
	return &models.LeaveBalance{}, nil
}

func (f *fakeBalanceRepo) Summary(context.Context, uuid.UUID, uuid.UUID, int) (repository.BalanceSummary, error) {
	return repository.BalanceSummary{
		TotalQuota:      f.summary.TotalQuota,
		ApprovedUsed:    f.summary.ApprovedUsed,
		PendingReserved: f.summary.PendingReserved,
	}, nil
}

func (f *fakeBalanceRepo) SetQuota(context.Context, uuid.UUID, int) error { return nil }

// fakeLeaveReqRepo untuk approve.
type fakeLeaveReqRepo struct {
	lr        *models.LeaveRequest
	updated   bool
	updateErr error
}

func (f *fakeLeaveReqRepo) Create(context.Context, *models.LeaveRequest) error { return nil }
func (f *fakeLeaveReqRepo) FindByID(context.Context, uuid.UUID) (*models.LeaveRequest, error) {
	return f.lr, nil
}
func (f *fakeLeaveReqRepo) FindActiveByUser(context.Context, uuid.UUID) ([]models.LeaveRequest, error) {
	return nil, nil
}
func (f *fakeLeaveReqRepo) UpdateStatus(context.Context, uuid.UUID, models.RequestStatus, map[string]any) (bool, error) {
	if f.updateErr != nil {
		return false, f.updateErr
	}
	f.updated = true
	return true, nil
}
func (f *fakeLeaveReqRepo) UpdateDeducted(context.Context, uuid.UUID, int) error { return nil }
func (f *fakeLeaveReqRepo) ListByUser(context.Context, repository.ListLeaveFilter) ([]models.LeaveRequest, int64, error) {
	return nil, 0, nil
}
func (f *fakeLeaveReqRepo) ListAll(context.Context, repository.ListLeaveFilter) ([]models.LeaveRequest, int64, error) {
	return nil, 0, nil
}
func (f *fakeLeaveReqRepo) ListByYear(context.Context, int) ([]models.LeaveRequest, error) {
	return nil, nil
}
func (f *fakeLeaveReqRepo) CancelPendingByUser(context.Context, uuid.UUID, models.CancelReason, time.Time) (int64, error) {
	return 0, nil
}
func (f *fakeLeaveReqRepo) MarkDuplicate(context.Context, uuid.UUID) error { return nil }
func (f *fakeLeaveReqRepo) ListOverlapping(context.Context, uuid.UUID, time.Time, time.Time) ([]repository.OverlappingLeave, error) {
	return nil, nil
}
func (f *fakeLeaveReqRepo) SetTxToken(context.Context) error { return nil }

type fakeAuditRepo2 struct{}

func (fakeAuditRepo2) Create(context.Context, *models.AuditLog) error { return nil }
func (fakeAuditRepo2) List(context.Context, repository.ListAuditFilter) ([]models.AuditLog, int64, error) {
	return nil, 0, nil
}

func newApproveSvc(bal *fakeBalanceRepo, reqs *fakeLeaveReqRepo) *LeaveService {
	clock := &utilsFakeClock{now: time.Date(2026, 10, 30, 9, 0, 0, 0, jakarta)}
	return NewLeaveService(LeaveDeps{
		LeaveReqs: reqs,
		Balances:  bal,
		Tx:        holidayFakeTx{},
		Audit:     NewAuditService(fakeAuditRepo2{}, clock),
		Clock:     clock,
		Location:  jakarta,
	})
}

func pendingLeave() *models.LeaveRequest {
	return &models.LeaveRequest{
		ID: uuid.New(), UserID: uuid.New(), LeaveTypeID: uuid.New(),
		ChargedLeaveTypeID: uuid.New(), LeaveYear: 2026,
		TotalDays: 3, DeductedDays: 3, Status: models.StatusPending,
	}
}

func TestApprove_RejectsNegativeBalanceWithoutConfirmation(t *testing.T) {
	lr := pendingLeave()
	// Saldo setelah approve: 12 - 15 = -3
	bal := &fakeBalanceRepo{summary: BalanceSummaryForTest{
		TotalQuota: 12, ApprovedUsed: 15, PendingReserved: 0,
	}}
	reqs := &fakeLeaveReqRepo{lr: lr}
	svc := newApproveSvc(bal, reqs)

	_, err := svc.Approve(context.Background(), DecideInput{AdminID: uuid.New(), LeaveID: lr.ID})
	require.Error(t, err, "approve yang membuat saldo minus harus ditolak tanpa konfirmasi")
	assert.Contains(t, err.Error(), "NEGATIVE_BALANCE_CONFIRMATION_REQUIRED")
}

func TestApprove_AllowsNegativeWithConfirmation(t *testing.T) {
	lr := pendingLeave()
	bal := &fakeBalanceRepo{summary: BalanceSummaryForTest{
		TotalQuota: 12, ApprovedUsed: 15, PendingReserved: 0,
	}}
	reqs := &fakeLeaveReqRepo{lr: lr}
	svc := newApproveSvc(bal, reqs)

	_, err := svc.Approve(context.Background(), DecideInput{
		AdminID: uuid.New(), LeaveID: lr.ID, ConfirmNegativeBalance: true,
	})
	require.NoError(t, err)
	assert.True(t, reqs.updated)
}

func TestApprove_AllowsNonNegativeBalance(t *testing.T) {
	lr := pendingLeave()
	bal := &fakeBalanceRepo{summary: BalanceSummaryForTest{
		TotalQuota: 12, ApprovedUsed: 3, PendingReserved: 0,
	}}
	reqs := &fakeLeaveReqRepo{lr: lr}
	svc := newApproveSvc(bal, reqs)

	_, err := svc.Approve(context.Background(), DecideInput{AdminID: uuid.New(), LeaveID: lr.ID})
	require.NoError(t, err)
	assert.True(t, reqs.updated)
}
