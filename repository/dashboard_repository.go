package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/Ciptaaaa/Backend-ManagementInternal/models"
)

type DashboardRepository interface {
	CountPendingLeavesByUser(ctx context.Context, userID uuid.UUID) (int64, error)
	CountPendingReimbursementsByUser(ctx context.Context, userID uuid.UUID) (int64, error)
	CountPendingLeaves(ctx context.Context) (int64, error)
	CountPendingReimbursements(ctx context.Context) (int64, error)
	CountApprovedLeavesInMonth(ctx context.Context, monthStart, monthEnd time.Time) (int64, error)
	SumApprovedReimbursementsInMonth(ctx context.Context, monthStart, monthEnd time.Time) (int64, error)
	NeedsRecalculation(ctx context.Context) (bool, error)
	DeleteOldAuditLogs(ctx context.Context, cutoff time.Time) (int64, error)
}

type dashboardRepository struct{ db *gorm.DB }

func (r *dashboardRepository) CountPendingLeavesByUser(ctx context.Context, userID uuid.UUID) (int64, error) {
	var c int64
	err := TxFrom(ctx, r.db).Model(&models.LeaveRequest{}).
		Where("user_id = ? AND status = ?", userID, models.StatusPending).Count(&c).Error
	return c, err
}

func (r *dashboardRepository) CountPendingReimbursementsByUser(ctx context.Context, userID uuid.UUID) (int64, error) {
	var c int64
	err := TxFrom(ctx, r.db).Model(&models.Reimbursement{}).
		Where("user_id = ? AND status = ?", userID, models.ReimbStatusPending).Count(&c).Error
	return c, err
}

func (r *dashboardRepository) CountPendingLeaves(ctx context.Context) (int64, error) {
	var c int64
	err := TxFrom(ctx, r.db).Model(&models.LeaveRequest{}).
		Where("status = ?", models.StatusPending).Count(&c).Error
	return c, err
}

func (r *dashboardRepository) CountPendingReimbursements(ctx context.Context) (int64, error) {
	var c int64
	err := TxFrom(ctx, r.db).Model(&models.Reimbursement{}).
		Where("status = ?", models.ReimbStatusPending).Count(&c).Error
	return c, err
}

func (r *dashboardRepository) CountApprovedLeavesInMonth(ctx context.Context, monthStart, monthEnd time.Time) (int64, error) {
	var c int64
	err := TxFrom(ctx, r.db).Model(&models.LeaveRequest{}).
		Where("status = ? AND start_date <= ? AND end_date >= ?", models.StatusApproved, monthEnd, monthStart).
		Count(&c).Error
	return c, err
}

func (r *dashboardRepository) SumApprovedReimbursementsInMonth(ctx context.Context, monthStart, monthEnd time.Time) (int64, error) {
	var total int64
	err := TxFrom(ctx, r.db).Raw(`
		SELECT COALESCE(SUM(approved_amount), 0)
		FROM reimbursements
		WHERE status IN ('APPROVED', 'PAID')
		  AND expense_date >= ? AND expense_date <= ?`,
		monthStart, monthEnd).Scan(&total).Error
	if err != nil {
		return 0, fmt.Errorf("sum approved reimbursements: %w", err)
	}
	return total, nil
}

func (r *dashboardRepository) NeedsRecalculation(ctx context.Context) (bool, error) {
	var flag bool
	err := TxFrom(ctx, r.db).Raw(`
		SELECT COALESCE(BOOL_OR(needs_recalculation), false)
		FROM (
			SELECT DISTINCT ON (year) needs_recalculation
			FROM holidays_sync_log
			WHERE status = 'SUCCESS'
			ORDER BY year, created_at DESC
		) latest`).Scan(&flag).Error
	if err != nil {
		return false, fmt.Errorf("check needs recalculation: %w", err)
	}
	return flag, nil
}

func (r *dashboardRepository) DeleteOldAuditLogs(ctx context.Context, cutoff time.Time) (int64, error) {
	res := TxFrom(ctx, r.db).Where("created_at < ?", cutoff).Delete(&models.AuditLog{})
	if res.Error != nil {
		return 0, fmt.Errorf("delete old audit logs: %w", res.Error)
	}
	return res.RowsAffected, nil
}
