package services

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Ciptaaaa/Backend-ManagementInternal/holiday"
	"github.com/Ciptaaaa/Backend-ManagementInternal/models"
	"github.com/Ciptaaaa/Backend-ManagementInternal/repository"
)

// fakeProvider mencatat berapa kali dipanggil, untuk membuktikan provider
// tidak pernah dipanggil dari jalur request pengguna.
type fakeProvider struct {
	calls   int
	entries []holiday.ExternalHoliday
	err     error
}

func (f *fakeProvider) FetchYear(context.Context, int) ([]holiday.ExternalHoliday, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	return f.entries, nil
}

type fakeHolidayAdmin struct {
	rows       []models.Holiday
	logs       []models.HolidaySyncLog
	upserted   int
	countCalls int
	counts     []int
	findByID   *models.Holiday
	createErr  error
}

func (f *fakeHolidayAdmin) UpsertBatch(_ context.Context, rows []models.Holiday) (int, error) {
	if f.createErr != nil {
		return 0, f.createErr
	}
	f.rows = append(f.rows, rows...)
	f.upserted = len(rows)
	return len(rows), nil
}

func (f *fakeHolidayAdmin) ListByYears(context.Context, []int, bool) ([]models.Holiday, error) {
	return f.rows, nil
}

func (f *fakeHolidayAdmin) Create(_ context.Context, h *models.Holiday) error {
	if f.createErr != nil {
		return f.createErr
	}
	f.rows = append(f.rows, *h)
	return nil
}

func (f *fakeHolidayAdmin) Update(_ context.Context, id uuid.UUID, patch map[string]any) (*models.Holiday, error) {
	if f.findByID == nil {
		return nil, repository.ErrNotFound
	}
	return f.findByID, nil
}

func (f *fakeHolidayAdmin) Delete(context.Context, uuid.UUID) error { return nil }

func (f *fakeHolidayAdmin) FindByID(context.Context, uuid.UUID) (*models.Holiday, error) {
	if f.findByID == nil {
		return nil, repository.ErrNotFound
	}
	return f.findByID, nil
}

func (f *fakeHolidayAdmin) CreateSyncLog(_ context.Context, l *models.HolidaySyncLog) error {
	f.logs = append(f.logs, *l)
	return nil
}

func (f *fakeHolidayAdmin) ListSyncLogs(context.Context, *int, int) ([]models.HolidaySyncLog, error) {
	return f.logs, nil
}

func (f *fakeHolidayAdmin) CountWorkingDayChanges(context.Context, int) (int, error) {
	f.countCalls++
	if len(f.counts) >= f.countCalls {
		return f.counts[f.countCalls-1], nil
	}
	return 0, nil
}

type fakeHolidayReader struct{}

func (fakeHolidayReader) ListActiveByYears(context.Context, []int) ([]models.Holiday, error) {
	return nil, nil
}
func (fakeHolidayReader) LoadedYears(context.Context, []int) (map[int]bool, error) {
	return map[int]bool{}, nil
}

func (fakeHolidayReader) MarkYearReady(context.Context, int, *uuid.UUID, string) error {
	return nil
}

func (fakeHolidayReader) UnmarkYearReady(context.Context, int) error { return nil }

type fakeAuditRepoForHoliday struct{}

func (fakeAuditRepoForHoliday) Create(context.Context, *models.AuditLog) error { return nil }
func (fakeAuditRepoForHoliday) List(context.Context, repository.ListAuditFilter) ([]models.AuditLog, int64, error) {
	return nil, 0, nil
}

func newHolidaySvc(p holiday.Provider, admin repository.HolidayAdminRepository) *HolidayService {
	clock := &utilsFakeClock{now: time.Date(2026, 10, 30, 9, 0, 0, 0, jakarta)}
	return NewHolidayService(HolidayDeps{
		Admin: admin, Reader: fakeHolidayReader{},
		LeaveReqs: nil, Balances: nil, Tx: holidayFakeTx{},
		Audit: NewAuditService(fakeAuditRepoForHoliday{}, clock),
		Clock: clock, Provider: p, ProviderName: "test", Location: jakarta,
	})
}

type utilsFakeClock struct{ now time.Time }

func (f *utilsFakeClock) Now() time.Time { return f.now }

func seedEntries() []holiday.ExternalHoliday {
	return []holiday.ExternalHoliday{
		{Date: time.Date(2026, 1, 1, 0, 0, 0, 0, jakarta), Name: "Tahun Baru", Type: holiday.TypeNational},
		{Date: time.Date(2026, 2, 17, 0, 0, 0, 0, jakarta), Name: "Imlek", Type: holiday.TypeNational},
		{Date: time.Date(2026, 2, 16, 0, 0, 0, 0, jakarta), Name: "Cuti Bersama Imlek", Type: holiday.TypeCollectiveLeave},
	}
}

func TestHolidaySync_StoresAllEntriesInOneBatch(t *testing.T) {
	admin := &fakeHolidayAdmin{counts: []int{0, 3}}
	svc := newHolidaySvc(&fakeProvider{entries: seedEntries()}, admin)

	res, err := svc.Sync(context.Background(), 2026)
	require.NoError(t, err)

	assert.Equal(t, "SUCCESS", res.Status)
	assert.Equal(t, 3, res.ItemsReceived)
	assert.Equal(t, 3, res.ItemsUpserted)
	assert.True(t, res.NeedsRecalculation, "jumlah hari libur berubah 0 -> 3")
	require.Len(t, admin.logs, 1)
	assert.Equal(t, models.HolidaySyncSuccess, admin.logs[0].Status)
}

// Respons kosong TIDAK boleh menghapus data.
func TestHolidaySync_EmptyResponseKeepsData(t *testing.T) {
	admin := &fakeHolidayAdmin{}
	svc := newHolidaySvc(&fakeProvider{err: holiday.ErrEmptyResponse}, admin)

	res, err := svc.Sync(context.Background(), 2026)
	require.NoError(t, err)

	assert.Equal(t, "EMPTY", res.Status)
	assert.Equal(t, 0, res.ItemsUpserted)
	assert.Empty(t, admin.rows, "cache lokal tidak boleh disentuh")
	require.Len(t, admin.logs, 1)
	assert.Equal(t, models.HolidaySyncEmpty, admin.logs[0].Status)
}

func TestHolidaySync_ProviderErrorKeepsData(t *testing.T) {
	admin := &fakeHolidayAdmin{}
	svc := newHolidaySvc(&fakeProvider{err: errors.New("koneksi gagal")}, admin)

	res, err := svc.Sync(context.Background(), 2026)
	require.NoError(t, err)

	assert.Equal(t, "FAILED", res.Status)
	assert.Empty(t, admin.rows)
	assert.Contains(t, res.Message, "koneksi gagal")
}

func TestHolidaySync_NoRecalcNeededWhenCountUnchanged(t *testing.T) {
	admin := &fakeHolidayAdmin{counts: []int{3, 3}}
	svc := newHolidaySvc(&fakeProvider{entries: seedEntries()}, admin)

	res, err := svc.Sync(context.Background(), 2026)
	require.NoError(t, err)
	assert.False(t, res.NeedsRecalculation)
}

func TestHolidaySync_ProviderNilIsRejected(t *testing.T) {
	svc := newHolidaySvc(nil, &fakeHolidayAdmin{})

	_, err := svc.Sync(context.Background(), 2026)
	require.Error(t, err)
}

// Provider hanya boleh dipanggil sekali per Sync, bukan per baris.
func TestHolidaySync_ProviderCalledOnce(t *testing.T) {
	p := &fakeProvider{entries: seedEntries()}
	svc := newHolidaySvc(p, &fakeHolidayAdmin{counts: []int{0, 3}})

	_, err := svc.Sync(context.Background(), 2026)
	require.NoError(t, err)
	assert.Equal(t, 1, p.calls, "satu Sync = satu panggilan provider")
}

// Tipe cuti bersama dari provider harus tersimpan sebagai COLLECTIVE_LEAVE.
func TestHolidaySync_MapsCollectiveLeave(t *testing.T) {
	admin := &fakeHolidayAdmin{counts: []int{0, 3}}
	svc := newHolidaySvc(&fakeProvider{entries: seedEntries()}, admin)

	_, err := svc.Sync(context.Background(), 2026)
	require.NoError(t, err)

	var found bool
	for _, r := range admin.rows {
		if r.Name == "Cuti Bersama Imlek" {
			assert.Equal(t, models.HolidayCollectiveLeave, r.HolidayType)
			assert.Equal(t, models.HolidaySourceAPI, r.Source)
			found = true
		}
	}
	assert.True(t, found)
}

// Baris hasil API tidak boleh dihapus permanen, cukup dinonaktifkan.
func TestHolidayDelete_RejectsAPIRow(t *testing.T) {
	admin := &fakeHolidayAdmin{findByID: &models.Holiday{
		ID: uuid.New(), Source: models.HolidaySourceAPI, Name: "API",
	}}
	svc := newHolidaySvc(&fakeProvider{}, admin)

	err := svc.Delete(context.Background(), admin.findByID.ID, uuid.New())
	require.Error(t, err)
}

// holidayFakeTx menjalankan callback langsung; cukup untuk test service yang
// tidak membutuhkan rollback nyata.
type holidayFakeTx struct{}

func (holidayFakeTx) WithTx(ctx context.Context, fn func(context.Context) error) error {
	return fn(ctx)
}

// Regresi: menambah hari libur pada tanggal yang sudah ada menghasilkan 500
// karena duplicate key violation tidak dipetakan ke error bisnis.
func TestHolidayCreate_DuplicateDateMapsTo409(t *testing.T) {
	admin := &fakeHolidayAdmin{createErr: repository.ErrDuplicateDate}
	svc := newHolidaySvc(&fakeProvider{}, admin)

	_, err := svc.Create(context.Background(), CreateHolidayInput{
		Date: time.Date(2026, 1, 1, 0, 0, 0, 0, jakarta),
		Name: "Duplikat", Type: models.HolidayNational, ActorID: uuid.New(),
	})
	require.Error(t, err)
	appErr, ok := err.(interface{ Error() string })
	require.True(t, ok)
	assert.Contains(t, appErr.Error(), "HOLIDAY_DATE_EXISTS")
}
