package services

import (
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

type reimbCatFake struct {
	cat *models.ReimbursementCategory
}

func (f reimbCatFake) ListActive(context.Context) ([]models.ReimbursementCategory, error) {
	return []models.ReimbursementCategory{*f.cat}, nil
}
func (f reimbCatFake) ListAll(context.Context) ([]models.ReimbursementCategory, error) {
	return []models.ReimbursementCategory{*f.cat}, nil
}
func (f reimbCatFake) FindByID(context.Context, uuid.UUID) (*models.ReimbursementCategory, error) {
	if f.cat == nil {
		return nil, repository.ErrNotFound
	}
	return f.cat, nil
}
func (f reimbCatFake) FindByCode(context.Context, string) (*models.ReimbursementCategory, error) {
	return nil, repository.ErrNotFound
}
func (f reimbCatFake) Create(context.Context, *models.ReimbursementCategory) error { return nil }
func (f reimbCatFake) Update(context.Context, *models.ReimbursementCategory) error { return nil }

type reimbRepoFake struct {
	item        *models.Reimbursement
	updateAllow bool
}

func (f *reimbRepoFake) Create(_ context.Context, r *models.Reimbursement) error {
	f.item = r
	return nil
}
func (f *reimbRepoFake) FindByID(context.Context, uuid.UUID) (*models.Reimbursement, error) {
	if f.item == nil {
		return nil, repository.ErrNotFound
	}
	return f.item, nil
}
func (f *reimbRepoFake) ListByUser(context.Context, repository.ListReimbursementFilter) ([]models.Reimbursement, int64, error) {
	return nil, 0, nil
}
func (f *reimbRepoFake) ListAll(context.Context, repository.ListReimbursementFilter) ([]models.Reimbursement, int64, error) {
	return nil, 0, nil
}
func (f *reimbRepoFake) UpdateStatus(_ context.Context, _ uuid.UUID, from []models.ReimbursementStatus, patch map[string]any) (bool, error) {
	if !f.updateAllow || f.item == nil {
		return false, nil
	}
	matched := false
	for _, s := range from {
		if f.item.Status == s {
			matched = true
			break
		}
	}
	if !matched {
		return false, nil
	}
	if st, ok := patch["status"].(models.ReimbursementStatus); ok {
		f.item.Status = st
	}
	if amt, ok := patch["approved_amount"].(int64); ok {
		f.item.ApprovedAmount = &amt
	}
	return true, nil
}
func (f *reimbRepoFake) CancelPendingByUser(context.Context, uuid.UUID, models.CancelReason, time.Time) (int64, error) {
	return 0, nil
}

type reimbAttachFake struct {
	dup bool
}

func (f reimbAttachFake) CreateBatch(context.Context, []models.ReimbursementAttachment) error {
	return nil
}
func (f reimbAttachFake) ListByReimbursement(context.Context, uuid.UUID) ([]models.ReimbursementAttachment, error) {
	return nil, nil
}
func (f reimbAttachFake) FindByID(context.Context, uuid.UUID, uuid.UUID) (*models.ReimbursementAttachment, error) {
	return nil, repository.ErrNotFound
}
func (f reimbAttachFake) HasOtherActiveHashes(context.Context, []string, uuid.UUID) (bool, error) {
	return f.dup, nil
}

type reimbUploadStorageFake struct{}

func (reimbUploadStorageFake) Upload(context.Context, storage.UploadInput) (storage.UploadResult, error) {
	return storage.UploadResult{
		PublicID:     "dev/users/1/reimbursements/2/file",
		ResourceType: "image",
		SizeBytes:    100,
		Width:        800,
		Height:       800,
		SHA256:       "abc123",
		MimeType:     "image/png",
	}, nil
}
func (reimbUploadStorageFake) Open(context.Context, storage.FileRef) (io.ReadCloser, storage.FileMeta, error) {
	return nil, storage.FileMeta{}, nil
}
func (reimbUploadStorageFake) Delete(context.Context, storage.FileRef) error { return nil }

func TestReimbursementService_SubmitAndLimits(t *testing.T) {
	loc, _ := time.LoadLocation("Asia/Jakarta")
	now := time.Date(2026, 6, 10, 10, 0, 0, 0, loc)
	maxAmt := int64(500000)
	catID := uuid.New()
	userID := uuid.New()

	svc := NewReimbursementService(ReimbursementDeps{
		Cats:   reimbCatFake{cat: &models.ReimbursementCategory{ID: catID, Code: "TRANSPORT", MaxAmount: &maxAmt, IsActive: true}},
		Reimbs: &reimbRepoFake{updateAllow: true},
		Attach: reimbAttachFake{dup: true},
		Tx:     recalcTxFake{},
		Audit:  NewAuditService(auditFakeNoop{}, recalcClockFake{t: now}),
		Clock:  recalcClockFake{t: now},
		Files:  reimbUploadStorageFake{},
		Loc:    loc,
		Env:    "development",
	})

	file := FileUpload{FileName: "struk.png", MimeType: "image/png", Data: []byte("img")}

	// Melebihi batas kategori -> AMOUNT_EXCEEDS_CATEGORY_LIMIT (422)
	_, _, err := svc.Submit(context.Background(), SubmitReimbursementInput{
		UserID:      userID,
		CategoryID:  catID,
		Title:       "Grab Bandara",
		Amount:      600000,
		ExpenseDate: now,
		Files:       []FileUpload{file},
	})
	var appErr *apperror.AppError
	require.ErrorAs(t, err, &appErr)
	assert.Equal(t, "AMOUNT_EXCEEDS_CATEGORY_LIMIT", appErr.Code)

	// Sukses + duplicate_suspected = true
	item, atts, err := svc.Submit(context.Background(), SubmitReimbursementInput{
		UserID:      userID,
		CategoryID:  catID,
		Title:       "Grab Kantor",
		Amount:      150000,
		ExpenseDate: now,
		Files:       []FileUpload{file},
	})
	require.NoError(t, err)
	assert.True(t, item.DuplicateSuspected)
	assert.Len(t, atts, 1)
	assert.Equal(t, models.ReimbStatusPending, item.Status)
}

func TestReimbursementService_PartialApproveAndMarkPaid(t *testing.T) {
	loc, _ := time.LoadLocation("Asia/Jakarta")
	reviewedAt := time.Date(2026, 6, 10, 9, 0, 0, 0, loc)
	now := time.Date(2026, 6, 10, 12, 0, 0, 0, loc)
	ownerID := uuid.New()
	adminID := uuid.New()
	reimbID := uuid.New()

	repo := &reimbRepoFake{
		updateAllow: true,
		item: &models.Reimbursement{
			ID:     reimbID,
			UserID: ownerID,
			Amount: 300000,
			Status: models.ReimbStatusPending,
		},
	}
	svc := NewReimbursementService(ReimbursementDeps{
		Reimbs: repo,
		Tx:     recalcTxFake{},
		Audit:  NewAuditService(auditFakeNoop{}, recalcClockFake{t: now}),
		Clock:  recalcClockFake{t: now},
		Loc:    loc,
	})

	// Approve sebagian tanpa note -> REVIEW_NOTE_REQUIRED
	partial := int64(200000)
	_, err := svc.Approve(context.Background(), ApproveReimbursementInput{
		AdminID:        adminID,
		ID:             reimbID,
		ApprovedAmount: &partial,
	})
	var appErr *apperror.AppError
	require.ErrorAs(t, err, &appErr)
	assert.Equal(t, "REVIEW_NOTE_REQUIRED", appErr.Code)

	// Approve sebagian dengan note -> sukses
	res, err := svc.Approve(context.Background(), ApproveReimbursementInput{
		AdminID:        adminID,
		ID:             reimbID,
		ApprovedAmount: &partial,
		Note:           "Tanpa struk parkir",
	})
	require.NoError(t, err)
	assert.Equal(t, models.ReimbStatusApproved, res.Status)
	require.NotNil(t, res.ApprovedAmount)
	assert.Equal(t, partial, *res.ApprovedAmount)

	// MarkPaid sebelum reviewed_at -> PAID_AT_INVALID
	repo.item.ReviewedAt = &reviewedAt
	tooEarly := reviewedAt.Add(-time.Hour)
	_, err = svc.MarkPaid(context.Background(), MarkPaidInput{
		AdminID: adminID,
		ID:      reimbID,
		PaidAt:  &tooEarly,
	})
	require.ErrorAs(t, err, &appErr)
	assert.Equal(t, "PAID_AT_INVALID", appErr.Code)

	// MarkPaid valid -> PAID
	validPaid := now.Add(-time.Minute)
	res, err = svc.MarkPaid(context.Background(), MarkPaidInput{
		AdminID: adminID,
		ID:      reimbID,
		PaidAt:  &validPaid,
	})
	require.NoError(t, err)
	assert.Equal(t, models.ReimbStatusPaid, res.Status)
}
