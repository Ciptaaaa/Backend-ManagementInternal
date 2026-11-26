package services

import (
	"context"
	"errors"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Ciptaaaa/Backend-ManagementInternal/models"
	"github.com/Ciptaaaa/Backend-ManagementInternal/repository"
	"github.com/Ciptaaaa/Backend-ManagementInternal/storage"
)

// attachFake meniru perilaku baris surat aktif: penguncian per pengajuan,
// pembacaan terbaru setelah kunci, dan surat VALID yang bersifat final.
type attachFake struct {
	mu        sync.Mutex
	active    *models.LeaveAttachment
	lockCalls int
}

func (f *attachFake) Create(_ context.Context, a *models.LeaveAttachment) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.active != nil {
		// Unique index surat aktif: dua baris aktif tidak mungkin ada.
		return repository.ErrDuplicateActive
	}
	cp := *a
	f.active = &cp
	return nil
}

func (f *attachFake) FindActiveByRequest(context.Context, uuid.UUID) (*models.LeaveAttachment, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.active == nil {
		return nil, repository.ErrNotFound
	}
	cp := *f.active
	return &cp, nil
}

func (f *attachFake) FindActiveByID(_ context.Context, _, id uuid.UUID) (*models.LeaveAttachment, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.active == nil || f.active.ID != id {
		return nil, repository.ErrNotFound
	}
	cp := *f.active
	return &cp, nil
}

func (f *attachFake) LockPendingForUpdate(context.Context, uuid.UUID) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lockCalls++
	return f.active != nil &&
		f.active.ReviewStatus == models.CertificatePendingReview, nil
}

func (f *attachFake) FetchActiveForUpdate(context.Context, uuid.UUID) (*models.LeaveAttachment, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.active == nil {
		return nil, repository.ErrNotFound
	}
	cp := *f.active
	return &cp, nil
}

func (f *attachFake) SoftDeleteActive(_ context.Context, id, _, _ uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.active == nil || f.active.ID != id {
		return repository.ErrNotFound
	}
	f.active = nil
	return nil
}

func (f *attachFake) MarkReviewed(_ context.Context, id uuid.UUID, status models.CertificateReviewStatus, note string, reviewer uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.active == nil || f.active.ID != id || f.active.ReviewStatus != models.CertificatePendingReview {
		return repository.ErrCertificateReviewed
	}
	f.active.ReviewStatus = status
	f.active.ReviewNote = &note
	f.active.ReviewedBy = &reviewer
	return nil
}

func (f *attachFake) HasOtherActiveHash(context.Context, string, uuid.UUID) (bool, error) {
	return false, nil
}

func (f *attachFake) HasSameUserContinuousHash(context.Context, string, uuid.UUID, uuid.UUID, []uuid.UUID) (bool, error) {
	return false, nil
}

// setActive mengisi surat aktif tanpa lewat Create (untuk kondisi awal test).
func (f *attachFake) setActive(a *models.LeaveAttachment) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.active = a
}

func (f *attachFake) snapshotID() uuid.UUID {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.active.ID
}

func (f *attachFake) status() models.CertificateReviewStatus {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.active.ReviewStatus
}

// storageFake mencatat file yang diupload dan dihapus agar test bisa
// memastikan tidak ada file yatim.
type storageFake struct {
	mu      sync.Mutex
	uploads []string
	deletes []string
	// onUpload dipanggil setelah upload "selesai", meniru request lain yang
	// menyelesaikan aksinya selama upload berlangsung (jendela race).
	onUpload func()
}

func (s *storageFake) Upload(_ context.Context, in storage.UploadInput) (storage.UploadResult, error) {
	s.mu.Lock()
	id := uuid.NewString()
	s.uploads = append(s.uploads, id)
	s.mu.Unlock()
	if s.onUpload != nil {
		s.onUpload()
	}
	return storage.UploadResult{
		PublicID: id, ResourceType: "image", MimeType: in.MimeType,
		SizeBytes: int64(len(in.Data)), Width: 700, Height: 700,
		SHA256: uuid.NewString(),
	}, nil
}

func (s *storageFake) Open(context.Context, storage.FileRef) (io.ReadCloser, storage.FileMeta, error) {
	return nil, storage.FileMeta{}, errors.New("tidak dipakai")
}

func (s *storageFake) Delete(_ context.Context, ref storage.FileRef) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.deletes = append(s.deletes, ref.PublicID)
	return nil
}

func (s *storageFake) uploadedCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.uploads)
}

func (s *storageFake) deletedCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.deletes)
}

// newCertificateSvc menyiapkan service dengan fake surat + storage.
func newCertificateSvc(t *testing.T, lr *models.LeaveRequest) (*LeaveService, *attachFake, *storageFake) {
	t.Helper()
	attach := &attachFake{}
	files := &storageFake{}
	reqs := &leaveReqFake{leave: lr}
	types := &fakeLeaveTypeRepo{types: []models.LeaveType{{
		ID: lr.LeaveTypeID, Code: "SICK",
		AttachmentPolicy: models.AttachmentOptional,
		DeductPolicy:     models.DeductUnlessCertificate,
	}}}
	clock := &utilsFakeClock{now: time.Date(2026, 10, 30, 9, 0, 0, 0, jakarta)}
	svc := NewLeaveService(LeaveDeps{
		LeaveTypes: types,
		LeaveReqs:  reqs,
		Balances:   &balanceFake{summary: repository.BalanceSummary{TotalQuota: 12}},
		Attach:     attach,
		Tx:         holidayFakeTx{},
		Audit:      NewAuditService(auditFakeNoop{}, clock),
		Clock:      clock,
		Files:      files,
		Location:   jakarta,
		Env:        "test",
	})
	return svc, attach, files
}

func sickLeave(owner uuid.UUID) *models.LeaveRequest {
	return &models.LeaveRequest{
		ID: uuid.New(), UserID: owner,
		LeaveTypeID: uuid.New(), ChargedLeaveTypeID: uuid.New(),
		LeaveYear: 2026, TotalDays: 3, DeductedDays: 3,
		Status:    models.StatusPending,
		StartDate: d(2026, 11, 9), EndDate: d(2026, 11, 11),
	}
}

func testFile() FileUpload {
	return FileUpload{FileName: "surat.png", MimeType: "image/png", Data: []byte("png")}
}

// Regresi P1: penggantian surat yang sudah VALID harus ditolak. Dulu cek ini
// berada di luar transaksi sehingga bisa dilewati upload bersamaan.
func TestUpsertCertificate_RejectsReplacementOfValidCertificate(t *testing.T) {
	owner := uuid.New()
	lr := sickLeave(owner)
	svc, attach, files := newCertificateSvc(t, lr)
	attach.setActive(&models.LeaveAttachment{
		ID: uuid.New(), LeaveRequestID: lr.ID, UploadedBy: owner,
		StoragePublicID: uuid.NewString(), ReviewStatus: models.CertificateValid,
	})
	before := files.uploadedCount()

	_, err := svc.UpsertCertificate(context.Background(), owner, lr.ID, testFile())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "CERTIFICATE_ALREADY_VALID")
	assert.Equal(t, before, files.uploadedCount(), "file tidak boleh diupload bila surat final")
}

// Regresi P1: bila request lain sudah mengganti surat di tengah transaksi,
// upload kita harus ditolak DAN file baru dihapus kembali (tidak yatim).
func TestUpsertCertificate_ConcurrentReplacementLeavesNoOrphanFile(t *testing.T) {
	owner := uuid.New()
	lr := sickLeave(owner)
	svc, attach, files := newCertificateSvc(t, lr)
	existing := &models.LeaveAttachment{
		ID: uuid.New(), LeaveRequestID: lr.ID, UploadedBy: owner,
		StoragePublicID: uuid.NewString(), ReviewStatus: models.CertificatePendingReview,
	}
	attach.setActive(existing)
	files.onUpload = func() {
		// Request lain mengganti surat tepat setelah pengecekan awal, sehingga
		// baris yang kita baca di luar transaksi sudah tidak berlaku.
		attach.setActive(&models.LeaveAttachment{
			ID: uuid.New(), LeaveRequestID: lr.ID, UploadedBy: owner,
			StoragePublicID: uuid.NewString(), ReviewStatus: models.CertificateValid,
		})
	}

	_, err := svc.UpsertCertificate(context.Background(), owner, lr.ID, testFile())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "CERTIFICATE_ALREADY_VALID")
	assert.Equal(t, 1, files.uploadedCount(), "hanya satu upload (sebelum transaksi)")
	assert.Equal(t, 1, files.deletedCount(), "file yatim harus dihapus")
}

func TestUpsertCertificate_FirstUploadSetsDeductedToZero(t *testing.T) {
	owner := uuid.New()
	lr := sickLeave(owner)
	svc, _, _ := newCertificateSvc(t, lr)
	reqs := svc.leaveReqs.(*leaveReqFake)

	got, err := svc.UpsertCertificate(context.Background(), owner, lr.ID, testFile())
	require.NoError(t, err)
	assert.NotEqual(t, uuid.Nil, got.ID)
	assert.Equal(t, 0, reqs.deductedActive, "surat PENDING_REVIEW membuat potongan 0")
	assert.True(t, reqs.deductedSet)
}

func TestUpsertCertificate_RejectsWhenLeaveClosedConcurrently(t *testing.T) {
	owner := uuid.New()
	lr := sickLeave(owner)
	svc, _, files := newCertificateSvc(t, lr)
	reqs := svc.leaveReqs.(*leaveReqFake)
	reqs.beforeLockStatus = func(context.Context) {
		lr.Status = models.StatusCancelled
	}

	_, err := svc.UpsertCertificate(context.Background(), owner, lr.ID, testFile())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "INVALID_STATUS_TRANSITION")
	assert.Equal(t, 1, files.deletedCount(), "file harus dihapus bila pengajuan batal")
}

func TestUpsertCertificate_RejectsNonOwner(t *testing.T) {
	owner := uuid.New()
	lr := sickLeave(owner)
	svc, _, _ := newCertificateSvc(t, lr)

	_, err := svc.UpsertCertificate(context.Background(), uuid.New(), lr.ID, testFile())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "NOT_FOUND")
}

// Pemisahan tugas: admin tidak boleh menilai surat pengajuannya sendiri.
func TestReviewCertificate_RejectsOwnRequest(t *testing.T) {
	owner := uuid.New()
	lr := sickLeave(owner)
	svc, attach, _ := newCertificateSvc(t, lr)
	attach.setActive(&models.LeaveAttachment{
		ID: uuid.New(), LeaveRequestID: lr.ID, UploadedBy: owner,
		StoragePublicID: uuid.NewString(), ReviewStatus: models.CertificatePendingReview,
	})

	_, err := svc.ReviewCertificate(context.Background(), ReviewCertificateInput{
		AdminID: owner, LeaveID: lr.ID, AttachmentID: attach.snapshotID(),
		Status: models.CertificateInvalid, Note: "tidak terbaca",
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "FORBIDDEN")
}

func TestReviewCertificate_InvalidRestoresDeduction(t *testing.T) {
	owner := uuid.New()
	lr := sickLeave(owner)
	svc, attach, _ := newCertificateSvc(t, lr)
	attach.setActive(&models.LeaveAttachment{
		ID: uuid.New(), LeaveRequestID: lr.ID, UploadedBy: owner,
		StoragePublicID: uuid.NewString(), ReviewStatus: models.CertificatePendingReview,
	})
	reqs := svc.leaveReqs.(*leaveReqFake)

	_, err := svc.ReviewCertificate(context.Background(), ReviewCertificateInput{
		AdminID: uuid.New(), LeaveID: lr.ID, AttachmentID: attach.snapshotID(),
		Status: models.CertificateInvalid, Note: "tidak terbaca",
	})
	require.NoError(t, err)
	assert.Equal(t, lr.TotalDays, reqs.deductedActive, "INVALID memotong kuota kembali")
	assert.Equal(t, models.CertificateInvalid, attach.status())
}

func TestReviewCertificate_RejectsStaleCertificate(t *testing.T) {
	owner := uuid.New()
	lr := sickLeave(owner)
	svc, attach, _ := newCertificateSvc(t, lr)
	attach.setActive(&models.LeaveAttachment{
		ID: uuid.New(), LeaveRequestID: lr.ID, UploadedBy: owner,
		StoragePublicID: uuid.NewString(), ReviewStatus: models.CertificatePendingReview,
	})

	_, err := svc.ReviewCertificate(context.Background(), ReviewCertificateInput{
		AdminID: uuid.New(), LeaveID: lr.ID, AttachmentID: uuid.New(),
		Status: models.CertificateValid,
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "CERTIFICATE_REPLACED_CONCURRENTLY")
}
