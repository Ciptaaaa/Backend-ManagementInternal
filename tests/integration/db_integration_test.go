package integration_test

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func openDB(t *testing.T) *gorm.DB {
	t.Helper()

	dsn := os.Getenv("TEST_DB_URL")
	if dsn == "" {
		// Di CI, test yang skip diam-diam membuat pipeline hijau tanpa
		// benar-benar menguji constraint/trigger. TEST_DB_REQUIRED=1
		// memaksa kegagalan agar kelalaian konfigurasi terlihat.
		if os.Getenv("TEST_DB_REQUIRED") == "1" {
			t.Fatal("TEST_DB_REQUIRED=1 tetapi TEST_DB_URL tidak diset")
		}
		t.Skip("TEST_DB_URL tidak diset; integration test dilewati")
	}

	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	require.NoError(t, err, "gagal koneksi ke database test")

	sqlDB, err := db.DB()
	require.NoError(t, err)
	require.NoError(t, sqlDB.Ping())

	t.Cleanup(func() { _ = sqlDB.Close() })
	return db
}

// inTx menjalankan fn di dalam transaksi yang selalu di-rollback.
func inTx(t *testing.T, db *gorm.DB, fn func(tx *gorm.DB)) {
	t.Helper()
	tx := db.Begin()
	require.NoError(t, tx.Error)
	defer tx.Rollback()
	fn(tx)
}

// fixture menyiapkan data minimal: dua user, tipe cuti, saldo, dan hari libur.
type fixture struct {
	db       *gorm.DB
	userA    uuid.UUID
	userB    uuid.UUID
	adminID  uuid.UUID
	annualID uuid.UUID
	sickID   uuid.UUID
}

func seedFixture(t *testing.T, tx *gorm.DB) fixture {
	t.Helper()
	f := fixture{db: tx}

	f.userA = uuid.New()
	f.userB = uuid.New()
	f.adminID = uuid.New()

	for _, u := range []struct {
		id    uuid.UUID
		email string
		role  string
	}{
		{f.userA, "a-" + f.userA.String()[:8] + "@test.local", "EMPLOYEE"},
		{f.userB, "b-" + f.userB.String()[:8] + "@test.local", "EMPLOYEE"},
		{f.adminID, "admin-" + f.adminID.String()[:8] + "@test.local", "ADMIN"},
	} {
		require.NoError(t, tx.Exec(`
			INSERT INTO users (id, name, email, password_hash, role, is_active, must_change_password)
			VALUES (?, ?, ?, 'x', ?, true, false)`,
			u.id, "User", u.email, u.role).Error)
	}

	f.annualID = uuid.New()
	f.sickID = uuid.New()
	require.NoError(t, tx.Exec(`
		INSERT INTO leave_types (id, code, name, annual_quota_days, max_consec_without,
			max_consec_with, attachment_policy, deduct_policy, certificate_grace_day,
			backdate_days, min_notice_days)
		VALUES (?, 'ANNUAL-' || substr(?::text,1,8), 'Cuti Tahunan', 12, 3, NULL, 'NONE', 'ALWAYS', 0, 0, 2)`,
		f.annualID, f.annualID).Error)
	require.NoError(t, tx.Exec(`
		INSERT INTO leave_types (id, code, name, annual_quota_days, max_consec_without,
			max_consec_with, attachment_policy, deduct_policy, deduct_from_leave_type,
			certificate_grace_day, backdate_days, max_advance_days, min_notice_days)
		VALUES (?, 'SICK-' || substr(?::text,1,8), 'Sakit', NULL, 3, 7, 'OPTIONAL',
			'UNLESS_CERTIFICATE', ?, 1, 1, 0, 0)`,
		f.sickID, f.sickID, f.annualID).Error)

	// Hari libur tahun berjalan supaya validasi HOLIDAYS_NOT_LOADED tidak aktif.
	year := time.Now().Year()
	require.NoError(t, tx.Exec(`
		INSERT INTO holidays (id, date, name, holiday_type, source, is_active)
		VALUES (?, ?, 'Uji Libur', 'NATIONAL', 'MANUAL', true)`,
		uuid.New(), fmt.Sprintf("%d-01-01", year)).Error)

	return f
}

func withServiceToken(t *testing.T, tx *gorm.DB, fn func()) {
	t.Helper()
	require.NoError(t, tx.Exec(`SELECT set_config('bob.tx_token', ?, true)`, uuid.NewString()).Error)
	defer func() {
		require.NoError(t, tx.Exec(`RESET bob.tx_token`).Error)
	}()
	fn()
}

func insertLeave(t *testing.T, tx *gorm.DB, id, userID, typeID, chargedID uuid.UUID,
	start, end string, totalDays, deducted int, status string) {
	t.Helper()
	withServiceToken(t, tx, func() {
		require.NoError(t, tx.Exec(`
			INSERT INTO leave_requests (id, user_id, leave_type_id, charged_leave_type_id,
				leave_year, start_date, end_date, total_days, deducted_days, reason, status,
				cancelled_at, cancel_reason)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 'uji', ?,
				CASE WHEN ? = 'CANCELLED' THEN now() ELSE NULL END,
				CASE WHEN ? = 'CANCELLED' THEN 'ADMIN_CANCELLED' ELSE NULL END)`,
			id, userID, typeID, chargedID, time.Now().Year(), start, end, totalDays, deducted, status,
			status, status).Error)
	})
}
func TestOverlapConstraint_RejectsIntersectingActiveLeave(t *testing.T) {
	db := openDB(t)
	inTx(t, db, func(tx *gorm.DB) {
		f := seedFixture(t, tx)
		year := time.Now().Year()

		insertLeave(t, tx, uuid.New(), f.userA, f.annualID, f.annualID,
			fmt.Sprintf("%d-03-02", year), fmt.Sprintf("%d-03-04", year), 3, 3, "PENDING")

		// Rentang beririsan harus ditolak oleh EXCLUDE constraint.
		err := tx.Exec(`
			INSERT INTO leave_requests (id, user_id, leave_type_id, charged_leave_type_id,
				leave_year, start_date, end_date, total_days, deducted_days, reason, status)
			VALUES (?, ?, ?, ?, ?, ?, ?, 1, 1, 'bentrok', 'PENDING')`,
			uuid.New(), f.userA, f.annualID, f.annualID, year,
			fmt.Sprintf("%d-03-04", year), fmt.Sprintf("%d-03-05", year)).Error
		require.Error(t, err, "pengajuan beririsan harus ditolak database")
		require.Contains(t, err.Error(), "leave_requests_no_overlap")
	})
}

func TestOverlapConstraint_AllowsAfterCancel(t *testing.T) {
	db := openDB(t)
	inTx(t, db, func(tx *gorm.DB) {
		f := seedFixture(t, tx)
		year := time.Now().Year()
		start := fmt.Sprintf("%d-04-06", year)
		end := fmt.Sprintf("%d-04-08", year)

		id := uuid.New()
		insertLeave(t, tx, id, f.userA, f.annualID, f.annualID, start, end, 3, 3, "PENDING")
		require.NoError(t, tx.Exec(
			`UPDATE leave_requests SET status='CANCELLED', cancelled_at=now(),
			 cancel_reason='EMPLOYEE_CANCELLED' WHERE id = ?`, id).Error)

		// Rentang sama kini boleh dipakai lagi.
		require.NoError(t, tx.Exec(`
			INSERT INTO leave_requests (id, user_id, leave_type_id, charged_leave_type_id,
				leave_year, start_date, end_date, total_days, deducted_days, reason, status)
			VALUES (?, ?, ?, ?, ?, ?, ?, 3, 3, 'baru', 'PENDING')`,
			uuid.New(), f.userA, f.annualID, f.annualID, year, start, end).Error)
	})
}

func TestOverlapConstraint_DifferentUsersCanOverlap(t *testing.T) {
	db := openDB(t)
	inTx(t, db, func(tx *gorm.DB) {
		f := seedFixture(t, tx)
		year := time.Now().Year()

		insertLeave(t, tx, uuid.New(), f.userA, f.annualID, f.annualID,
			fmt.Sprintf("%d-05-04", year), fmt.Sprintf("%d-05-05", year), 2, 2, "PENDING")
		insertLeave(t, tx, uuid.New(), f.userB, f.annualID, f.annualID,
			fmt.Sprintf("%d-05-04", year), fmt.Sprintf("%d-05-05", year), 2, 2, "PENDING")
	})
}

func TestAttachmentTrigger_RequiresTxToken(t *testing.T) {
	db := openDB(t)
	inTx(t, db, func(tx *gorm.DB) {
		f := seedFixture(t, tx)
		year := time.Now().Year()

		reqID := uuid.New()
		insertLeave(t, tx, reqID, f.userA, f.sickID, f.annualID,
			fmt.Sprintf("%d-06-01", year), fmt.Sprintf("%d-06-01", year), 1, 1, "PENDING")

		insert := func() error {
			return tx.Exec(`
				INSERT INTO leave_attachments (id, leave_request_id, uploaded_by,
					storage_public_id, resource_type, original_name, mime_type,
					size_bytes, width, height, sha256, review_status)
				VALUES (?, ?, ?, 'x/y.png', 'image', 'a.png', 'image/png', 100, 700, 700, ?, 'PENDING_REVIEW')`,
				uuid.New(), reqID, f.userA, uuid.NewString()).Error
		}

		var isNull bool
		var val string
		require.NoError(t, tx.Raw(`SELECT current_setting('bob.tx_token', true) IS NULL AS is_null`).Scan(&isNull).Error)
		require.NoError(t, tx.Raw(`SELECT current_setting('bob.tx_token', true) AS val`).Scan(&val).Error)
		t.Logf("DEBUG isNull=%v val=%q", isNull, val)
		var inTx bool
		require.NoError(t, tx.Raw(`SELECT txid_current_if_assigned() IS NOT NULL AS in_tx`).Scan(&inTx).Error)
		t.Logf("DEBUG dalam transaksi eksplisit: %v", inTx)

		// Error trigger membatalkan seluruh transaksi PostgreSQL, jadi
		// percobaan pertama dibungkus savepoint agar transaksi bisa lanjut.
		require.NoError(t, tx.Exec(`SAVEPOINT before_insert`).Error)
		require.Error(t, insert(), "insert tanpa bob.tx_token harus ditolak trigger")
		require.NoError(t, tx.Exec(`ROLLBACK TO SAVEPOINT before_insert`).Error)

		require.NoError(t, tx.Exec(`SET LOCAL bob.tx_token = '`+uuid.NewString()+`'`).Error)
		require.NoError(t, insert(), "insert dengan token harus diterima")
	})
}

func TestDeductedDaysTrigger_BlocksInitialValueWithoutToken(t *testing.T) {
	db := openDB(t)
	inTx(t, db, func(tx *gorm.DB) {
		f := seedFixture(t, tx)
		year := time.Now().Year()

		insert := func(date string) error {
			return tx.Exec(`
				INSERT INTO leave_requests (id, user_id, leave_type_id, charged_leave_type_id,
					leave_year, start_date, end_date, total_days, deducted_days, reason, status)
				VALUES (?, ?, ?, ?, ?, ?, ?, 2, 0, 'tanpa token', 'PENDING')`,
				uuid.New(), f.userA, f.annualID, f.annualID, year, date, date).Error
		}

		require.NoError(t, tx.Exec(`SAVEPOINT before_insert`).Error)
		require.Error(t, insert(fmt.Sprintf("%d-02-02", year)),
			"INSERT dengan deducted_days tanpa token harus ditolak")
		require.NoError(t, tx.Exec(`ROLLBACK TO SAVEPOINT before_insert`).Error)

		require.NoError(t, tx.Exec(`SET LOCAL bob.tx_token = '`+uuid.NewString()+`'`).Error)
		require.NoError(t, insert(fmt.Sprintf("%d-02-05", year)),
			"INSERT dengan token harus diterima")
	})
}

func TestAttachmentTrigger_BlocksDeductedDaysWithoutToken(t *testing.T) {
	db := openDB(t)
	inTx(t, db, func(tx *gorm.DB) {
		f := seedFixture(t, tx)
		year := time.Now().Year()

		reqID := uuid.New()
		insertLeave(t, tx, reqID, f.userA, f.annualID, f.annualID,
			fmt.Sprintf("%d-07-06", year), fmt.Sprintf("%d-07-07", year), 2, 2, "PENDING")

		err := tx.Exec(`UPDATE leave_requests SET deducted_days = 0 WHERE id = ?`, reqID).Error
		require.Error(t, err, "perubahan deducted_days tanpa token harus ditolak")
		require.Contains(t, err.Error(), "deducted_days")
	})
}

func TestAttachment_OneActivePerRequest(t *testing.T) {
	db := openDB(t)
	inTx(t, db, func(tx *gorm.DB) {
		f := seedFixture(t, tx)
		year := time.Now().Year()

		reqID := uuid.New()
		insertLeave(t, tx, reqID, f.userA, f.sickID, f.annualID,
			fmt.Sprintf("%d-08-03", year), fmt.Sprintf("%d-08-03", year), 1, 0, "PENDING")

		require.NoError(t, tx.Exec(`SET LOCAL bob.tx_token = '`+uuid.NewString()+`'`).Error)

		insertAtt := func() error {
			return tx.Exec(`
				INSERT INTO leave_attachments (id, leave_request_id, uploaded_by,
					storage_public_id, resource_type, original_name, mime_type,
					size_bytes, width, height, sha256, review_status)
				VALUES (?, ?, ?, ?, 'image', 'a.png', 'image/png', 100, 700, 700, ?, 'PENDING_REVIEW')`,
				uuid.New(), reqID, f.userA, uuid.NewString(), uuid.NewString()).Error
		}

		require.NoError(t, insertAtt())
		require.Error(t, insertAtt(), "dua surat aktif pada satu pengajuan harus ditolak")
	})
}

func TestBalanceConstraint_QuotaCannotBeNegative(t *testing.T) {
	db := openDB(t)
	inTx(t, db, func(tx *gorm.DB) {
		f := seedFixture(t, tx)

		err := tx.Exec(`
			INSERT INTO leave_balances (id, user_id, leave_type_id, year, total_quota)
			VALUES (?, ?, ?, ?, -1)`,
			uuid.New(), f.userA, f.annualID, time.Now().Year()).Error
		require.Error(t, err, "total_quota negatif harus ditolak CHECK constraint")
	})
}

func TestDeductedDaysConstraint_CannotExceedTotal(t *testing.T) {
	db := openDB(t)
	inTx(t, db, func(tx *gorm.DB) {
		f := seedFixture(t, tx)

		err := tx.Exec(`
			INSERT INTO leave_requests (id, user_id, leave_type_id, charged_leave_type_id,
				leave_year, start_date, end_date, total_days, deducted_days, reason, status)
			VALUES (?, ?, ?, ?, ?, ?, ?, 2, 5, 'x', 'PENDING')`,
			uuid.New(), f.userA, f.annualID, f.annualID, time.Now().Year(),
			fmt.Sprintf("%d-09-07", time.Now().Year()), fmt.Sprintf("%d-09-08", time.Now().Year())).Error
		require.Error(t, err, "deducted_days > total_days harus ditolak")
	})
}

// Rollback: partial failure tidak boleh menyisakan data setengah jadi.
func TestTransaction_RollbackLeavesNoRows(t *testing.T) {
	db := openDB(t)
	year := time.Now().Year()

	var reqID uuid.UUID
	tx := db.Begin()
	require.NoError(t, tx.Error)
	f := seedFixture(t, tx)
	reqID = uuid.New()
	insertLeave(t, tx, reqID, f.userA, f.annualID, f.annualID,
		fmt.Sprintf("%d-10-05", year), fmt.Sprintf("%d-10-06", year), 2, 2, "PENDING")

	// Simulasi kegagalan setelah insert.
	require.NoError(t, tx.Rollback().Error)

	var count int64
	require.NoError(t, db.Raw(`SELECT COUNT(1) FROM leave_requests WHERE id = ?`, reqID).Scan(&count).Error)
	require.Equal(t, int64(0), count, "rollback harus membuang baris yang sudah diinsert")

	require.NoError(t, db.Raw(`SELECT COUNT(1) FROM users WHERE id = ?`, f.userA).Scan(&count).Error)
	require.Equal(t, int64(0), count, "rollback harus membuang user fixture")
}

// Status transition bersyarat: hanya satu update yang boleh berhasil.
func TestStatusTransition_ConditionalUpdateOnlyOnce(t *testing.T) {
	db := openDB(t)
	inTx(t, db, func(tx *gorm.DB) {
		f := seedFixture(t, tx)
		year := time.Now().Year()

		reqID := uuid.New()
		insertLeave(t, tx, reqID, f.userA, f.annualID, f.annualID,
			fmt.Sprintf("%d-11-02", year), fmt.Sprintf("%d-11-03", year), 2, 2, "PENDING")

		first := tx.Exec(`UPDATE leave_requests SET status='APPROVED', reviewed_by=?
			WHERE id = ? AND status='PENDING'`, f.adminID, reqID)
		require.NoError(t, first.Error)
		require.Equal(t, int64(1), first.RowsAffected)

		// Admin kedua mencoba approve pengajuan yang sama.
		second := tx.Exec(`UPDATE leave_requests SET status='APPROVED', reviewed_by=?
			WHERE id = ? AND status='PENDING'`, f.adminID, reqID)
		require.NoError(t, second.Error)
		require.Equal(t, int64(0), second.RowsAffected, "approve ganda tidak boleh berefek")
	})
}

// Regresi approve ganda: 8 update bersamaan dengan syarat `status='PENDING'`
// hanya boleh menghasilkan satu sukses. Yang diuji adalah jaminan kondisional
// (bukan row lock eksplisit), karena itulah yang dipakai service.
//
// Test ini sengaja tidak memakai inTx karena goroutine konkuren butuh koneksi
// terpisah, jadi pembersihan dilakukan lewat t.Cleanup agar data uji tetap
// terhapus walaupun test gagal di tengah jalan.
func TestConcurrentConditionalUpdate_OnlyOneSucceeds(t *testing.T) {
	db := openDB(t)
	ctx := context.Background()

	f := seedFixture(t, db)
	year := time.Now().Year()
	reqID := uuid.New()
	insertLeave(t, db, reqID, f.userA, f.annualID, f.annualID,
		fmt.Sprintf("%d-12-07", year), fmt.Sprintf("%d-12-08", year), 2, 2, "PENDING")

	t.Cleanup(func() {
		_ = db.Exec(`DELETE FROM leave_attachments WHERE leave_request_id = ?`, reqID).Error
		_ = db.Exec(`DELETE FROM leave_requests WHERE user_id = ?`, f.userA).Error
		_ = db.Exec(`DELETE FROM leave_balances WHERE user_id = ?`, f.userA).Error
		_ = db.Exec(`DELETE FROM holidays WHERE name = 'Uji Libur'`).Error
		_ = db.Exec(`DELETE FROM leave_types WHERE id IN (?, ?)`, f.annualID, f.sickID).Error
		_ = db.Exec(`DELETE FROM users WHERE id IN (?, ?, ?)`, f.userA, f.userB, f.adminID).Error
	})

	const workers = 8
	type result struct{ affected int64 }
	results := make(chan result, workers)

	for i := 0; i < workers; i++ {
		go func() {
			res := db.WithContext(ctx).Exec(
				`UPDATE leave_requests SET status='APPROVED' WHERE id = ? AND status='PENDING'`, reqID)
			if res.Error != nil {
				results <- result{affected: -1}
				return
			}
			results <- result{affected: res.RowsAffected}
		}()
	}

	var successes int
	for i := 0; i < workers; i++ {
		r := <-results
		require.NotEqual(t, int64(-1), r.affected, "update tidak boleh error")
		if r.affected == 1 {
			successes++
		}
	}
	require.Equal(t, 1, successes, "hanya satu update yang boleh berhasil")

	var finalStatus string
	require.NoError(t, db.Raw(`SELECT status FROM leave_requests WHERE id = ?`, reqID).Scan(&finalStatus).Error)
	require.Equal(t, "APPROVED", finalStatus, "status akhir harus APPROVED, bukan nilai lain")
}
