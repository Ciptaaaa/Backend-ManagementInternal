package services

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Ciptaaaa/Backend-ManagementInternal/models"
)

// Regresi: admin adalah karyawan yang juga punya saldo cuti (PRD). Aturan
// pemisahan tugas "admin tidak boleh memutuskan pengajuan sendiri" hanya
// berlaku untuk APPROVE/REJECT (keputusan atas pengajuan). Pembatalan oleh admin
// adalah tindakan administratif (resign, salah input) dan harus tetap bisa
// dilakukan atas pengajuannya sendiri, dengan reason wajib.
func TestCancelByAdmin_AdminCanCancelOwnRequest(t *testing.T) {
	adminID := uuid.New()
	lr := &models.LeaveRequest{
		ID: uuid.New(), UserID: adminID, Status: models.StatusPending,
		StartDate: d(2026, 11, 9), EndDate: d(2026, 11, 10),
	}
	reqs := &leaveReqFake{leave: lr}
	svc := newLeaveSvcForTest(reqs, &balanceFake{}, time.Date(2026, 10, 30, 9, 0, 0, 0, jakarta))

	_, err := svc.CancelByAdmin(context.Background(), AdminCancelInput{
		AdminID: adminID, LeaveID: lr.ID, Reason: "Salah input tanggal",
	})
	require.NoError(t, err, "admin harus bisa membatalkan pengajuannya sendiri")
	assert.Equal(t, models.CancelByAdmin, reqs.lastPatch["cancel_reason"])
}

// Approve tetap wajib menolak pengajuan sendiri (keputusan atas nama diri).
func TestApprove_RejectsOwnRequest(t *testing.T) {
	adminID := uuid.New()
	lr := &models.LeaveRequest{
		ID: uuid.New(), UserID: adminID, Status: models.StatusPending,
		StartDate: d(2026, 11, 9), EndDate: d(2026, 11, 10),
	}
	reqs := &leaveReqFake{leave: lr}
	svc := newLeaveSvcForTest(reqs, &balanceFake{}, time.Date(2026, 10, 30, 9, 0, 0, 0, jakarta))

	_, err := svc.Approve(context.Background(), DecideInput{AdminID: adminID, LeaveID: lr.ID})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "FORBIDDEN")
	assert.Equal(t, 0, reqs.statusCalls, "tidak boleh ada perubahan status")
}

func TestReject_RejectsOwnRequest(t *testing.T) {
	adminID := uuid.New()
	lr := &models.LeaveRequest{
		ID: uuid.New(), UserID: adminID, Status: models.StatusPending,
		StartDate: d(2026, 11, 9), EndDate: d(2026, 11, 10),
	}
	reqs := &leaveReqFake{leave: lr}
	svc := newLeaveSvcForTest(reqs, &balanceFake{}, time.Date(2026, 10, 30, 9, 0, 0, 0, jakarta))

	_, err := svc.Reject(context.Background(), DecideInput{
		AdminID: adminID, LeaveID: lr.ID, Note: "tidak disetujui",
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "FORBIDDEN")
	assert.Equal(t, 0, reqs.statusCalls)
}

// Admin boleh membatalkan pengajuan karyawan lain; cancel_reason dan reason
// tercatat sebagai tindakan admin.
func TestCancelByAdmin_CancelsEmployeeRequest(t *testing.T) {
	employee := uuid.New()
	lr := &models.LeaveRequest{
		ID: uuid.New(), UserID: employee, Status: models.StatusApproved,
		StartDate: d(2026, 11, 9), EndDate: d(2026, 11, 10),
	}
	reqs := &leaveReqFake{leave: lr}
	svc := newLeaveSvcForTest(reqs, &balanceFake{}, time.Date(2026, 10, 30, 9, 0, 0, 0, jakarta))

	_, err := svc.CancelByAdmin(context.Background(), AdminCancelInput{
		AdminID: uuid.New(), LeaveID: lr.ID, Reason: "Karyawan resign",
	})
	require.NoError(t, err)
	assert.Equal(t, models.CancelByAdmin, reqs.lastPatch["cancel_reason"])
	assert.Equal(t, models.StatusApproved, reqs.lastFrom)
}

// Cancel tidak boleh mengisi reviewed_by/reviewed_at karena itu berarti admin
// meninjau pengajuan; pembatalan oleh pemilik bukan peninjauan.
func TestCancelByOwner_DoesNotRecordReviewer(t *testing.T) {
	owner := uuid.New()
	lr := &models.LeaveRequest{
		ID: uuid.New(), UserID: owner, Status: models.StatusPending,
		StartDate: d(2026, 11, 9), EndDate: d(2026, 11, 10),
	}
	reqs := &leaveReqFake{leave: lr}
	svc := newLeaveSvcForTest(reqs, &balanceFake{}, time.Date(2026, 10, 30, 9, 0, 0, 0, jakarta))

	_, err := svc.CancelByOwner(context.Background(), CancelInput{ActorID: owner, LeaveID: lr.ID})
	require.NoError(t, err)
	assert.NotContains(t, reqs.lastPatch, "reviewed_by", "cancel pemilik bukan peninjauan admin")
	assert.NotContains(t, reqs.lastPatch, "reviewed_at")
	assert.NotContains(t, reqs.lastPatch, "review_note")
}
