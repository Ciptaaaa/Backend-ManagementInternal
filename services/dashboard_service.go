package services

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/Ciptaaaa/Backend-ManagementInternal/models"
	"github.com/Ciptaaaa/Backend-ManagementInternal/repository"
)

type DashboardService struct {
	dash   repository.DashboardRepository
	audits repository.AuditLogRepository
	leave  *LeaveService
	clock  Clock
	loc    *time.Location
}

func NewDashboardService(
	dash repository.DashboardRepository,
	audits repository.AuditLogRepository,
	leave *LeaveService,
	clock Clock,
	loc *time.Location,
) *DashboardService {
	return &DashboardService{
		dash:   dash,
		audits: audits,
		leave:  leave,
		clock:  clock,
		loc:    loc,
	}
}

type MyDashboardResult struct {
	Year                  int           `json:"year"`
	LeaveBalances         []BalanceView `json:"leave_balances"`
	PendingLeaves         int64         `json:"pending_leaves"`
	PendingReimbursements int64         `json:"pending_reimbursements"`
}

func (s *DashboardService) MyDashboard(ctx context.Context, userID uuid.UUID) (*MyDashboardResult, error) {
	year := s.clock.Now().In(s.loc).Year()
	balances, err := s.leave.BalanceForUser(ctx, userID, year)
	if err != nil {
		return nil, err
	}
	pendingLeaves, err := s.dash.CountPendingLeavesByUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	pendingReimbs, err := s.dash.CountPendingReimbursementsByUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	return &MyDashboardResult{
		Year:                  year,
		LeaveBalances:         balances,
		PendingLeaves:         pendingLeaves,
		PendingReimbursements: pendingReimbs,
	}, nil
}

type AdminDashboardResult struct {
	PendingLeaves               int64 `json:"pending_leaves"`
	PendingReimbursements       int64 `json:"pending_reimbursements"`
	ApprovedLeavesThisMonth     int64 `json:"approved_leaves_this_month"`
	ApprovedReimbursementsMonth int64 `json:"approved_reimbursements_amount_this_month"`
	NeedsRecalculation          bool  `json:"needs_recalculation"`
}

func (s *DashboardService) AdminDashboard(ctx context.Context) (*AdminDashboardResult, error) {
	now := s.clock.Now().In(s.loc)
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, s.loc)
	monthEnd := monthStart.AddDate(0, 1, -1)

	pendingLeaves, err := s.dash.CountPendingLeaves(ctx)
	if err != nil {
		return nil, err
	}
	pendingReimbs, err := s.dash.CountPendingReimbursements(ctx)
	if err != nil {
		return nil, err
	}
	approvedLeaves, err := s.dash.CountApprovedLeavesInMonth(ctx, monthStart, monthEnd)
	if err != nil {
		return nil, err
	}
	approvedReimbSum, err := s.dash.SumApprovedReimbursementsInMonth(ctx, monthStart, monthEnd)
	if err != nil {
		return nil, err
	}
	needsRecalc, err := s.dash.NeedsRecalculation(ctx)
	if err != nil {
		return nil, err
	}

	return &AdminDashboardResult{
		PendingLeaves:               pendingLeaves,
		PendingReimbursements:       pendingReimbs,
		ApprovedLeavesThisMonth:     approvedLeaves,
		ApprovedReimbursementsMonth: approvedReimbSum,
		NeedsRecalculation:          needsRecalc,
	}, nil
}

func (s *DashboardService) ListAuditLogs(ctx context.Context, f repository.ListAuditFilter) ([]models.AuditLog, int64, error) {
	return s.audits.List(ctx, f)
}

func (s *DashboardService) PurgeOldAuditLogs(ctx context.Context, retentionYears int) (int64, error) {
	cutoff := s.clock.Now().AddDate(-retentionYears, 0, 0)
	return s.dash.DeleteOldAuditLogs(ctx, cutoff)
}
