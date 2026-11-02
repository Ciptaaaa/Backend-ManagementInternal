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

// Regresi P0: CancelByOwner hanya memeriksa "pemilik ATAU admin". Dua varian
// bug-nya:
//  1. Saat ActorRole diisi ADMIN, admin bisa membatalkan pengajuan karyawan
//     lewat endpoint karyawan (status, cancel_reason, dan audit jadi salah).
//  2. Di produksi controller tidak pernah mengisi ActorRole, sehingga syarat
//     "bukan admin" selalu terpenuhi dan ALLOW semua orang yang login bisa
//     membatalkan pengajuan karyawan lain, plus menghasilkan cancel_reason
//     EMPLOYEE_CANCELLED dan audit "..._BY_OWNER" milik korban.
//
// Perbaikan: otorisasi murni berdasarkan kepemilikan, tanpa parameter role.
func TestCancelByOwner_RejectsNonOwner(t *testing.T) {
	ownerID := uuid.New()
	otherID := uuid.New()
	lr := &models.LeaveRequest{
		ID: uuid.New(), UserID: ownerID,
		Status:    models.StatusPending,
		StartDate: d(2026, 11, 9), EndDate: d(2026, 11, 10),
	}
	reqs := &leaveReqFake{leave: lr}
	svc := newLeaveSvcForTest(reqs, &balanceFake{}, time.Date(2026, 10, 30, 9, 0, 0, 0, jakarta))

	_, err := svc.CancelByOwner(context.Background(), CancelInput{
		ActorID: otherID,
		LeaveID: lr.ID,
	})

	require.Error(t, err, "admin tidak boleh memakai endpoint cancel milik karyawan")
	assert.Contains(t, err.Error(), "NOT_FOUND", "akses data orang lain wajib 404, bukan 403")
	assert.Equal(t, 0, reqs.statusCalls, "tidak boleh ada perubahan status")
}

func TestCancelByOwner_OwnerCanCancelPending(t *testing.T) {
	ownerID := uuid.New()
	lr := &models.LeaveRequest{
		ID: uuid.New(), UserID: ownerID,
		Status:    models.StatusPending,
		StartDate: d(2026, 11, 9), EndDate: d(2026, 11, 10),
	}
	reqs := &leaveReqFake{leave: lr}
	svc := newLeaveSvcForTest(reqs, &balanceFake{}, time.Date(2026, 10, 30, 9, 0, 0, 0, jakarta))

	_, err := svc.CancelByOwner(context.Background(), CancelInput{
		ActorID: ownerID,
		LeaveID: lr.ID,
	})
	require.NoError(t, err)
	require.Equal(t, 1, reqs.statusCalls)
	assert.Equal(t, models.CancelByEmployee, reqs.lastPatch["cancel_reason"])
	assert.Equal(t, models.StatusPending, reqs.lastFrom, "transisi bersyarat harus dari status yang dibaca")
}

func TestCancelByOwner_ApprovedOnlyBeforeStart(t *testing.T) {
	ownerID := uuid.New()

	t.Run("besok masih boleh", func(t *testing.T) {
		lr := &models.LeaveRequest{
			ID: uuid.New(), UserID: ownerID,
			Status:    models.StatusApproved,
			StartDate: d(2026, 10, 31), EndDate: d(2026, 11, 2),
		}
		svc := newLeaveSvcForTest(&leaveReqFake{leave: lr}, &balanceFake{},
			time.Date(2026, 10, 30, 9, 0, 0, 0, jakarta))
		_, err := svc.CancelByOwner(context.Background(), CancelInput{ActorID: ownerID, LeaveID: lr.ID})
		require.NoError(t, err)
	})

	t.Run("mulai hari ini ditolak", func(t *testing.T) {
		lr := &models.LeaveRequest{
			ID: uuid.New(), UserID: ownerID,
			Status:    models.StatusApproved,
			StartDate: d(2026, 10, 30), EndDate: d(2026, 10, 31),
		}
		reqs := &leaveReqFake{leave: lr}
		svc := newLeaveSvcForTest(reqs, &balanceFake{},
			time.Date(2026, 10, 30, 9, 0, 0, 0, jakarta))
		_, err := svc.CancelByOwner(context.Background(), CancelInput{ActorID: ownerID, LeaveID: lr.ID})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "LEAVE_ALREADY_STARTED")
		assert.Equal(t, 0, reqs.statusCalls)
	})
}

func TestCancelByOwner_RejectsInvalidStatus(t *testing.T) {
	ownerID := uuid.New()
	lr := &models.LeaveRequest{
		ID: uuid.New(), UserID: ownerID, Status: models.StatusRejected,
		StartDate: d(2026, 11, 9), EndDate: d(2026, 11, 10),
	}
	reqs := &leaveReqFake{leave: lr}
	svc := newLeaveSvcForTest(reqs, &balanceFake{}, time.Date(2026, 10, 30, 9, 0, 0, 0, jakarta))

	_, err := svc.CancelByOwner(context.Background(), CancelInput{ActorID: ownerID, LeaveID: lr.ID})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "INVALID_STATUS_TRANSITION")
	assert.Equal(t, 0, reqs.statusCalls)
}

func TestCancelByAdmin_RequiresReason(t *testing.T) {
	lr := &models.LeaveRequest{
		ID: uuid.New(), UserID: uuid.New(), Status: models.StatusPending,
		StartDate: d(2026, 11, 9), EndDate: d(2026, 11, 10),
	}
	svc := newLeaveSvcForTest(&leaveReqFake{leave: lr}, &balanceFake{},
		time.Date(2026, 10, 30, 9, 0, 0, 0, jakarta))

	_, err := svc.CancelByAdmin(context.Background(), AdminCancelInput{AdminID: uuid.New(), LeaveID: lr.ID})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "REVIEW_NOTE_REQUIRED")
}

func TestCancelByAdmin_UsesAdminReason(t *testing.T) {
	lr := &models.LeaveRequest{
		ID: uuid.New(), UserID: uuid.New(), Status: models.StatusPending,
		StartDate: d(2026, 11, 9), EndDate: d(2026, 11, 10),
	}
	reqs := &leaveReqFake{leave: lr}
	svc := newLeaveSvcForTest(reqs, &balanceFake{}, time.Date(2026, 10, 30, 9, 0, 0, 0, jakarta))

	_, err := svc.CancelByAdmin(context.Background(), AdminCancelInput{
		AdminID: uuid.New(), LeaveID: lr.ID, Reason: "Karyawan mengundurkan diri",
	})
	require.NoError(t, err)
	assert.Equal(t, models.CancelByAdmin, reqs.lastPatch["cancel_reason"])
	assert.Equal(t, "Karyawan mengundurkan diri", reqs.lastPatch["review_note"])
}

// Menjaga pemetaan NOT_FOUND repository -> AppError 404.
func TestCancelByOwner_MissingRequestIsNotFound(t *testing.T) {
	svc := newLeaveSvcForTest(&leaveReqFake{findErr: repository.ErrNotFound}, &balanceFake{},
		time.Date(2026, 10, 30, 9, 0, 0, 0, jakarta))

	_, err := svc.CancelByOwner(context.Background(), CancelInput{ActorID: uuid.New(), LeaveID: uuid.New()})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "NOT_FOUND")
}
