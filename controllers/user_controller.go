package controllers

import (
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/google/uuid"

	"github.com/Ciptaaaa/Backend-ManagementInternal/dto"
	"github.com/Ciptaaaa/Backend-ManagementInternal/middleware"
	"github.com/Ciptaaaa/Backend-ManagementInternal/models"
	"github.com/Ciptaaaa/Backend-ManagementInternal/services"
	"github.com/Ciptaaaa/Backend-ManagementInternal/utils"
	"github.com/Ciptaaaa/Backend-ManagementInternal/utils/apperror"
	"github.com/Ciptaaaa/Backend-ManagementInternal/utils/response"
)

type UserController struct {
	users *services.UserService
}

func NewUserController(users *services.UserService) *UserController {
	return &UserController{users: users}
}

func (h *UserController) List(c fiber.Ctx) error {
	q := utils.NewListQuery(c.Query("page"), c.Query("limit"))

	query := dto.UserListQuery{
		Search: strings.TrimSpace(c.Query("search")),
		Page:   q.Page,
		Limit:  q.Limit,
	}
	if raw := c.Query("role"); raw != "" {
		role := models.Role(raw)
		if !role.IsValid() {
			return apperror.Validation([]apperror.FieldError{{Field: "role", Message: "role tidak valid"}})
		}
		query.Role = &role
	}
	if raw := c.Query("is_active"); raw != "" {
		if raw != "true" && raw != "false" {
			return apperror.Validation([]apperror.FieldError{{Field: "is_active", Message: "is_active harus true atau false"}})
		}
		active := raw == "true"
		query.Active = &active
	}

	users, total, err := h.users.ListUsers(c.Context(), query)
	if err != nil {
		return err
	}
	return c.JSON(response.Paginated(dto.NewUserList(users), response.NewMeta(q.Page, q.Limit, total)))
}

func (h *UserController) Create(c fiber.Ctx) error {
	actor, ok := middleware.GetAuthUser(c)
	if !ok {
		return apperror.Unauthorized("")
	}
	var req dto.CreateUserRequest
	if err := c.Bind().JSON(&req); err != nil {
		return apperror.Validation([]apperror.FieldError{{Field: "body", Message: "Format JSON tidak valid"}})
	}
	if err := utils.Validate(&req); err != nil {
		return err
	}

	var joinDate *time.Time
	if req.JoinDate != nil {
		t, err := time.Parse("2006-01-02", *req.JoinDate)
		if err != nil {
			return apperror.Validation([]apperror.FieldError{{Field: "join_date", Message: "format harus YYYY-MM-DD"}})
		}
		joinDate = &t
	}

	user, err := h.users.Create(c.Context(), services.CreateUserInput{
		Name:       req.Name,
		Email:      req.Email,
		Password:   req.Password,
		Role:       req.Role,
		Position:   req.Position,
		Department: req.Department,
		JoinDate:   joinDate,
		ActorID:    actor.ID,
		ActorIP:    c.IP(),
	})
	if err != nil {
		return err
	}
	return c.Status(fiber.StatusCreated).JSON(response.Success(dto.NewUserResponse(user)))
}

func (h *UserController) Get(c fiber.Ctx) error {
	id, err := parseUUIDParam(c, "id")
	if err != nil {
		return err
	}
	user, err := h.users.Get(c.Context(), id)
	if err != nil {
		return err
	}
	return c.JSON(response.Success(dto.NewUserResponse(user)))
}

func (h *UserController) Update(c fiber.Ctx) error {
	actor, ok := middleware.GetAuthUser(c)
	if !ok {
		return apperror.Unauthorized("")
	}
	id, err := parseUUIDParam(c, "id")
	if err != nil {
		return err
	}
	var req dto.UpdateUserRequest
	if err := c.Bind().JSON(&req); err != nil {
		return apperror.Validation([]apperror.FieldError{{Field: "body", Message: "Format JSON tidak valid"}})
	}
	if err := utils.Validate(&req); err != nil {
		return err
	}

	var joinDate *time.Time
	if req.JoinDate != nil {
		t, err := time.Parse("2006-01-02", *req.JoinDate)
		if err != nil {
			return apperror.Validation([]apperror.FieldError{{Field: "join_date", Message: "format harus YYYY-MM-DD"}})
		}
		joinDate = &t
	}

	user, err := h.users.Update(c.Context(), id, services.UpdateUserInput{
		Name:       req.Name,
		Position:   req.Position,
		Department: req.Department,
		JoinDate:   joinDate,
		Role:       req.Role,
		ActorID:    actor.ID,
		ActorIP:    c.IP(),
	})
	if err != nil {
		return err
	}
	return c.JSON(response.Success(dto.NewUserResponse(user)))
}

func (h *UserController) SetStatus(c fiber.Ctx) error {
	actor, ok := middleware.GetAuthUser(c)
	if !ok {
		return apperror.Unauthorized("")
	}
	id, err := parseUUIDParam(c, "id")
	if err != nil {
		return err
	}
	var req dto.SetUserStatusRequest
	if err := c.Bind().JSON(&req); err != nil {
		return apperror.Validation([]apperror.FieldError{{Field: "body", Message: "Format JSON tidak valid"}})
	}
	if err := utils.Validate(&req); err != nil {
		return err
	}
	if id == actor.ID && !*req.IsActive {
		return apperror.Validation([]apperror.FieldError{{
			Field: "is_active", Message: "Anda tidak dapat menonaktifkan akun sendiri",
		}})
	}
	if err := h.users.SetActive(c.Context(), id, *req.IsActive, actor.ID, c.IP()); err != nil {
		return err
	}
	return c.JSON(response.Success(map[string]any{"id": id, "is_active": *req.IsActive}))
}

func (h *UserController) ResetPassword(c fiber.Ctx) error {
	actor, ok := middleware.GetAuthUser(c)
	if !ok {
		return apperror.Unauthorized("")
	}
	id, err := parseUUIDParam(c, "id")
	if err != nil {
		return err
	}
	var req dto.ResetPasswordRequest
	if err := c.Bind().JSON(&req); err != nil {
		return apperror.Validation([]apperror.FieldError{{Field: "body", Message: "Format JSON tidak valid"}})
	}
	if err := utils.Validate(&req); err != nil {
		return err
	}
	if err := h.users.ResetPassword(c.Context(), id, req.NewPassword, actor.ID, c.IP()); err != nil {
		return err
	}
	return c.JSON(response.Success(map[string]string{"message": "Password berhasil direset"}))
}

func parseUUIDParam(c fiber.Ctx, name string) (uuid.UUID, error) {
	id, err := uuid.Parse(c.Params(name))
	if err != nil {
		return uuid.Nil, apperror.Validation([]apperror.FieldError{{
			Field: name, Message: name + " harus berupa UUID yang valid",
		}})
	}
	return id, nil
}
