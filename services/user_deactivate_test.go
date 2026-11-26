package services

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Ciptaaaa/Backend-ManagementInternal/models"
	"github.com/Ciptaaaa/Backend-ManagementInternal/repository"
)

type deactivateUserRepoFake struct {
	user     *models.User
	setCalls int
}

func (f *deactivateUserRepoFake) Create(context.Context, *models.User) error { return nil }
func (f *deactivateUserRepoFake) Update(context.Context, *models.User) error { return nil }
func (f *deactivateUserRepoFake) FindByID(context.Context, uuid.UUID) (*models.User, error) {
	return f.user, nil
}
func (f *deactivateUserRepoFake) FindByEmail(context.Context, string) (*models.User, error) {
	return nil, repository.ErrNotFound
}
func (f *deactivateUserRepoFake) List(context.Context, repository.ListUsersFilter) ([]models.User, int64, error) {
	return nil, 0, nil
}
func (f *deactivateUserRepoFake) CountActiveAdmins(context.Context, *uuid.UUID) (int64, error) {
	return 2, nil
}
func (f *deactivateUserRepoFake) LockRoleChanges(context.Context) error { return nil }
func (f *deactivateUserRepoFake) SetActive(context.Context, uuid.UUID, bool) error {
	f.setCalls++
	return nil
}

type deactivateTokenRepoFake struct{ revoked int }

func (f *deactivateTokenRepoFake) Create(context.Context, *models.RefreshToken) error { return nil }
func (f *deactivateTokenRepoFake) FindByHash(context.Context, string) (*models.RefreshToken, error) {
	return nil, repository.ErrNotFound
}
func (f *deactivateTokenRepoFake) Rotate(context.Context, uuid.UUID, uuid.UUID, time.Time) error {
	return nil
}
func (f *deactivateTokenRepoFake) Revoke(context.Context, uuid.UUID, models.RevokeReason, time.Time) error {
	return nil
}
func (f *deactivateTokenRepoFake) RevokeByID(context.Context, uuid.UUID, models.RevokeReason, time.Time) error {
	return nil
}
func (f *deactivateTokenRepoFake) RevokeAllForUser(context.Context, uuid.UUID, models.RevokeReason, time.Time) error {
	f.revoked++
	return nil
}

type deactivateLeaveRepoFake struct {
	leaveReqFake
	cancelCalls  int
	cancelReason models.CancelReason
	cancelCount  int64
}

func (f *deactivateLeaveRepoFake) CancelPendingByUser(_ context.Context, _ uuid.UUID, reason models.CancelReason, _ time.Time) (int64, error) {
	f.cancelCalls++
	f.cancelReason = reason
	return f.cancelCount, nil
}

type recordingAuditRepo struct {
	actions []models.AuditAction
}

func (r *recordingAuditRepo) Create(_ context.Context, a *models.AuditLog) error {
	r.actions = append(r.actions, a.Action)
	return nil
}
func (r *recordingAuditRepo) List(context.Context, repository.ListAuditFilter) ([]models.AuditLog, int64, error) {
	return nil, 0, nil
}

type deactivateTxFake struct{}

func (deactivateTxFake) WithTx(ctx context.Context, fn func(context.Context) error) error {
	return fn(ctx)
}

type deactivateClockFake struct{ t time.Time }

func (c deactivateClockFake) Now() time.Time { return c.t }

func TestUserService_SetActiveFalse_CancelsPendingLeaves(t *testing.T) {
	userID := uuid.New()
	adminID := uuid.New()
	now := time.Date(2026, 5, 10, 10, 0, 0, 0, time.UTC)

	users := &deactivateUserRepoFake{
		user: &models.User{ID: userID, Email: "emp@co.id", Role: models.RoleEmployee, IsActive: true},
	}
	tokens := &deactivateTokenRepoFake{}
	leaves := &deactivateLeaveRepoFake{cancelCount: 2}
	auditRepo := &recordingAuditRepo{}
	svc := NewUserService(UserDeps{
		Users:     users,
		Tokens:    tokens,
		LeaveReqs: leaves,
		Tx:        deactivateTxFake{},
		Audit:     NewAuditService(auditRepo, deactivateClockFake{t: now}),
		Clock:     deactivateClockFake{t: now},
		MinAdmin:  2,
	})

	err := svc.SetActive(context.Background(), userID, false, adminID, "127.0.0.1")
	require.NoError(t, err)
	assert.Equal(t, 1, users.setCalls)
	assert.Equal(t, 1, tokens.revoked)
	assert.Equal(t, 1, leaves.cancelCalls)
	assert.Equal(t, models.CancelUserDeactivated, leaves.cancelReason)
	assert.Contains(t, auditRepo.actions, models.AuditLeaveCancelledOnDeactive)
	assert.Contains(t, auditRepo.actions, models.AuditUserDeactivated)
}
