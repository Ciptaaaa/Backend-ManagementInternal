package services

import (
	"bytes"
	"context"
	"io"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Ciptaaaa/Backend-ManagementInternal/models"
	"github.com/Ciptaaaa/Backend-ManagementInternal/repository"
	"github.com/Ciptaaaa/Backend-ManagementInternal/storage"
	"github.com/Ciptaaaa/Backend-ManagementInternal/utils/apperror"
)

type streamStorageFake struct {
	data []byte
	mime string
}

func (f streamStorageFake) Upload(context.Context, storage.UploadInput) (storage.UploadResult, error) {
	return storage.UploadResult{}, nil
}
func (f streamStorageFake) Open(context.Context, storage.FileRef) (io.ReadCloser, storage.FileMeta, error) {
	return io.NopCloser(bytes.NewReader(f.data)), storage.FileMeta{MimeType: f.mime, Size: int64(len(f.data))}, nil
}
func (f streamStorageFake) Delete(context.Context, storage.FileRef) error { return nil }

type downloadAttachRepoFake struct {
	att *models.LeaveAttachment
}

func (f downloadAttachRepoFake) Create(context.Context, *models.LeaveAttachment) error { return nil }
func (f downloadAttachRepoFake) FindActiveByRequest(context.Context, uuid.UUID) (*models.LeaveAttachment, error) {
	if f.att == nil {
		return nil, repository.ErrNotFound
	}
	return f.att, nil
}
func (f downloadAttachRepoFake) FindActiveByID(_ context.Context, leaveID, attID uuid.UUID) (*models.LeaveAttachment, error) {
	if f.att != nil && f.att.LeaveRequestID == leaveID && f.att.ID == attID {
		return f.att, nil
	}
	return nil, repository.ErrNotFound
}
func (f downloadAttachRepoFake) LockPendingForUpdate(context.Context, uuid.UUID) (bool, error) {
	return false, nil
}
func (f downloadAttachRepoFake) FetchActiveForUpdate(context.Context, uuid.UUID) (*models.LeaveAttachment, error) {
	return nil, repository.ErrNotFound
}
func (f downloadAttachRepoFake) SoftDeleteActive(context.Context, uuid.UUID, uuid.UUID, uuid.UUID) error {
	return nil
}
func (f downloadAttachRepoFake) MarkReviewed(context.Context, uuid.UUID, models.CertificateReviewStatus, string, uuid.UUID) error {
	return nil
}
func (f downloadAttachRepoFake) HasOtherActiveHash(context.Context, string, uuid.UUID) (bool, error) {
	return false, nil
}
func (f downloadAttachRepoFake) HasSameUserContinuousHash(context.Context, string, uuid.UUID, uuid.UUID, []uuid.UUID) (bool, error) {
	return false, nil
}

func TestLeaveService_DownloadCertificate(t *testing.T) {
	ownerID := uuid.New()
	otherID := uuid.New()
	adminID := uuid.New()
	leaveID := uuid.New()
	attID := uuid.New()

	svc := NewLeaveService(LeaveDeps{
		LeaveReqs: &leaveReqFake{leave: &models.LeaveRequest{ID: leaveID, UserID: ownerID}},
		Attach: downloadAttachRepoFake{att: &models.LeaveAttachment{
			ID:              attID,
			LeaveRequestID:  leaveID,
			StoragePublicID: "dev/users/1/sick-notes/2/abc",
			ResourceType:    "image",
			MimeType:        "image/png",
			SizeBytes:       4,
		}},
		Files: streamStorageFake{data: []byte("PNG!"), mime: "image/png"},
	})

	stream, err := svc.DownloadCertificate(context.Background(), ownerID, models.RoleEmployee, leaveID, attID)
	require.NoError(t, err)
	raw, _ := io.ReadAll(stream.Body)
	_ = stream.Body.Close()
	assert.Equal(t, []byte("PNG!"), raw)
	assert.Equal(t, "image/png", stream.MimeType)

	streamAdmin, err := svc.DownloadCertificate(context.Background(), adminID, models.RoleAdmin, leaveID, attID)
	require.NoError(t, err)
	_ = streamAdmin.Body.Close()

	_, err = svc.DownloadCertificate(context.Background(), otherID, models.RoleEmployee, leaveID, attID)
	var appErr *apperror.AppError
	require.ErrorAs(t, err, &appErr)
	assert.Equal(t, 404, appErr.HTTPStatus)
}

type recalcLeaveTypeRepoFake struct {
	lt *models.LeaveType
}

func (f recalcLeaveTypeRepoFake) ListActive(context.Context) ([]models.LeaveType, error) {
	return []models.LeaveType{*f.lt}, nil
}
func (f recalcLeaveTypeRepoFake) FindByID(context.Context, uuid.UUID) (*models.LeaveType, error) {
	return f.lt, nil
}

type recalcHolidayRepoFake struct {
	holidays []models.Holiday
	loaded   map[int]bool
}

func (f recalcHolidayRepoFake) ListActiveByYears(context.Context, []int) ([]models.Holiday, error) {
	return f.holidays, nil
}
func (f recalcHolidayRepoFake) LoadedYears(context.Context, []int) (map[int]bool, error) {
	return f.loaded, nil
}
func (f recalcHolidayRepoFake) MarkYearReady(context.Context, int, *uuid.UUID, string) error {
	return nil
}
func (f recalcHolidayRepoFake) UnmarkYearReady(context.Context, int) error {
	return nil
}

type recalcTxFake struct{}

func (recalcTxFake) WithTx(ctx context.Context, fn func(context.Context) error) error {
	return fn(ctx)
}

type recalcClockFake struct{ t time.Time }

func (c recalcClockFake) Now() time.Time { return c.t }

type recalcLeaveReqRepoFake struct {
	leaveReqFake
	byYear  []models.LeaveRequest
	updated map[uuid.UUID][2]int
}

func (f *recalcLeaveReqRepoFake) ListByYear(context.Context, int) ([]models.LeaveRequest, error) {
	return f.byYear, nil
}
func (f *recalcLeaveReqRepoFake) LockActiveStatus(context.Context, uuid.UUID) (models.RequestStatus, error) {
	return models.StatusApproved, nil
}
func (f *recalcLeaveReqRepoFake) UpdateRecalculatedActive(_ context.Context, id uuid.UUID, totalDays, deductedDays int, _ time.Time) error {
	if f.updated == nil {
		f.updated = make(map[uuid.UUID][2]int)
	}
	f.updated[id] = [2]int{totalDays, deductedDays}
	return nil
}

func TestLeaveService_Recalculate(t *testing.T) {
	loc, err := time.LoadLocation("Asia/Jakarta")
	require.NoError(t, err)
	quota := 12
	typeID := uuid.New()
	userID := uuid.New()
	adminID := uuid.New()

	lt := &models.LeaveType{
		ID:              typeID,
		Code:            "ANNUAL",
		AnnualQuotaDays: &quota,
		DeductPolicy:    models.DeductAlways,
	}

	reqChanged := models.LeaveRequest{
		ID:                 uuid.New(),
		UserID:             userID,
		LeaveTypeID:        typeID,
		ChargedLeaveTypeID: typeID,
		LeaveYear:          2026,
		// Senin 4 Mei - Rabu 6 Mei 2026 (3 hari kerja -> dengan 5 Mei libur jadi 2 hari).
		StartDate:    time.Date(2026, 5, 4, 0, 0, 0, 0, loc),
		EndDate:      time.Date(2026, 5, 6, 0, 0, 0, 0, loc),
		TotalDays:    3,
		DeductedDays: 3,
		Status:       models.StatusApproved,
	}
	reqUnchanged := models.LeaveRequest{
		ID:                 uuid.New(),
		UserID:             userID,
		LeaveTypeID:        typeID,
		ChargedLeaveTypeID: typeID,
		LeaveYear:          2026,
		StartDate:          time.Date(2026, 5, 11, 0, 0, 0, 0, loc),
		EndDate:            time.Date(2026, 5, 12, 0, 0, 0, 0, loc),
		TotalDays:          2,
		DeductedDays:       2,
		Status:             models.StatusPending,
	}
	reqAllHoliday := models.LeaveRequest{
		ID:                 uuid.New(),
		UserID:             userID,
		LeaveTypeID:        typeID,
		ChargedLeaveTypeID: typeID,
		LeaveYear:          2026,
		StartDate:          time.Date(2026, 5, 5, 0, 0, 0, 0, loc),
		EndDate:            time.Date(2026, 5, 5, 0, 0, 0, 0, loc),
		TotalDays:          1,
		DeductedDays:       1,
		Status:             models.StatusApproved,
	}

	repo := &recalcLeaveReqRepoFake{
		byYear: []models.LeaveRequest{reqChanged, reqUnchanged, reqAllHoliday},
	}
	svc := NewLeaveService(LeaveDeps{
		LeaveTypes: recalcLeaveTypeRepoFake{lt: lt},
		Balances:   &balanceFake{summary: repository.BalanceSummary{TotalQuota: 12}},
		LeaveReqs:  repo,
		Attach:     downloadAttachRepoFake{},
		Holidays: recalcHolidayRepoFake{
			holidays: []models.Holiday{{Date: time.Date(2026, 5, 5, 0, 0, 0, 0, loc)}},
			loaded:   map[int]bool{2026: true},
		},
		Tx:       recalcTxFake{},
		Audit:    NewAuditService(auditFakeNoop{}, recalcClockFake{t: time.Now()}),
		Clock:    recalcClockFake{t: time.Now()},
		Location: loc,
	})

	res, err := svc.Recalculate(context.Background(), RecalculateInput{
		AdminID: adminID,
		Year:    2026,
	})
	require.NoError(t, err)
	assert.Equal(t, 1, res.Updated)
	assert.Equal(t, 1, res.Unchanged)
	require.Len(t, res.Skipped, 1)
	assert.Equal(t, reqAllHoliday.ID, res.Skipped[0].LeaveRequestID)
	assert.Equal(t, "NO_WORKING_DAYS", res.Skipped[0].Reason)
	assert.Equal(t, [2]int{2, 2}, repo.updated[reqChanged.ID])
}
