//go:build integration

package integration_test

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/Ciptaaaa/Backend-ManagementInternal/repository"
)

// Regresi P3: limiter memori saja membuat batas efektif = limit x jumlah
// instance. Store bersama di PostgreSQL harus menjaga hitungan tetap satu
// lintas instance dan tetap akurat saat banyak permintaan bersamaan.
func TestRateLimit_SharedBudgetAcrossInstances(t *testing.T) {
	db := openDB(t)
	ctx := context.Background()
	scope := "it-" + uuid.NewString()[:8]
	key := "192.0.2." + uuid.NewString()[:8]

	t.Cleanup(func() {
		_ = db.Exec(`DELETE FROM rate_limit_hits WHERE scope = ?`, scope).Error
	})

	// Dua "instance" memakai dua objek repository terpisah.
	a := repository.New(db).RateLimit
	b := repository.New(db).RateLimit

	for i := 1; i <= 3; i++ {
		hits, err := a.Hit(ctx, scope, key, time.Minute)
		require.NoError(t, err)
		require.Equal(t, i, hits, "counter harus naik satu per percobaan")
	}
	hits, err := b.Hit(ctx, scope, key, time.Minute)
	require.NoError(t, err)
	require.Equal(t, 4, hits, "instance lain harus melihat hitungan yang sama")
}

// Kenaikan counter harus atomik: N percobaan paralel menghasilkan nilai akhir N,
// tidak ada yang hilang atau dobel.
func TestRateLimit_ConcurrentIncrementsAreAtomic(t *testing.T) {
	db := openDB(t)
	ctx := context.Background()
	scope := "itc-" + uuid.NewString()[:8]
	key := "key"

	t.Cleanup(func() {
		_ = db.Exec(`DELETE FROM rate_limit_hits WHERE scope = ?`, scope).Error
	})

	const workers = 40
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			repo := repository.New(db).RateLimit
			if _, err := repo.Hit(ctx, scope, key, time.Minute); err != nil {
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}

	var final int
	require.NoError(t, db.Raw(`
		SELECT COALESCE(SUM(hits), 0) FROM rate_limit_hits WHERE scope = ? AND key = ?`,
		scope, key).Scan(&final).Error)
	require.Equal(t, workers, final, "tidak boleh ada kenaikan yang hilang")
}

// Jendela berbeda harus dihitung terpisah dan sweep membuang jendela lama.
func TestRateLimit_WindowRotationAndSweep(t *testing.T) {
	db := openDB(t)
	ctx := context.Background()
	scope := "itw-" + uuid.NewString()[:8]
	key := "key"

	t.Cleanup(func() {
		_ = db.Exec(`DELETE FROM rate_limit_hits WHERE scope = ?`, scope).Error
	})

	repo := repository.New(db).RateLimit
	hits, err := repo.Hit(ctx, scope, key, time.Minute)
	require.NoError(t, err)
	require.Equal(t, 1, hits)

	// Pindahkan baris ke jendela lama, lalu sweep harus menghapusnya.
	require.NoError(t, db.Exec(`
		UPDATE rate_limit_hits SET window_start = now() - interval '1 hour'
		WHERE scope = ?`, scope).Error)

	deleted, err := repo.Sweep(ctx, time.Now().Add(-10*time.Minute))
	require.NoError(t, err)
	require.GreaterOrEqual(t, deleted, int64(1))

	hits, err = repo.Hit(ctx, scope, key, time.Minute)
	require.NoError(t, err)
	require.Equal(t, 1, hits, "setelah sweep, jendela baru mulai dari 1")
}

var _ = fmt.Sprintf
