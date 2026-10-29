package repository

import (
	"context"
	"fmt"

	"gorm.io/gorm"

	"github.com/Ciptaaaa/Backend-ManagementInternal/models"
)

type HolidayRepository interface {
	ListActiveByYears(ctx context.Context, years []int) ([]models.Holiday, error)
	LoadedYears(ctx context.Context, years []int) (map[int]bool, error)
}

type holidayRepository struct{ db *gorm.DB }

func (r *holidayRepository) ListActiveByYears(ctx context.Context, years []int) ([]models.Holiday, error) {
	if len(years) == 0 {
		return nil, nil
	}
	var out []models.Holiday
	err := TxFrom(ctx, r.db).
		Where("is_active = ? AND EXTRACT(YEAR FROM date) IN ?", true, years).
		Order("date").
		Find(&out).Error
	if err != nil {
		return nil, fmt.Errorf("list holidays: %w", err)
	}
	return out, nil
}

// LoadedYears menentukan tahun yang datanya sudah ada. Tahun tanpa satu pun
// baris dianggap belum dimuat sehingga submit ditolak HOLIDAYS_NOT_LOADED;
// menghitung tanpa data libur akan memotong kuota lebih banyak dari seharusnya.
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
		SELECT DISTINCT EXTRACT(YEAR FROM date)::int AS year
		FROM holidays WHERE EXTRACT(YEAR FROM date) IN ?`, years).Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("loaded holiday years: %w", err)
	}
	for _, row := range rows {
		result[row.Year] = true
	}
	return result, nil
}
