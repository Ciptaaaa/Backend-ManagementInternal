package repository

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/Ciptaaaa/Backend-ManagementInternal/models"
)

var (
	ErrOverlap          = errors.New("leave overlap")
	ErrLeaveTypeMissing = errors.New("leave type not configured")
	// ErrInvalidStatus = baris berubah status/terhapus di tengah transaksi.
	// Dipakai update bersyarat agar perubahan ditolak, bukan diam-diam menimpa.
	ErrInvalidStatus = errors.New("leave request status changed")
)

type LeaveTypeRepository interface {
	ListActive(ctx context.Context) ([]models.LeaveType, error)
	FindByID(ctx context.Context, id uuid.UUID) (*models.LeaveType, error)
}

type leaveTypeRepository struct{ db *gorm.DB }

func (r *leaveTypeRepository) ListActive(ctx context.Context) ([]models.LeaveType, error) {
	var out []models.LeaveType
	if err := TxFrom(ctx, r.db).Where("is_active = ?", true).Order("code").Find(&out).Error; err != nil {
		return nil, fmt.Errorf("list leave types: %w", err)
	}
	return out, nil
}

func (r *leaveTypeRepository) FindByID(ctx context.Context, id uuid.UUID) (*models.LeaveType, error) {
	var lt models.LeaveType
	err := TxFrom(ctx, r.db).Where("id = ? AND is_active = ?", id, true).First(&lt).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("find leave type %s: %w", id, err)
	}
	return &lt, nil
}

type BalanceSummary struct {
	TotalQuota      int
	ApprovedUsed    int
	PendingReserved int
}

func (s BalanceSummary) Remaining() int {
	return s.TotalQuota - s.ApprovedUsed - s.PendingReserved
}

type LeaveBalanceRepository interface {
	// LockForUpdate memastikan baris ada lalu mengunci. Wajib dipanggil di awal
	// setiap transaction yang bisa mengubah saldo.
	LockForUpdate(ctx context.Context, userID, leaveTypeID uuid.UUID, year int) (*models.LeaveBalance, error)
	Summary(ctx context.Context, userID, leaveTypeID uuid.UUID, year int) (BalanceSummary, error)
	SetQuota(ctx context.Context, id uuid.UUID, quota int) error
}

type leaveBalanceRepository struct{ db *gorm.DB }

func (r *leaveBalanceRepository) LockForUpdate(ctx context.Context, userID, leaveTypeID uuid.UUID, year int) (*models.LeaveBalance, error) {
	db := TxFrom(ctx, r.db)

	var quota int
	err := db.Raw(`SELECT COALESCE(annual_quota_days, 0) FROM leave_types WHERE id = ?`, leaveTypeID).
		Scan(&quota).Error
	if err != nil {
		return nil, fmt.Errorf("read quota default: %w", err)
	}
	if quota <= 0 {
		return nil, ErrLeaveTypeMissing
	}

	// ON CONFLICT DO NOTHING lalu FOR UPDATE: dua submit bersamaan milik user
	// yang belum punya baris saldo tidak boleh gagal unique violation.
	err = db.Exec(`
		INSERT INTO leave_balances (id, user_id, leave_type_id, year, total_quota, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, now(), now())
		ON CONFLICT (user_id, leave_type_id, year) DO NOTHING`,
		uuid.New(), userID, leaveTypeID, year, quota).Error
	if err != nil {
		return nil, fmt.Errorf("ensure leave balance: %w", err)
	}

	var bal models.LeaveBalance
	err = db.Raw(`
		SELECT id, user_id, leave_type_id, year, total_quota, created_at, updated_at
		FROM leave_balances
		WHERE user_id = ? AND leave_type_id = ? AND year = ?
		FOR UPDATE`, userID, leaveTypeID, year).Scan(&bal).Error
	if err != nil {
		return nil, fmt.Errorf("lock leave balance: %w", err)
	}
	return &bal, nil
}

// Summary menghitung saldo. Kuota diambil dari baris leave_balances bila ada;
// bila belum ada (karyawan baru), dipakai annual_quota_days dari leave_types
// agar saldo tidak tampil 0 sebelum pengajuan pertama (PRD 5.2).
func (r *leaveBalanceRepository) Summary(ctx context.Context, userID, leaveTypeID uuid.UUID, year int) (BalanceSummary, error) {
	db := TxFrom(ctx, r.db)

	var s BalanceSummary
	err := db.Raw(`
		SELECT
			COALESCE(
				(SELECT total_quota FROM leave_balances
				  WHERE user_id = ? AND leave_type_id = ? AND year = ?),
				(SELECT annual_quota_days FROM leave_types WHERE id = ?),
				0
			) AS total_quota,
			COALESCE(SUM(CASE WHEN lr.status = 'APPROVED' THEN lr.deducted_days END), 0) AS approved_used,
			COALESCE(SUM(CASE WHEN lr.status = 'PENDING'  THEN lr.deducted_days END), 0) AS pending_reserved
		FROM leave_requests lr
		WHERE lr.user_id = ? AND lr.charged_leave_type_id = ? AND lr.leave_year = ?`,
		userID, leaveTypeID, year, leaveTypeID, userID, leaveTypeID, year).Scan(&s).Error
	if err != nil {
		return BalanceSummary{}, fmt.Errorf("leave balance summary: %w", err)
	}
	return s, nil
}

func (r *leaveBalanceRepository) SetQuota(ctx context.Context, id uuid.UUID, quota int) error {
	res := TxFrom(ctx, r.db).Model(&models.LeaveBalance{}).
		Where("id = ?", id).
		Update("total_quota", quota)
	if res.Error != nil {
		return fmt.Errorf("set quota: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

type LeaveRequestRepository interface {
	Create(ctx context.Context, lr *models.LeaveRequest) error
	FindByID(ctx context.Context, id uuid.UUID) (*models.LeaveRequest, error)
	FindActiveByUser(ctx context.Context, userID uuid.UUID) ([]models.LeaveRequest, error)
	UpdateStatus(ctx context.Context, id uuid.UUID, from models.RequestStatus, patch map[string]any) (bool, error)
	UpdateDeducted(ctx context.Context, id uuid.UUID, deducted int) error
	// UpdateDeductedActive hanya menulis bila pengajuan masih PENDING/APPROVED.
	UpdateDeductedActive(ctx context.Context, id uuid.UUID, deducted int, now time.Time) error
	// LockActiveStatus memastikan pengajuan masih aktif dan transaksi ini
	// memegang barisnya, sehingga pembatalan bersamaan tidak menghasilkan
	// penulisan status akhir yang salah.
	LockActiveStatus(ctx context.Context, id uuid.UUID) (models.RequestStatus, error)
	ListByUser(ctx context.Context, f ListLeaveFilter) ([]models.LeaveRequest, int64, error)
	ListAll(ctx context.Context, f ListLeaveFilter) ([]models.LeaveRequest, int64, error)
	ListByYear(ctx context.Context, year int) ([]models.LeaveRequest, error)
	CancelPendingByUser(ctx context.Context, userID uuid.UUID, reason models.CancelReason, now time.Time) (int64, error)
	MarkDuplicate(ctx context.Context, id uuid.UUID) error
	// ListOverlapping mengambil cuti aktif rekan lain pada rentang beririsan.
	// UserName hanya dipakai untuk tampilan admin.
	ListOverlapping(ctx context.Context, excludeUserID uuid.UUID, start, end time.Time) ([]OverlappingLeave, error)
	// SetTxToken menandai transaction sebagai pemanggil sah sehingga trigger
	// bob.tx_token mengizinkan penulisan deducted_days dan leave_attachments.
	SetTxToken(ctx context.Context) error
}

type OverlappingLeave struct {
	UserID   uuid.UUID
	UserName string
}

func (r *leaveRequestRepository) ListOverlapping(ctx context.Context, excludeUserID uuid.UUID, start, end time.Time) ([]OverlappingLeave, error) {
	var out []OverlappingLeave
	err := TxFrom(ctx, r.db).Raw(`
		SELECT DISTINCT lr.user_id, u.name AS user_name
		FROM leave_requests lr
		JOIN users u ON u.id = lr.user_id
		WHERE lr.user_id <> ?
		  AND lr.status IN ('PENDING', 'APPROVED')
		  AND daterange(lr.start_date, lr.end_date, '[]') && daterange(?, ?, '[]')
		ORDER BY u.name`, excludeUserID, start, end).Scan(&out).Error
	if err != nil {
		return nil, fmt.Errorf("list overlapping leaves: %w", err)
	}
	return out, nil
}

func (r *leaveRequestRepository) MarkDuplicate(ctx context.Context, id uuid.UUID) error {
	res := TxFrom(ctx, r.db).Model(&models.LeaveRequest{}).
		Where("id = ?", id).
		Update("duplicate_suspected", true)
	if res.Error != nil {
		return fmt.Errorf("mark duplicate: %w", res.Error)
	}
	return nil
}

func (r *leaveRequestRepository) SetTxToken(ctx context.Context) error {
	// SET LOCAL tidak menerima bind parameter ($1), jadi nilainya disisipkan
	// sebagai literal. Nilai adalah UUID yang dibuat sendiri, bukan input user.
	token := uuid.NewString()
	if err := TxFrom(ctx, r.db).Exec(`SET LOCAL bob.tx_token = '` + token + `'`).Error; err != nil {
		return fmt.Errorf("set tx token: %w", err)
	}
	return nil
}

func (r *leaveRequestRepository) CancelPendingByUser(ctx context.Context, userID uuid.UUID, reason models.CancelReason, now time.Time) (int64, error) {
	res := TxFrom(ctx, r.db).Model(&models.LeaveRequest{}).
		Where("user_id = ? AND status = ?", userID, models.StatusPending).
		Updates(map[string]any{
			"status":        models.StatusCancelled,
			"cancelled_at":  now,
			"cancel_reason": reason,
			"updated_at":    now,
		})
	if res.Error != nil {
		return 0, fmt.Errorf("cancel pending leaves: %w", res.Error)
	}
	return res.RowsAffected, nil
}

type ListLeaveFilter struct {
	UserID      *uuid.UUID
	Status      *models.RequestStatus
	StartFrom   *time.Time
	StartTo     *time.Time
	Duplicate   *bool
	CertPending bool
	Page        int
	Limit       int
}

type leaveRequestRepository struct{ db *gorm.DB }

func (r *leaveRequestRepository) Create(ctx context.Context, lr *models.LeaveRequest) error {
	if err := TxFrom(ctx, r.db).Create(lr).Error; err != nil {
		// Pesan constraint EXCLUDE PostgreSQL; dipetakan di service.
		if isOverlapError(err) {
			return ErrOverlap
		}
		return fmt.Errorf("create leave request: %w", err)
	}
	return nil
}

func (r *leaveRequestRepository) FindByID(ctx context.Context, id uuid.UUID) (*models.LeaveRequest, error) {
	var lr models.LeaveRequest
	err := TxFrom(ctx, r.db).Where("id = ?", id).First(&lr).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("find leave request %s: %w", id, err)
	}
	return &lr, nil
}

func (r *leaveRequestRepository) FindActiveByUser(ctx context.Context, userID uuid.UUID) ([]models.LeaveRequest, error) {
	var out []models.LeaveRequest
	err := TxFrom(ctx, r.db).
		Where("user_id = ? AND status IN ?", userID, []models.RequestStatus{models.StatusPending, models.StatusApproved}).
		Order("start_date").
		Find(&out).Error
	if err != nil {
		return nil, fmt.Errorf("find active leaves: %w", err)
	}
	return out, nil
}

func (r *leaveRequestRepository) UpdateStatus(ctx context.Context, id uuid.UUID, from models.RequestStatus, patch map[string]any) (bool, error) {
	res := TxFrom(ctx, r.db).Model(&models.LeaveRequest{}).
		Where("id = ? AND status = ?", id, from).
		Updates(patch)
	if res.Error != nil {
		return false, fmt.Errorf("update leave status: %w", res.Error)
	}
	return res.RowsAffected == 1, nil
}

func (r *leaveRequestRepository) UpdateDeducted(ctx context.Context, id uuid.UUID, deducted int) error {
	res := TxFrom(ctx, r.db).Model(&models.LeaveRequest{}).
		Where("id = ?", id).
		Update("deducted_days", deducted)
	if res.Error != nil {
		return fmt.Errorf("update deducted days: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// UpdateDeductedActive mengubah cache deducted_days hanya bila pengajuan masih
// berjalan. Pembatalan bisa terjadi bersamaan dengan penilaian surat; tanpa
// syarat status, nilai cache bisa ditulis ulang ke pengajuan yang sudah
// CANCELLED/REJECTED dan membuat saldo terpakai kembali.
//
// GORM tidak mengirim UPDATE bila nilai tidak berubah, sehingga RowsAffected 0
// tidak boleh dianggap sebagai kegagalan; keberadaan baris sudah dipastikan
// LockActiveStatus di dalam transaksi yang sama.
func (r *leaveRequestRepository) UpdateDeductedActive(ctx context.Context, id uuid.UUID, deducted int, now time.Time) error {
	err := TxFrom(ctx, r.db).Model(&models.LeaveRequest{}).
		Where("id = ? AND status IN ?", id, activeStatuses()).
		Updates(map[string]any{"deducted_days": deducted, "updated_at": now}).Error
	if err != nil {
		return fmt.Errorf("update deducted days: %w", err)
	}
	return nil
}

// activeStatuses mengembalikan status yang masih mengonsumsi kuota.
func activeStatuses() []models.RequestStatus {
	return []models.RequestStatus{models.StatusPending, models.StatusApproved}
}

// LockActiveStatus mengunci baris pengajuan dan memastikan statusnya masih
// aktif. FOR UPDATE menyerialkan dengan pembatalan; setelah pembatalan commit,
// transaksi ini membaca status terbaru dan menolak melanjutkan.
func (r *leaveRequestRepository) LockActiveStatus(ctx context.Context, id uuid.UUID) (models.RequestStatus, error) {
	var status models.RequestStatus
	err := TxFrom(ctx, r.db).Raw(`
		SELECT status FROM leave_requests
		WHERE id = ? AND status IN ('PENDING', 'APPROVED')
		FOR UPDATE`, id).Scan(&status).Error
	if err != nil {
		return "", fmt.Errorf("lock active leave status: %w", err)
	}
	if status != models.StatusPending && status != models.StatusApproved {
		return "", ErrInvalidStatus
	}
	return status, nil
}

func (r *leaveRequestRepository) ListByUser(ctx context.Context, f ListLeaveFilter) ([]models.LeaveRequest, int64, error) {
	q := TxFrom(ctx, r.db).Model(&models.LeaveRequest{}).Where("user_id = ?", *f.UserID)
	return r.list(ctx, q, f)
}

func (r *leaveRequestRepository) ListAll(ctx context.Context, f ListLeaveFilter) ([]models.LeaveRequest, int64, error) {
	q := TxFrom(ctx, r.db).Model(&models.LeaveRequest{})
	if f.UserID != nil {
		q = q.Where("user_id = ?", *f.UserID)
	}
	return r.list(ctx, q, f)
}

func (r *leaveRequestRepository) list(ctx context.Context, q *gorm.DB, f ListLeaveFilter) ([]models.LeaveRequest, int64, error) {
	if f.Status != nil {
		q = q.Where("status = ?", *f.Status)
	}
	if f.StartFrom != nil {
		q = q.Where("start_date >= ?", *f.StartFrom)
	}
	if f.StartTo != nil {
		q = q.Where("start_date <= ?", *f.StartTo)
	}
	if f.Duplicate != nil {
		q = q.Where("duplicate_suspected = ?", *f.Duplicate)
	}
	if f.CertPending {
		q = q.Where(`EXISTS (
			SELECT 1 FROM leave_attachments a
			WHERE a.leave_request_id = leave_requests.id
			  AND a.deleted_at IS NULL AND a.review_status = 'PENDING_REVIEW')`)
	}

	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("count leave requests: %w", err)
	}

	var out []models.LeaveRequest
	err := q.Order("start_date DESC").
		Offset((f.Page - 1) * f.Limit).
		Limit(f.Limit).
		Find(&out).Error
	if err != nil {
		return nil, 0, fmt.Errorf("list leave requests: %w", err)
	}
	return out, total, nil
}

func (r *leaveRequestRepository) ListByYear(ctx context.Context, year int) ([]models.LeaveRequest, error) {
	var out []models.LeaveRequest
	err := TxFrom(ctx, r.db).
		Where("leave_year = ? AND status IN ?", year, []models.RequestStatus{models.StatusPending, models.StatusApproved}).
		Order("start_date").
		Find(&out).Error
	if err != nil {
		return nil, fmt.Errorf("list leave by year: %w", err)
	}
	return out, nil
}

func isOverlapError(err error) bool {
	msg := err.Error()
	return strings.Contains(msg, "leave_requests_no_overlap") ||
		strings.Contains(msg, "conflicting key value violates exclusion")
}
