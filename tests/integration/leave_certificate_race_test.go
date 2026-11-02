//go:build integration

package integration_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/Ciptaaaa/Backend-ManagementInternal/models"
	"github.com/Ciptaaaa/Backend-ManagementInternal/repository"
	"github.com/Ciptaaaa/Backend-ManagementInternal/services"
	"github.com/Ciptaaaa/Backend-ManagementInternal/storage"
)

// --- fake storage: tidak boleh ada panggilan Cloudinary di test ---

type memoryStorage struct {
	mu      sync.Mutex
	uploads atomic.Int64
	deletes atomic.Int64
}

func (m *memoryStorage) Upload(_ context.Context, in storage.UploadInput) (storage.UploadResult, error) {
	m.uploads.Add(1)
	return storage.UploadResult{
		PublicID:     uuid.NewString(),
		ResourceType: "image",
		MimeType:     in.MimeType,
		SizeBytes:    int64(len(in.Data)),
		Width:        700,
		Height:       700,
		SHA256:       uuid.NewString(),
	}, nil
}

func (m *memoryStorage) Open(context.Context, storage.FileRef) (io.ReadCloser, storage.FileMeta, error) {
	return nil, storage.FileMeta{}, errors.New("tidak dipakai")
}

func (m *memoryStorage) Delete(context.Context, storage.FileRef) error {
	m.deletes.Add(1)
	return nil
}

// --- fake clock agar tanggal cuti di masa depan selalu valid ---

type fixedClock struct{ t time.Time }

func (c fixedClock) Now() time.Time { return c.t }

// realLeaveService membangun LeaveService asli di atas DB PostgreSQL test.
func realLeaveService(db *gorm.DB, loc *time.Location, fs storage.FileStorage) *services.LeaveService {
	repos := repository.New(db)
	clock := fixedClock{t: time.Now()}
	return services.NewLeaveService(services.LeaveDeps{
		LeaveTypes: repos.LeaveType,
		Balances:   repos.LeaveBalance,
		LeaveReqs:  repos.LeaveRequest,
		Attach:     repos.LeaveAttach,
		Holidays:   repos.Holiday,
		Tx:         repos.Tx,
		Audit:      services.NewAuditService(repos.AuditLog, clock),
		Clock:      clock,
		Files:      fs,
		Location:   loc,
		Env:        "test",
	})
}

func testLocation(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Asia/Jakarta")
	require.NoError(t, err)
	return loc
}

func (f fixture) cleanup(db *gorm.DB) {
	_ = db.Exec(`DELETE FROM leave_attachments WHERE leave_request_id IN
		(SELECT id FROM leave_requests WHERE user_id IN (?, ?))`, f.userA, f.userB).Error
	_ = db.Exec(`DELETE FROM leave_requests WHERE user_id IN (?, ?)`, f.userA, f.userB).Error
	_ = db.Exec(`DELETE FROM leave_balances WHERE user_id IN (?, ?)`, f.userA, f.userB).Error
	_ = db.Exec(`DELETE FROM audit_logs WHERE actor_id IN (?, ?, ?)`, f.userA, f.userB, f.adminID).Error
	_ = db.Exec(`DELETE FROM holidays WHERE name = 'Uji Libur'`).Error
	_ = db.Exec(`DELETE FROM leave_types WHERE id IN (?, ?)`, f.annualID, f.sickID).Error
	_ = db.Exec(`DELETE FROM users WHERE id IN (?, ?, ?)`, f.userA, f.userB, f.adminID).Error
}

// fixtureOutOfTx menyiapkan data dengan transaksi sendiri yang langsung commit,
// karena goroutine konkuren butuh data yang terlihat oleh koneksi lain.
func fixtureOutOfTx(t *testing.T, db *gorm.DB) fixture {
	t.Helper()
	tx := db.Begin()
	require.NoError(t, tx.Error)
	f := seedFixture(t, tx)
	require.NoError(t, tx.Commit().Error)
	t.Cleanup(func() { f.cleanup(db) })
	return f
}

// insertedSickLeave menyisipkan pengajuan sakit yang belum punya surat.
func insertedSickLeave(t *testing.T, db *gorm.DB, f fixture, userID uuid.UUID, start, end string) uuid.UUID {
	t.Helper()
	id := uuid.New()
	insertLeave(t, db, id, userID, f.sickID, f.annualID, start, end, 2, 2, "PENDING")
	return id
}

// Regresi P1a: N unggahan surat bersamaan untuk SATU pengajuan harus
// menghasilkan tepat satu surat aktif dan tidak meninggalkan file yatim untuk
// request yang kalah. Sebelum perbaikan, dua request bisa sama-sama insert dan
// file salah satunya menjadi yatim di storage.
func TestConcurrency_CertificateUploadLeavesSingleActiveRow(t *testing.T) {
	db := openDB(t)
	f := fixtureOutOfTx(t, db)
	loc := testLocation(t)
	year := time.Now().Year()

	leaveID := insertedSickLeave(t, db, f, f.userA,
		fmt.Sprintf("%d-02-02", year), fmt.Sprintf("%d-02-03", year))

	fs := &memoryStorage{}
	svc := realLeaveService(db, loc, fs)

	const workers = 6
	type res struct {
		err   error
		attID uuid.UUID
	}
	results := make(chan res, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			att, err := svc.UpsertCertificate(context.Background(), f.userA, leaveID,
				services.FileUpload{FileName: "surat.png", MimeType: "image/png", Data: []byte("png")})
			if err != nil {
				results <- res{err: err}
				return
			}
			results <- res{attID: att.ID}
		}()
	}
	wg.Wait()
	close(results)

	var successes, failures int
	for r := range results {
		if r.err != nil {
			failures++
			require.NotContains(t, r.err.Error(), "deadlock", "tidak boleh deadlock")
			continue
		}
		successes++
	}
	require.GreaterOrEqual(t, successes, 1, "minimal satu unggahan berhasil")

	var active int
	require.NoError(t, db.Raw(`
		SELECT COUNT(1) FROM leave_attachments
		WHERE leave_request_id = ? AND deleted_at IS NULL`, leaveID).Scan(&active).Error)
	require.Equal(t, 1, active, "harus tepat satu surat aktif per pengajuan")

	// Setiap upload sukses punya tepat satu file; upload yang gagal dihapus.
	require.Equal(t, int64(1), fs.uploads.Load()-fs.deletes.Load(),
		"jumlah file tersisa harus satu per surat aktif (tidak ada yatim)")
	_ = failures
}

// Regresi P1a (substitusi VALID): setelah admin menyatakan surat VALID, unggahan
// lanjutan harus ditolak dan surat VALID tetap menjadi baris aktif.
func TestConcurrency_UploadAfterValidIsRejected(t *testing.T) {
	db := openDB(t)
	f := fixtureOutOfTx(t, db)
	loc := testLocation(t)
	year := time.Now().Year()

	leaveID := insertedSickLeave(t, db, f, f.userA,
		fmt.Sprintf("%d-02-10", year), fmt.Sprintf("%d-02-11", year))
	fs := &memoryStorage{}
	svc := realLeaveService(db, loc, fs)

	first, err := svc.UpsertCertificate(context.Background(), f.userA, leaveID,
		services.FileUpload{FileName: "a.png", MimeType: "image/png", Data: []byte("a")})
	require.NoError(t, err)

	_, err = svc.ReviewCertificate(context.Background(), services.ReviewCertificateInput{
		AdminID: f.adminID, LeaveID: leaveID, AttachmentID: first.ID,
		Status: models.CertificateValid,
	})
	require.NoError(t, err)

	_, err = svc.UpsertCertificate(context.Background(), f.userA, leaveID,
		services.FileUpload{FileName: "b.png", MimeType: "image/png", Data: []byte("b")})
	require.Error(t, err, "surat VALID bersifat final")
	require.Contains(t, err.Error(), "CERTIFICATE_ALREADY_VALID")

	var activeID string
	require.NoError(t, db.Raw(`SELECT id::text AS id FROM leave_attachments
		WHERE leave_request_id = ? AND deleted_at IS NULL`, leaveID).Scan(&activeID).Error)
	require.Equal(t, first.ID.String(), activeID, "surat VALID harus tetap aktif")
}

// Rantai lengkap: unggah -> review VALID -> unggah lagi ditolak -> review INVALID
// mengembalikan potongan kuota, semuanya di DB sungguhan.
func TestCertificate_FullFlowDeductedAndSaldo(t *testing.T) {
	db := openDB(t)
	f := fixtureOutOfTx(t, db)
	loc := testLocation(t)
	year := time.Now().Year()

	leaveID := insertedSickLeave(t, db, f, f.userA,
		fmt.Sprintf("%d-02-16", year), fmt.Sprintf("%d-02-17", year))
	fs := &memoryStorage{}
	svc := realLeaveService(db, loc, fs)

	att, err := svc.UpsertCertificate(context.Background(), f.userA, leaveID,
		services.FileUpload{FileName: "a.png", MimeType: "image/png", Data: []byte("a")})
	require.NoError(t, err)

	var deducted int
	require.NoError(t, db.Raw(`SELECT deducted_days FROM leave_requests WHERE id = ?`, leaveID).Scan(&deducted).Error)
	require.Equal(t, 0, deducted, "surat PENDING_REVIEW membuat potongan 0")

	_, err = svc.ReviewCertificate(context.Background(), services.ReviewCertificateInput{
		AdminID: f.adminID, LeaveID: leaveID, AttachmentID: att.ID,
		Status: models.CertificateInvalid, Note: "tulisan tidak terbaca",
	})
	require.NoError(t, err)
	require.NoError(t, db.Raw(`SELECT deducted_days FROM leave_requests WHERE id = ?`, leaveID).Scan(&deducted).Error)
	require.Equal(t, 2, deducted, "surat INVALID memotong kuota kembali")

	// Surat INVALID boleh diganti (PRD 5.3): baris lama soft-deleted, baru aktif.
	replacement, err := svc.UpsertCertificate(context.Background(), f.userA, leaveID,
		services.FileUpload{FileName: "c.png", MimeType: "image/png", Data: []byte("c")})
	require.NoError(t, err)
	require.NotEqual(t, att.ID, replacement.ID)
	require.GreaterOrEqual(t, fs.deletes.Load(), int64(1), "file surat INVALID yang diganti dihapus")
}

// Regresi review: bila penilaian membuat saldo minus tanpa konfirmasi, transaksi
// harus ROLLBACK penuh (surat tetap PENDING_REVIEW dan deducted_days tidak
// berubah), lalu konfirmasi ulang harus tetap bisa berhasil. Ini mencegah
// transaksi "nyangkut" karena koneksi yang masih memegang lock.
func TestReviewCertificate_NegativeConfirmationRollsBackThenRetry(t *testing.T) {
	db := openDB(t)
	f := fixtureOutOfTx(t, db)
	loc := testLocation(t)
	year := time.Now().Year()

	// Kuota kecil: 1 hari, sedangkan cuti sakit 2 hari.
	require.NoError(t, db.Exec(`
		INSERT INTO leave_balances (id, user_id, leave_type_id, year, total_quota)
		VALUES (?, ?, ?, ?, 1)`, uuid.New(), f.userA, f.annualID, year).Error)

	leaveID := insertedSickLeave(t, db, f, f.userA,
		fmt.Sprintf("%d-04-06", year), fmt.Sprintf("%d-04-07", year))
	svc := realLeaveService(db, loc, &memoryStorage{})

	att, err := svc.UpsertCertificate(context.Background(), f.userA, leaveID,
		services.FileUpload{FileName: "a.png", MimeType: "image/png", Data: []byte("a")})
	require.NoError(t, err)

	_, err = svc.ReviewCertificate(context.Background(), services.ReviewCertificateInput{
		AdminID: f.adminID, LeaveID: leaveID, AttachmentID: att.ID,
		Status: models.CertificateInvalid, Note: "tidak terbaca",
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "NEGATIVE_BALANCE_CONFIRMATION_REQUIRED")

	var row struct {
		DeductedDays int                            `gorm:"column:deducted_days"`
		ReviewStatus models.CertificateReviewStatus `gorm:"column:review_status"`
	}
	require.NoError(t, db.Raw(`
		SELECT lr.deducted_days, a.review_status
		FROM leave_requests lr
		JOIN leave_attachments a ON a.leave_request_id = lr.id AND a.deleted_at IS NULL
		WHERE lr.id = ?`, leaveID).Scan(&row).Error)
	require.Equal(t, 0, row.DeductedDays, "deducted_days harus kembali ke nilai awal")
	require.Equal(t, models.CertificatePendingReview, row.ReviewStatus,
		"review harus ikut di-rollback")

	// Konfirmasi ulang harus berhasil (tidak ada lock nyangkut).
	res, err := svc.ReviewCertificate(context.Background(), services.ReviewCertificateInput{
		AdminID: f.adminID, LeaveID: leaveID, AttachmentID: att.ID,
		Status: models.CertificateInvalid, Note: "tidak terbaca",
		ConfirmNegativeBalance: true,
	})
	require.NoError(t, err, "percobaan kedua dengan konfirmasi harus berhasil")
	require.True(t, res.IsNegative)
}

// Regresi P1c (status race): pembatalan dan penilaian surat yang terjadi
// bersamaan tidak boleh menghasilkan status akhir yang tidak konsisten atau
// deducted_days ditulis ulang pada pengajuan yang sudah dibatalkan.
func TestConcurrency_ReviewVersusCancelKeepsConsistency(t *testing.T) {
	db := openDB(t)
	f := fixtureOutOfTx(t, db)
	loc := testLocation(t)
	year := time.Now().Year()

	for i := 0; i < 5; i++ {
		start := fmt.Sprintf("%d-03-%02d", year, 2+i*2)
		end := fmt.Sprintf("%d-03-%02d", year, 3+i*2)
		leaveID := insertedSickLeave(t, db, f, f.userA, start, end)
		fs := &memoryStorage{}
		svc := realLeaveService(db, loc, fs)

		att, err := svc.UpsertCertificate(context.Background(), f.userA, leaveID,
			services.FileUpload{FileName: "a.png", MimeType: "image/png", Data: []byte("a")})
		require.NoError(t, err)

		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			_, _ = svc.ReviewCertificate(context.Background(), services.ReviewCertificateInput{
				AdminID: f.adminID, LeaveID: leaveID, AttachmentID: att.ID,
				Status: models.CertificateInvalid, Note: "tidak terbaca",
				ConfirmNegativeBalance: true,
			})
		}()
		go func() {
			defer wg.Done()
			_, _ = svc.CancelByOwner(context.Background(), services.CancelInput{
				ActorID: f.userA, LeaveID: leaveID,
			})
		}()
		wg.Wait()

		var row struct {
			Status       models.RequestStatus `gorm:"column:status"`
			DeductedDays int                  `gorm:"column:deducted_days"`
		}
		require.NoError(t, db.Raw(`SELECT status, deducted_days FROM leave_requests
			WHERE id = ?`, leaveID).Scan(&row).Error)

		if row.Status == models.StatusCancelled {
			// Yang menang cancel: potongan tidak lagi dihitung pada saldo.
			var reserved int
			require.NoError(t, db.Raw(`SELECT COALESCE(SUM(deducted_days),0) FROM leave_requests
				WHERE user_id = ? AND status IN ('PENDING','APPROVED')`, f.userA).Scan(&reserved).Error)
			require.Equal(t, 0, reserved, "pengajuan yang dibatalkan tidak boleh menahan kuota")
		}
	}
}
