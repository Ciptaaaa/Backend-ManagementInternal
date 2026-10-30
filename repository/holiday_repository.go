package repository

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"gorm.io/gorm"

	"github.com/Ciptaaaa/Backend-ManagementInternal/models"
)

type HolidayRepository interface {
	ListActiveByYears(ctx context.Context, years []int) ([]models.Holiday, error)
	LoadedYears(ctx context.Context, years []int) (map[int]bool, error)
	// MarkYearReady menandai tahun siap dipakai tanpa sinkronisasi
	// (dipakai instalasi HOLIDAY_PROVIDER=none atau input manual penuh).
	MarkYearReady(ctx context.Context, year int, actorID *uuid.UUID, note string) error
	UnmarkYearReady(ctx context.Context, year int) error
}

type holidayRepository struct{ db *gorm.DB }

func (r *holidayRepository) ListActiveByYears(ctx context.Context, years []int) ([]models.Holiday, error) {
	if len(years) == 0 {
		return nil, nil
	}

	parts := make([]string, 0, len(years))
	args := make([]any, 0, len(years)*2)
	for _, y := range years {
		parts = append(parts, "(date >= ? AND date < ?)")
		args = append(args, fmt.Sprintf("%d-01-01", y), fmt.Sprintf("%d-01-01", y+1))
	}

	var out []models.Holiday
	err := TxFrom(ctx, r.db).
		Where("is_active = ?", true).
		Where("("+strings.Join(parts, " OR ")+")", args...).
		Order("date").
		Find(&out).Error
	if err != nil {
		return nil, fmt.Errorf("list holidays: %w", err)
	}
	return out, nil
}

// LoadedYears menentukan tahun yang datanya sudah LENGKAP.
//
// Tahun dianggap siap bila SALAH SATU terpenuhi:
//  1. ada log sinkronisasi SUCCESS (data dari sumber resmi), atau
//  2. admin menandainya siap di holiday_year_readiness (instalasi tanpa
//     provider, atau admin mengisi hari libur sepenuhnya manual).
//
// Tanpa jalur (2), HOLIDAY_PROVIDER=none membuat fitur cuti mati total karena
// tidak ada cara menandai tahun siap.
//
// Sebelumnya sebuah tahun dianggap dimuat hanya karena ada minimal satu baris
// di tabel holidays, sehingga satu entri manual membuat sistem menghitung hari
// kerja tanpa peringatan padahal 24 hari libur lain belum ada.
func (r *holidayRepository) LoadedYears(ctx context.Context, years []int) (map[int]bool, error) {
	result := make(map[int]bool, len(years))
	if len(years) == 0 {
		return result, nil
	}

	type yearRow struct {
		Year int
	}
	var rows []yearRow
	err := TxFrom(ctx, r.db).Raw(`
		SELECT year FROM holidays_sync_log
		WHERE status = 'SUCCESS' AND year IN ?
		UNION
		SELECT year FROM holiday_year_readiness
		WHERE marked_ready = true AND year IN ?`, years, years).Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("loaded holiday years: %w", err)
	}
	for _, row := range rows {
		result[row.Year] = true
	}
	return result, nil
}

// MarkYearReady menandai tahun siap dipakai tanpa bergantung pada sinkronisasi.
func (r *holidayRepository) MarkYearReady(ctx context.Context, year int, actorID *uuid.UUID, note string) error {
	err := TxFrom(ctx, r.db).Exec(`
		INSERT INTO holiday_year_readiness (year, marked_ready, note, marked_by, created_at, updated_at)
		VALUES (?, true, ?, ?, now(), now())
		ON CONFLICT (year) DO UPDATE
		SET marked_ready = true, note = EXCLUDED.note,
		    marked_by = EXCLUDED.marked_by, updated_at = now()`,
		year, note, actorID).Error
	if err != nil {
		return fmt.Errorf("mark year ready: %w", err)
	}
	return nil
}

// UnmarkYearReady membatalkan penandaan (mis. admin keliru menandai).
func (r *holidayRepository) UnmarkYearReady(ctx context.Context, year int) error {
	err := TxFrom(ctx, r.db).Exec(
		`DELETE FROM holiday_year_readiness WHERE year = ?`, year).Error
	if err != nil {
		return fmt.Errorf("unmark year ready: %w", err)
	}
	return nil
}
