package repository

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/Ciptaaaa/Backend-ManagementInternal/models"
)

// HolidayAdminRepository menangani operasi tulis hari libur dan log sinkronisasi.
// Dipisah dari HolidayRepository agar jalur baca (dipakai perhitungan cuti)
// tetap kecil dan tidak bergantung pada operasi admin.
type HolidayAdminRepository interface {
	// UpsertBatch menulis hasil sinkronisasi dalam satu query. Baris MANUAL
	// dan yang sudah di-override TIDAK disentuh.
	UpsertBatch(ctx context.Context, rows []models.Holiday) (upserted int, err error)
	ListByYears(ctx context.Context, years []int, includeInactive bool) ([]models.Holiday, error)
	Create(ctx context.Context, h *models.Holiday) error
	Update(ctx context.Context, id uuid.UUID, patch map[string]any) (*models.Holiday, error)
	Delete(ctx context.Context, id uuid.UUID) error
	FindByID(ctx context.Context, id uuid.UUID) (*models.Holiday, error)

	CreateSyncLog(ctx context.Context, log *models.HolidaySyncLog) error
	ListSyncLogs(ctx context.Context, year *int, limit int) ([]models.HolidaySyncLog, error)
	CountWorkingDayChanges(ctx context.Context, year int) (int, error)
}

type holidayAdminRepository struct{ db *gorm.DB }

// UpsertBatch memakai ON CONFLICT (date) DO UPDATE dengan syarat: baris hasil
// API dan belum di-override. Satu statement untuk semua baris, sehingga sync
// 25 hari libur tidak menjadi 25 query.
func (r *holidayAdminRepository) UpsertBatch(ctx context.Context, rows []models.Holiday) (int, error) {
	if len(rows) == 0 {
		return 0, nil
	}
	res := TxFrom(ctx, r.db).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "date"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"name", "description", "holiday_type", "external_id", "last_synced_at", "updated_at",
		}),
		// Baris yang dioverride admin atau berasal dari input manual tidak
		// boleh ditimpa sinkronisasi berikutnya (PRD 5.9).
		Where: clause.Where{Exprs: []clause.Expression{
			clause.Expr{SQL: "holidays.is_overridden = false"},
			clause.Expr{SQL: "holidays.source = 'API'"},
		}},
	}).CreateInBatches(rows, 200)
	if res.Error != nil {
		return 0, fmt.Errorf("upsert holidays: %w", res.Error)
	}
	return int(res.RowsAffected), nil
}

func (r *holidayAdminRepository) ListByYears(ctx context.Context, years []int, includeInactive bool) ([]models.Holiday, error) {
	q := TxFrom(ctx, r.db).Model(&models.Holiday{})
	if !includeInactive {
		q = q.Where("is_active = ?", true)
	}
	if len(years) > 0 {
		parts := make([]string, 0, len(years))
		args := make([]any, 0, len(years)*2)
		for _, y := range years {
			parts = append(parts, "(date >= ? AND date < ?)")
			args = append(args, fmt.Sprintf("%d-01-01", y), fmt.Sprintf("%d-01-01", y+1))
		}
		q = q.Where("("+strings.Join(parts, " OR ")+")", args...)
	}

	var out []models.Holiday
	if err := q.Order("date").Limit(500).Find(&out).Error; err != nil {
		return nil, fmt.Errorf("list holidays admin: %w", err)
	}
	return out, nil
}

func (r *holidayAdminRepository) Create(ctx context.Context, h *models.Holiday) error {
	if err := TxFrom(ctx, r.db).Create(h).Error; err != nil {
		// Tanggal unik; tanpa pemetaan ini klien menerima 500 yang tidak
		// menjelaskan apa pun.
		if isUniqueViolation(err, "holidays_date_key") {
			return ErrDuplicateDate
		}
		return fmt.Errorf("create holiday: %w", err)
	}
	return nil
}

func (r *holidayAdminRepository) Update(ctx context.Context, id uuid.UUID, patch map[string]any) (*models.Holiday, error) {
	res := TxFrom(ctx, r.db).Model(&models.Holiday{}).Where("id = ?", id).Updates(patch)
	if res.Error != nil {
		return nil, fmt.Errorf("update holiday: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		// Bisa berarti tidak ditemukan atau nilai sama; bedakan dengan SELECT.
		if _, err := r.FindByID(ctx, id); err != nil {
			return nil, err
		}
	}
	return r.FindByID(ctx, id)
}

func (r *holidayAdminRepository) FindByID(ctx context.Context, id uuid.UUID) (*models.Holiday, error) {
	var h models.Holiday
	err := TxFrom(ctx, r.db).Where("id = ?", id).First(&h).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("find holiday: %w", err)
	}
	return &h, nil
}

func (r *holidayAdminRepository) Delete(ctx context.Context, id uuid.UUID) error {
	res := TxFrom(ctx, r.db).Where("id = ?", id).Delete(&models.Holiday{})
	if res.Error != nil {
		return fmt.Errorf("delete holiday: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *holidayAdminRepository) CreateSyncLog(ctx context.Context, log *models.HolidaySyncLog) error {
	if err := TxFrom(ctx, r.db).Create(log).Error; err != nil {
		return fmt.Errorf("create sync log: %w", err)
	}
	return nil
}

func (r *holidayAdminRepository) ListSyncLogs(ctx context.Context, year *int, limit int) ([]models.HolidaySyncLog, error) {
	q := TxFrom(ctx, r.db).Model(&models.HolidaySyncLog{})
	if year != nil {
		q = q.Where("year = ?", *year)
	}
	var out []models.HolidaySyncLog
	if err := q.Order("created_at DESC").Limit(limit).Find(&out).Error; err != nil {
		return nil, fmt.Errorf("list sync logs: %w", err)
	}
	return out, nil
}

// CountWorkingDayChanges membandingkan jumlah hari kerja pada satu tahun
// sebelum dan sesudah sinkronisasi untuk memutuskan needs_recalculation.
// Hanya hari kerja (Senin-Jumat) dikurangi menyederhanakan perbandingan;
// nilai absolut tidak penting, yang penting apakah berubah.
func (r *holidayAdminRepository) CountWorkingDayChanges(ctx context.Context, year int) (int, error) {
	var total int
	err := TxFrom(ctx, r.db).Raw(`
		SELECT COUNT(*)::int FROM holidays
		WHERE is_active = true AND date >= ? AND date < ?`,
		fmt.Sprintf("%d-01-01", year), fmt.Sprintf("%d-01-01", year+1)).Scan(&total).Error
	if err != nil {
		return 0, fmt.Errorf("count holidays: %w", err)
	}
	return total, nil
}
