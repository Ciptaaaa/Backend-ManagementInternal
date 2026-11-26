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

func newApproveSvc(bal *balanceFake, reqs *leaveReqFake) *LeaveService {
	return newLeaveSvcForTest(reqs, bal, time.Date(2026, 10, 30, 9, 0, 0, 0, jakarta))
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
	bal := &balanceFake{summary: repository.BalanceSummary{
		TotalQuota: 12, ApprovedUsed: 15, PendingReserved: 0,
	}}
	reqs := &leaveReqFake{leave: lr}
	svc := newApproveSvc(bal, reqs)

	_, err := svc.Approve(context.Background(), DecideInput{AdminID: uuid.New(), LeaveID: lr.ID})
	require.Error(t, err, "approve yang membuat saldo minus harus ditolak tanpa konfirmasi")
	assert.Contains(t, err.Error(), "NEGATIVE_BALANCE_CONFIRMATION_REQUIRED")
}

func TestApprove_AllowsNegativeWithConfirmation(t *testing.T) {
	lr := pendingLeave()
	bal := &balanceFake{summary: repository.BalanceSummary{
		TotalQuota: 12, ApprovedUsed: 15, PendingReserved: 0,
	}}
	reqs := &leaveReqFake{leave: lr}
	svc := newApproveSvc(bal, reqs)

	_, err := svc.Approve(context.Background(), DecideInput{
		AdminID: uuid.New(), LeaveID: lr.ID, ConfirmNegativeBalance: true,
	})
	require.NoError(t, err)
	assert.Equal(t, 1, reqs.statusCalls)
}

func TestApprove_AllowsNonNegativeBalance(t *testing.T) {
	lr := pendingLeave()
	bal := &balanceFake{summary: repository.BalanceSummary{
		TotalQuota: 12, ApprovedUsed: 3, PendingReserved: 0,
	}}
	reqs := &leaveReqFake{leave: lr}
	svc := newApproveSvc(bal, reqs)

	_, err := svc.Approve(context.Background(), DecideInput{AdminID: uuid.New(), LeaveID: lr.ID})
	require.NoError(t, err)
	assert.Equal(t, 1, reqs.statusCalls)
}
