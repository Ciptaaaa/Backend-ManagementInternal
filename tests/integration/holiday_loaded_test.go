//go:build integration

package integration_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/Ciptaaaa/Backend-ManagementInternal/repository"
)

// Regresi: sebuah tahun pernah dianggap "sudah dimuat" hanya karena ada
// minimal satu baris di tabel holidays. Dengan satu entri manual, perhitungan
// hari kerja berjalan tanpa peringatan padahal 24 hari libur lain belum ada,
// sehingga cuti memotong kuota lebih banyak dari seharusnya.
func TestLoadedYears_RequiresSuccessfulSyncNotJustRows(t *testing.T) {
	db := openDB(t)

	inTx(t, db, func(tx *gorm.DB) {
		year := time.Now().Year()
		repo := repository.New(tx).Holiday

		// Satu entri manual saja.
		require.NoError(t, tx.Exec(`
			INSERT INTO holidays (id, date, name, holiday_type, source, is_active)
			VALUES (?, ?, 'Tahun Baru', 'NATIONAL', 'MANUAL', true)
			ON CONFLICT (date) DO NOTHING`,
			uuid.New(), fmt.Sprintf("%d-01-01", year)).Error)

		loaded, err := repo.LoadedYears(tx.Statement.Context, []int{year})
		require.NoError(t, err)
		assert.False(t, loaded[year],
			"satu entri manual tidak boleh dianggap data tahun lengkap")
	})
}

func TestLoadedYears_TrueAfterSuccessfulSync(t *testing.T) {
	db := openDB(t)

	inTx(t, db, func(tx *gorm.DB) {
		year := time.Now().Year()
		repo := repository.New(tx).Holiday

		require.NoError(t, tx.Exec(`
			INSERT INTO holidays_sync_log (id, year, status, provider, items_upserted)
			VALUES (?, ?, 'SUCCESS', 'apiindonesia', 25)`,
			uuid.New(), year).Error)

		loaded, err := repo.LoadedYears(tx.Statement.Context, []int{year})
		require.NoError(t, err)
		assert.True(t, loaded[year], "log SUCCESS berarti data tahun siap dipakai")
	})
}

// EMPTY dan FAILED TIDAK boleh menandai tahun siap.
func TestLoadedYears_IgnoresFailedAndEmptySync(t *testing.T) {
	db := openDB(t)

	inTx(t, db, func(tx *gorm.DB) {
		year := time.Now().Year()
		repo := repository.New(tx).Holiday

		for _, status := range []string{"EMPTY", "FAILED"} {
			require.NoError(t, tx.Exec(`
				INSERT INTO holidays_sync_log (id, year, status, provider)
				VALUES (?, ?, ?, 'apiindonesia')`, uuid.New(), year, status).Error)
		}

		loaded, err := repo.LoadedYears(tx.Statement.Context, []int{year})
		require.NoError(t, err)
		assert.False(t, loaded[year], "EMPTY/FAILED tidak boleh menandai tahun siap")
	})
}

// Log SUCCESS tahun lain tidak boleh membuat tahun ini dianggap siap.
func TestLoadedYears_IsPerYear(t *testing.T) {
	db := openDB(t)

	inTx(t, db, func(tx *gorm.DB) {
		year := time.Now().Year()
		repo := repository.New(tx).Holiday

		require.NoError(t, tx.Exec(`
			INSERT INTO holidays_sync_log (id, year, status, provider)
			VALUES (?, ?, 'SUCCESS', 'apiindonesia')`, uuid.New(), year-1).Error)

		loaded, err := repo.LoadedYears(tx.Statement.Context, []int{year - 1, year})
		require.NoError(t, err)
		assert.True(t, loaded[year-1])
		assert.False(t, loaded[year], "tahun tanpa sync tetap belum siap")
	})
}
