//go:build integration

package integration_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/Ciptaaaa/Backend-ManagementInternal/repository"
)

func TestProbe_TokenDoesNotLeakAcrossPooledConnections(t *testing.T) {
	db := openDB(t)
	ctx := context.Background()
	f := fixtureOutOfTx(t, db)
	year := time.Now().Year()

	leaveID := uuid.New()
	insertLeave(t, db, leaveID, f.userA, f.annualID, f.annualID,
		fmt.Sprintf("%d-05-04", year), fmt.Sprintf("%d-05-05", year), 2, 2, "PENDING")

	// Transaksi pertama: meniru service yang menyetel token lalu commit.
	repos := repository.New(db)
	err := repos.Tx.WithTx(ctx, func(ctx context.Context) error {
		return repos.LeaveRequest.SetTxToken(ctx)
	})
	require.NoError(t, err)

	// Transaksi kedua: TIDAK menyetel token. Menulis deducted_days harus ditolak.
	var guardErr error
	_ = repos.Tx.WithTx(ctx, func(ctx context.Context) error {
		guardErr = db.Exec(`UPDATE leave_requests SET deducted_days = 0 WHERE id = ?`, leaveID).Error
		return nil
	})
	require.Error(t, guardErr,
		"token tertinggal ke koneksi/transaksi berikutnya; guard tidak melindungi")
	require.Contains(t, guardErr.Error(), "deducted_days")
}

// Variasi dengan banyak koneksi: pool bisa memberi koneksi berbeda, dan guard
// harus tetap menolak di semua koneksi.
func TestProbe_TokenDoesNotLeakAcrossManyConnections(t *testing.T) {
	db := openDB(t)
	ctx := context.Background()
	f := fixtureOutOfTx(t, db)
	year := time.Now().Year()

	sqlDB, err := db.DB()
	require.NoError(t, err)
	// Kecilkan pool agar koneksi pasti dipakai ulang.
	sqlDB.SetMaxOpenConns(2)

	repos := repository.New(db)
	ids := make([]uuid.UUID, 0, 6)
	for i := 0; i < 6; i++ {
		id := uuid.New()
		insertLeave(t, db, id, f.userA, f.annualID, f.annualID,
			fmt.Sprintf("%d-06-%02d", year, 2+i*2), fmt.Sprintf("%d-06-%02d", year, 3+i*2),
			2, 2, "PENDING")
		ids = append(ids, id)

		// Transaksi bertoken (seperti service) lalu commit.
		require.NoError(t, repos.Tx.WithTx(ctx, func(ctx context.Context) error {
			return repos.LeaveRequest.SetTxToken(ctx)
		}))

		// Transaksi tanpa token harus tetap ditolak.
		var guardErr error
		_ = repos.Tx.WithTx(ctx, func(ctx context.Context) error {
			guardErr = db.Exec(`UPDATE leave_requests SET deducted_days = 0 WHERE id = ?`, id).Error
			return nil
		})
		require.Error(t, guardErr, "koneksi ke-%d meloloskan penulisan tanpa token", i)
	}
}

var _ = gorm.ErrRecordNotFound
