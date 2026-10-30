package services

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/Ciptaaaa/Backend-ManagementInternal/holiday"
	"github.com/Ciptaaaa/Backend-ManagementInternal/models"
	"github.com/Ciptaaaa/Backend-ManagementInternal/repository"
	"github.com/Ciptaaaa/Backend-ManagementInternal/utils/apperror"
)

// HolidayService menyinkronkan hari libur dari provider dan mengelola override
// admin. Provider HANYA dipanggil dari sini, dan service ini hanya dipanggil
// job terjadwal atau endpoint admin, tidak pernah dari request pengguna.
type HolidayService struct {
	admin        repository.HolidayAdminRepository
	reader       repository.HolidayRepository
	leaveReq     repository.LeaveRequestRepository
	balances     repository.LeaveBalanceRepository
	tx           repository.TxManager
	audit        *AuditService
	clock        Clock
	provider     holiday.Provider
	providerName string
	loc          *time.Location
}

type HolidayDeps struct {
	Admin        repository.HolidayAdminRepository
	Reader       repository.HolidayRepository
	LeaveReqs    repository.LeaveRequestRepository
	Balances     repository.LeaveBalanceRepository
	Tx           repository.TxManager
	Audit        *AuditService
	Clock        Clock
	Provider     holiday.Provider
	ProviderName string
	Location     *time.Location
}

func NewHolidayService(d HolidayDeps) *HolidayService {
	return &HolidayService{
		admin: d.Admin, reader: d.Reader, leaveReq: d.LeaveReqs,
		balances: d.Balances, tx: d.Tx, audit: d.Audit, clock: d.Clock,
		provider: d.Provider, providerName: d.ProviderName, loc: d.Location,
	}
}

type SyncResult struct {
	Year               int    `json:"year"`
	Status             string `json:"status"`
	ItemsReceived      int    `json:"items_received"`
	ItemsUpserted      int    `json:"items_upserted"`
	NeedsRecalculation bool   `json:"needs_recalculation"`
	Message            string `json:"message,omitempty"`
}

// Sync mengambil data satu tahun lalu menyimpannya.
//
// Aturan penting:
//   - Respons kosong/error TIDAK menghapus cache lokal (dikembalikan EMPTY/FAILED).
//   - Baris MANUAL dan yang dioverride admin tidak ditimpa.
//   - Upsert dilakukan satu batch, bukan per baris.
//   - needs_recalculation ditandai bila jumlah hari libur aktif berubah.
func (s *HolidayService) Sync(ctx context.Context, year int) (*SyncResult, error) {
	if s.provider == nil {
		return nil, apperror.Unprocessable("HOLIDAY_PROVIDER_DISABLED",
			"Sinkronisasi hari libur tidak aktif. Isi hari libur secara manual.")
	}

	now := s.clock.Now()
	before, err := s.admin.CountWorkingDayChanges(ctx, year)
	if err != nil {
		return nil, err
	}

	entries, fetchErr := s.provider.FetchYear(ctx, year)

	result := &SyncResult{Year: year}
	var logEntry models.HolidaySyncLog

	if fetchErr != nil {
		status := models.HolidaySyncFailed
		if errors.Is(fetchErr, holiday.ErrEmptyResponse) {
			status = models.HolidaySyncEmpty
		}
		msg := fetchErr.Error()
		result.Status = string(status)
		result.Message = msg
		logEntry = models.HolidaySyncLog{
			ID: uuid.New(), Year: year, Status: status, Provider: s.providerName,
			Error: &msg, CreatedAt: now,
		}
		// Log saja, jangan ubah data hari libur.
		if err := s.admin.CreateSyncLog(ctx, &logEntry); err != nil {
			return nil, err
		}
		return result, nil
	}

	rows := make([]models.Holiday, 0, len(entries))
	for _, e := range entries {
		hid := fmt.Sprintf("api-%d-%s", year, e.Date.Format("2006-01-02"))
		rows = append(rows, models.Holiday{
			ID:           uuid.New(),
			Date:         e.Date,
			Name:         truncateRunes(e.Name, 200),
			Description:  e.Description,
			HolidayType:  toHolidayType(e.Type),
			Source:       models.HolidaySourceAPI,
			IsActive:     true,
			IsOverridden: false,
			ExternalID:   &hid,
			LastSyncedAt: &now,
			CreatedAt:    now,
			UpdatedAt:    now,
		})
	}

	var upserted int
	err = s.tx.WithTx(ctx, func(ctx context.Context) error {
		var err error
		upserted, err = s.admin.UpsertBatch(ctx, rows)
		if err != nil {
			return err
		}

		after, err := s.admin.CountWorkingDayChanges(ctx, year)
		if err != nil {
			return err
		}

		needsRecalc := after != before
		result.NeedsRecalculation = needsRecalc
		result.ItemsReceived = len(entries)
		result.ItemsUpserted = upserted
		result.Status = string(models.HolidaySyncSuccess)

		logEntry = models.HolidaySyncLog{
			ID: uuid.New(), Year: year, Status: models.HolidaySyncSuccess,
			Provider: s.providerName, ItemsReceived: len(entries),
			ItemsUpserted: upserted, NeedsRecalculation: needsRecalc, CreatedAt: now,
		}
		if err := s.admin.CreateSyncLog(ctx, &logEntry); err != nil {
			return err
		}

		return s.audit.Record(ctx, AuditInput{
			Action:     models.AuditHolidaySynced,
			EntityType: "holiday",
			Metadata: map[string]any{
				"year": year, "received": len(entries),
				"upserted": upserted, "needs_recalculation": needsRecalc,
			},
		})
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// SyncYearRange menyinkronkan beberapa tahun sekaligus (tahun berjalan + depan).
func (s *HolidayService) SyncYearRange(ctx context.Context, years []int) ([]SyncResult, error) {
	out := make([]SyncResult, 0, len(years))
	for _, y := range years {
		res, err := s.Sync(ctx, y)
		if err != nil {
			return out, err
		}
		out = append(out, *res)
	}
	return out, nil
}

func toHolidayType(t holiday.Type) models.HolidayType {
	if t == holiday.TypeCollectiveLeave {
		return models.HolidayCollectiveLeave
	}
	return models.HolidayNational
}

func truncateRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max])
}

type HolidayView struct {
	ID           uuid.UUID            `json:"id"`
	Date         string               `json:"date"`
	Name         string               `json:"name"`
	Description  string               `json:"description"`
	Type         models.HolidayType   `json:"type"`
	Source       models.HolidaySource `json:"source"`
	IsActive     bool                 `json:"is_active"`
	IsOverridden bool                 `json:"is_overridden"`
	OverrideNote *string              `json:"override_note"`
	ExternalID   *string              `json:"external_id"`
	LastSyncedAt *time.Time           `json:"last_synced_at"`
}

func (s *HolidayService) List(ctx context.Context, years []int, includeInactive bool) ([]HolidayView, error) {
	rows, err := s.admin.ListByYears(ctx, years, includeInactive)
	if err != nil {
		return nil, err
	}
	out := make([]HolidayView, 0, len(rows))
	for i := range rows {
		out = append(out, s.toView(&rows[i]))
	}
	return out, nil
}

func (s *HolidayService) toView(h *models.Holiday) HolidayView {
	return HolidayView{
		ID:           h.ID,
		Date:         h.Date.In(s.loc).Format("2006-01-02"),
		Name:         h.Name,
		Description:  h.Description,
		Type:         h.HolidayType,
		Source:       h.Source,
		IsActive:     h.IsActive,
		IsOverridden: h.IsOverridden,
		OverrideNote: h.OverrideNote,
		ExternalID:   h.ExternalID,
		LastSyncedAt: h.LastSyncedAt,
	}
}

type CreateHolidayInput struct {
	Date        time.Time
	Name        string
	Description string
	Type        models.HolidayType
	ActorID     uuid.UUID
}

func (s *HolidayService) Create(ctx context.Context, in CreateHolidayInput) (*HolidayView, error) {
	if in.Type != models.HolidayNational && in.Type != models.HolidayCollectiveLeave {
		return nil, apperror.Validation([]apperror.FieldError{{
			Field: "type", Message: "type harus NATIONAL atau COLLECTIVE_LEAVE",
		}})
	}
	now := s.clock.Now()
	h := &models.Holiday{
		ID:          uuid.New(),
		Date:        in.Date,
		Name:        truncateRunes(in.Name, 200),
		Description: in.Description,
		HolidayType: in.Type,
		Source:      models.HolidaySourceManual,
		IsActive:    true,
		CreatedAt:   now,
		UpdatedAt:   now,
	}

	err := s.tx.WithTx(ctx, func(ctx context.Context) error {
		if err := s.admin.Create(ctx, h); err != nil {
			if errors.Is(err, repository.ErrDuplicateDate) {
				return apperror.Conflict("HOLIDAY_DATE_EXISTS",
					"Tanggal tersebut sudah terdaftar sebagai hari libur")
			}
			return err
		}
		return s.audit.Record(ctx, AuditInput{
			ActorID:    &in.ActorID,
			Action:     models.AuditHolidayCreated,
			EntityType: "holiday",
			EntityID:   &h.ID,
			Metadata:   map[string]any{"date": in.Date.Format("2006-01-02"), "name": h.Name},
		})
	})
	if err != nil {
		return nil, err
	}
	v := s.toView(h)
	return &v, nil
}

type UpdateHolidayInput struct {
	ID           uuid.UUID
	Name         *string
	IsActive     *bool
	Type         *models.HolidayType
	OverrideNote *string
	ActorID      uuid.UUID
}

// Update menandai baris sebagai overridden bila nama/status/tipe diubah,
// sehingga sinkronisasi berikutnya tidak menimpanya (PRD 5.9).
func (s *HolidayService) Update(ctx context.Context, in UpdateHolidayInput) (*HolidayView, error) {
	current, err := s.admin.FindByID(ctx, in.ID)
	if err != nil {
		return nil, notFoundOr(err, "Hari libur tidak ditemukan")
	}

	patch := map[string]any{"updated_at": s.clock.Now()}
	changed := false

	if in.Name != nil && *in.Name != current.Name {
		patch["name"] = truncateRunes(*in.Name, 200)
		changed = true
	}
	if in.Type != nil && *in.Type != current.HolidayType {
		if *in.Type != models.HolidayNational && *in.Type != models.HolidayCollectiveLeave {
			return nil, apperror.Validation([]apperror.FieldError{{
				Field: "type", Message: "type harus NATIONAL atau COLLECTIVE_LEAVE",
			}})
		}
		patch["holiday_type"] = *in.Type
		changed = true
	}
	if in.IsActive != nil && *in.IsActive != current.IsActive {
		patch["is_active"] = *in.IsActive
		changed = true
	}

	if in.OverrideNote != nil {
		patch["override_note"] = *in.OverrideNote
	}

	if changed {
		// Baris yang diubah admin tidak boleh ditimpa sinkronisasi berikutnya.
		patch["is_overridden"] = true
		if in.OverrideNote == nil && current.OverrideNote == nil {
			patch["override_note"] = "Diubah manual oleh admin"
		}
	}

	err = s.tx.WithTx(ctx, func(ctx context.Context) error {
		updated, err := s.admin.Update(ctx, in.ID, patch)
		if err != nil {
			return err
		}
		current = updated
		return s.audit.Record(ctx, AuditInput{
			ActorID:    &in.ActorID,
			Action:     models.AuditHolidayUpdated,
			EntityType: "holiday",
			EntityID:   &in.ID,
			Metadata:   map[string]any{"changed": changed},
		})
	})
	if err != nil {
		return nil, err
	}
	v := s.toView(current)
	return &v, nil
}

func (s *HolidayService) Delete(ctx context.Context, id uuid.UUID, actorID uuid.UUID) error {
	current, err := s.admin.FindByID(ctx, id)
	if err != nil {
		return notFoundOr(err, "Hari libur tidak ditemukan")
	}
	// Hanya baris manual yang boleh dihapus permanen; baris hasil API cukup
	// dinonaktifkan agar sinkronisasi berikutnya tidak menghidupkannya lagi.
	if current.Source != models.HolidaySourceManual {
		return apperror.Unprocessable("HOLIDAY_FROM_API",
			"Hari libur hasil sinkronisasi tidak dapat dihapus. Nonaktifkan saja.")
	}

	return s.tx.WithTx(ctx, func(ctx context.Context) error {
		if err := s.admin.Delete(ctx, id); err != nil {
			return err
		}
		return s.audit.Record(ctx, AuditInput{
			ActorID:    &actorID,
			Action:     models.AuditHolidayDeleted,
			EntityType: "holiday",
			EntityID:   &id,
		})
	})
}

func (s *HolidayService) SyncLogs(ctx context.Context, year *int, limit int) ([]models.HolidaySyncLog, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	return s.admin.ListSyncLogs(ctx, year, limit)
}

type MarkYearReadyInput struct {
	Year    int
	ActorID uuid.UUID
	Note    string
}

// MarkYearReady menandai tahun siap dipakai. Diperlukan saat
// HOLIDAY_PROVIDER=none atau saat admin mengisi hari libur sepenuhnya manual,
// karena tanpa ini semua pengajuan cuti ditolak HOLIDAYS_NOT_LOADED.
//
// Menolak menandai tahun jika belum ada satu pun hari libur aktif, agar admin
// tidak menandai siap secara tidak sengaja.
func (s *HolidayService) MarkYearReady(ctx context.Context, in MarkYearReadyInput) error {
	rows, err := s.admin.ListByYears(ctx, []int{in.Year}, false)
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		return apperror.Unprocessable("HOLIDAY_YEAR_EMPTY",
			"Belum ada hari libur aktif untuk tahun tersebut. Tambahkan dulu sebelum menandai siap.")
	}

	return s.tx.WithTx(ctx, func(ctx context.Context) error {
		if err := s.reader.MarkYearReady(ctx, in.Year, &in.ActorID, in.Note); err != nil {
			return err
		}
		return s.audit.Record(ctx, AuditInput{
			ActorID:    &in.ActorID,
			Action:     models.AuditHolidayYearReady,
			EntityType: "holiday",
			Metadata:   map[string]any{"year": in.Year, "holiday_count": len(rows)},
		})
	})
}

// UnmarkYearReady membatalkan penandaan tahun siap.
func (s *HolidayService) UnmarkYearReady(ctx context.Context, year int, actorID uuid.UUID) error {
	return s.tx.WithTx(ctx, func(ctx context.Context) error {
		if err := s.reader.UnmarkYearReady(ctx, year); err != nil {
			return err
		}
		return s.audit.Record(ctx, AuditInput{
			ActorID:    &actorID,
			Action:     models.AuditHolidayYearUnready,
			EntityType: "holiday",
			Metadata:   map[string]any{"year": year},
		})
	})
}
