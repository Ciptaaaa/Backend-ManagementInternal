package controllers

import (
	"github.com/gofiber/fiber/v3"

	"github.com/Ciptaaaa/Backend-ManagementInternal/middleware"
	"github.com/Ciptaaaa/Backend-ManagementInternal/models"
	"github.com/Ciptaaaa/Backend-ManagementInternal/repository"
	"github.com/Ciptaaaa/Backend-ManagementInternal/services"
	"github.com/Ciptaaaa/Backend-ManagementInternal/utils"
	"github.com/Ciptaaaa/Backend-ManagementInternal/utils/apperror"
	"github.com/Ciptaaaa/Backend-ManagementInternal/utils/response"
)

type DashboardController struct {
	dash  *services.DashboardService
	notif *services.NotificationService
}

func NewDashboardController(dash *services.DashboardService, notif *services.NotificationService) *DashboardController {
	return &DashboardController{dash: dash, notif: notif}
}

func (h *DashboardController) Me(c fiber.Ctx) error {
	actor, ok := middleware.GetAuthUser(c)
	if !ok {
		return apperror.Unauthorized("")
	}
	res, err := h.dash.MyDashboard(c.Context(), actor.ID)
	if err != nil {
		return err
	}
	return c.JSON(response.Success(res))
}

func (h *DashboardController) AdminDashboard(c fiber.Ctx) error {
	res, err := h.dash.AdminDashboard(c.Context())
	if err != nil {
		return err
	}
	return c.JSON(response.Success(res))
}

func (h *DashboardController) AdminAuditLogs(c fiber.Ctx) error {
	q := utils.NewListQuery(c.Query("page"), c.Query("limit"))
	filter := repository.ListAuditFilter{
		EntityType: c.Query("entity_type"),
		Page:       q.Page,
		Limit:      q.Limit,
	}
	if raw := c.Query("action"); raw != "" {
		a := models.AuditAction(raw)
		filter.Action = &a
	}
	if raw := c.Query("entity_id"); raw != "" {
		filter.EntityID = &raw
	}
	rows, total, err := h.dash.ListAuditLogs(c.Context(), filter)
	if err != nil {
		return err
	}
	return c.JSON(response.Paginated(rows, response.NewMeta(q.Page, q.Limit, total)))
}

func (h *DashboardController) AdminFailedNotifications(c fiber.Ctx) error {
	q := utils.NewListQuery(c.Query("page"), c.Query("limit"))
	rows, total, err := h.notif.ListFailed(c.Context(), q.Page, q.Limit)
	if err != nil {
		return err
	}
	return c.JSON(response.Paginated(rows, response.NewMeta(q.Page, q.Limit, total)))
}

func (h *DashboardController) AdminResendNotification(c fiber.Ctx) error {
	id, err := parseUUIDParam(c, "id")
	if err != nil {
		return err
	}
	if err := h.notif.Resend(c.Context(), id); err != nil {
		return err
	}
	return c.JSON(response.Success(fiber.Map{"message": "Notifikasi dijadwalkan untuk dikirim ulang"}))
}
