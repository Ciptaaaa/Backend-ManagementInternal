package repository

import (
	"context"
	"fmt"
	"strings"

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
		SELECT DISTINCT year
		FROM holidays_sync_log
		WHERE status = 'SUCCESS' AND year IN ?`, years).Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("loaded holiday years: %w", err)
	}
	for _, row := range rows {
		result[row.Year] = true
	}
	return result, nil
}
