package routes_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Ciptaaaa/Backend-ManagementInternal/controllers"
	"github.com/Ciptaaaa/Backend-ManagementInternal/middleware"
	"github.com/Ciptaaaa/Backend-ManagementInternal/models"
	"github.com/Ciptaaaa/Backend-ManagementInternal/repository"
	"github.com/Ciptaaaa/Backend-ManagementInternal/services"
	"github.com/Ciptaaaa/Backend-ManagementInternal/utils"
	"github.com/Ciptaaaa/Backend-ManagementInternal/utils/apperror"
)

// stubLeaveReqs mengembalikan satu pengajuan tanpa database.
type stubLeaveReqs struct {
	lr          *models.LeaveRequest
	statusCalls int
}

func (s *stubLeaveReqs) Create(context.Context, *models.LeaveRequest) error { return nil }

func (s *stubLeaveReqs) FindByID(context.Context, uuid.UUID) (*models.LeaveRequest, error) {
	return s.lr, nil
}

func (s *stubLeaveReqs) FindActiveByUser(context.Context, uuid.UUID) ([]models.LeaveRequest, error) {
	return nil, nil
}

func (s *stubLeaveReqs) UpdateStatus(context.Context, uuid.UUID, models.RequestStatus, map[string]any) (bool, error) {
	s.statusCalls++
	return true, nil
}

func (s *stubLeaveReqs) UpdateDeducted(context.Context, uuid.UUID, int) error { return nil }

func (s *stubLeaveReqs) UpdateDeductedActive(context.Context, uuid.UUID, int, time.Time) error {
	return nil
}

func (s *stubLeaveReqs) LockActiveStatus(context.Context, uuid.UUID) (models.RequestStatus, error) {
	return s.lr.Status, nil
}

func (s *stubLeaveReqs) ListByUser(context.Context, repository.ListLeaveFilter) ([]models.LeaveRequest, int64, error) {
	return nil, 0, nil
}

func (s *stubLeaveReqs) ListAll(context.Context, repository.ListLeaveFilter) ([]models.LeaveRequest, int64, error) {
	return nil, 0, nil
}

func (s *stubLeaveReqs) ListByYear(context.Context, int) ([]models.LeaveRequest, error) {
	return nil, nil
}

func (s *stubLeaveReqs) UpdateRecalculatedActive(context.Context, uuid.UUID, int, int, time.Time) error {
	return nil
}

func (s *stubLeaveReqs) CancelPendingByUser(context.Context, uuid.UUID, models.CancelReason, time.Time) (int64, error) {
	return 0, nil
}

func (s *stubLeaveReqs) MarkDuplicate(context.Context, uuid.UUID) error { return nil }

func (s *stubLeaveReqs) ListOverlapping(context.Context, uuid.UUID, time.Time, time.Time) ([]repository.OverlappingLeave, error) {
	return nil, nil
}

func (s *stubLeaveReqs) SetTxToken(context.Context) error { return nil }

type stubTx struct{}

func (stubTx) WithTx(ctx context.Context, fn func(context.Context) error) error { return fn(ctx) }

type stubAudit struct{}

func (stubAudit) Create(context.Context, *models.AuditLog) error { return nil }
func (stubAudit) List(context.Context, repository.ListAuditFilter) ([]models.AuditLog, int64, error) {
	return nil, 0, nil
}

// Regresi P0 di level HTTP: endpoint karyawan tidak boleh menjadi jalan pintas
// untuk membatalkan pengajuan milik orang lain. Akses lintas user wajib 404.
func TestCancelMine_NonOwnerGetsNotFound(t *testing.T) {
	loc, err := time.LoadLocation("Asia/Jakarta")
	require.NoError(t, err)

	lr := &models.LeaveRequest{
		ID: uuid.New(), UserID: uuid.New(), Status: models.StatusPending,
		StartDate: time.Date(2026, 11, 9, 0, 0, 0, 0, loc),
		EndDate:   time.Date(2026, 11, 10, 0, 0, 0, 0, loc),
	}
	repo := &stubLeaveReqs{lr: lr}
	clock := &utils.FakeClock{T: time.Date(2026, 10, 30, 9, 0, 0, 0, loc)}
	svc := services.NewLeaveService(services.LeaveDeps{
		LeaveReqs: repo,
		Tx:        stubTx{},
		Clock:     clock,
		Audit:     services.NewAuditService(stubAudit{}, clock),
		Location:  loc,
	})

	// Meniru ErrorHandler server: AppError membawa HTTP status sendiri.
	app := fiber.New(fiber.Config{ErrorHandler: func(c fiber.Ctx, err error) error {
		if appErr, ok := err.(*apperror.AppError); ok {
			return c.SendStatus(appErr.HTTPStatus)
		}
		return c.SendStatus(fiber.StatusInternalServerError)
	}})

	ctl := controllers.NewLeaveController(svc, loc)
	app.Patch("/requests/:id/cancel", func(c fiber.Ctx) error {
		// Penyerang memakai akun ADMIN maupun EMPLOYEE; keduanya harus 404.
		middleware.SetAuthUser(c, middleware.AuthUser{ID: uuid.New(), Role: string(models.RoleAdmin)})
		return ctl.CancelMine(c)
	})

	req := httptest.NewRequest(http.MethodPatch, "/requests/"+lr.ID.String()+"/cancel", nil)
	resp, err := app.Test(req, fiber.TestConfig{Timeout: 10_000})
	require.NoError(t, err)
	defer resp.Body.Close()
	_, _ = io.ReadAll(resp.Body)

	assert.Equal(t, http.StatusNotFound, resp.StatusCode,
		"pembatalan pengajuan milik orang lain harus 404")
	assert.Equal(t, 0, repo.statusCalls, "status tidak boleh berubah")
}
