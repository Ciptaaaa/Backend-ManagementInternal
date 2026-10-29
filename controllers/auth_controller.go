package controllers

import (
	"time"

	"github.com/gofiber/fiber/v3"

	"github.com/Ciptaaaa/Backend-ManagementInternal/dto"
	"github.com/Ciptaaaa/Backend-ManagementInternal/middleware"
	"github.com/Ciptaaaa/Backend-ManagementInternal/services"
	"github.com/Ciptaaaa/Backend-ManagementInternal/utils"
	"github.com/Ciptaaaa/Backend-ManagementInternal/utils/apperror"
	"github.com/Ciptaaaa/Backend-ManagementInternal/utils/response"
)

const refreshCookieName = "refresh_token"

type AuthController struct {
	auth      *services.AuthService
	users     *services.UserService
	isProd    bool
	cookieTTL time.Duration
}

func NewAuthController(auth *services.AuthService, users *services.UserService, isProd bool, cookieTTL time.Duration) *AuthController {
	return &AuthController{auth: auth, users: users, isProd: isProd, cookieTTL: cookieTTL}
}

func (h *AuthController) Login(c fiber.Ctx) error {
	var req dto.LoginRequest
	if err := c.Bind().JSON(&req); err != nil {
		return apperror.Validation([]apperror.FieldError{{Field: "body", Message: "Format JSON tidak valid"}})
	}
	if err := utils.Validate(&req); err != nil {
		return err
	}

	session, err := h.auth.Login(c.Context(), services.LoginInput{
		Email:     req.Email,
		Password:  req.Password,
		UserAgent: c.Get("User-Agent"),
		IP:        c.IP(),
	})
	if err != nil {
		return err
	}

	h.setRefreshCookie(c, session.RefreshToken)
	return c.Status(fiber.StatusOK).JSON(response.Success(dto.LoginResponse{
		AccessToken: session.AccessToken,
		ExpiresAt:   utils.UTC(session.ExpiresAt),
		User:        dto.NewUserBrief(session.User),
	}))
}

func (h *AuthController) Refresh(c fiber.Ctx) error {
	// Fiber v3: c.GetCookie membaca cookie pada RESPONSE, bukan request.
	// Cookie kiriman client dibaca lewat c.Cookies (Req.Cookies).
	raw := c.Cookies(refreshCookieName)
	if raw == "" {
		return apperror.Unauthorized("Sesi tidak ditemukan")
	}

	session, err := h.auth.Refresh(c.Context(), raw, c.Get("User-Agent"), c.IP())
	if err != nil {
		h.clearRefreshCookie(c)
		return err
	}

	// Grace window: refresh token tidak diputar ulang, jadi cookie dibiarkan.
	if session.RefreshToken != "" {
		h.setRefreshCookie(c, session.RefreshToken)
	}
	return c.Status(fiber.StatusOK).JSON(response.Success(dto.LoginResponse{
		AccessToken: session.AccessToken,
		ExpiresAt:   utils.UTC(session.ExpiresAt),
		User:        dto.NewUserBrief(session.User),
	}))
}

func (h *AuthController) Logout(c fiber.Ctx) error {
	if err := h.auth.Logout(c.Context(), c.Cookies(refreshCookieName)); err != nil {
		return err
	}
	h.clearRefreshCookie(c)
	return c.Status(fiber.StatusOK).JSON(response.Success(map[string]string{"message": "Berhasil logout"}))
}

func (h *AuthController) Me(c fiber.Ctx) error {
	actor, ok := middleware.GetAuthUser(c)
	if !ok {
		return apperror.Unauthorized("")
	}
	user, err := h.users.Get(c.Context(), actor.ID)
	if err != nil {
		return err
	}
	resp := dto.MeResponse{
		ID:                 user.ID,
		Name:               user.Name,
		Email:              user.Email,
		Role:               user.Role,
		Position:           user.Position,
		Department:         user.Department,
		IsActive:           user.IsActive,
		MustChangePassword: user.MustChangePassword,
		CreatedAt:          utils.UTC(user.CreatedAt),
	}
	if user.JoinDate != nil {
		s := user.JoinDate.Format("2006-01-02")
		resp.JoinDate = &s
	}
	return c.Status(fiber.StatusOK).JSON(response.Success(resp))
}

func (h *AuthController) ChangePassword(c fiber.Ctx) error {
	actor, ok := middleware.GetAuthUser(c)
	if !ok {
		return apperror.Unauthorized("")
	}
	var req dto.ChangePasswordRequest
	if err := c.Bind().JSON(&req); err != nil {
		return apperror.Validation([]apperror.FieldError{{Field: "body", Message: "Format JSON tidak valid"}})
	}
	if err := utils.Validate(&req); err != nil {
		return err
	}
	if err := h.auth.ChangePassword(c.Context(), actor.ID, req.OldPassword, req.NewPassword); err != nil {
		return err
	}
	// Semua sesi di-revoke saat password berubah, termasuk cookie yang sedang dipakai.
	h.clearRefreshCookie(c)
	return c.Status(fiber.StatusOK).JSON(response.Success(map[string]string{
		"message": "Password berhasil diubah, silakan login ulang",
	}))
}

func (h *AuthController) setRefreshCookie(c fiber.Ctx, token string) {
	c.Cookie(&fiber.Cookie{
		Name:     refreshCookieName,
		Value:    token,
		Path:     "/api/v1/auth",
		MaxAge:   int(h.cookieTTL.Seconds()),
		HTTPOnly: true,
		Secure:   h.isProd,
		SameSite: fiber.CookieSameSiteStrictMode,
	})
}

func (h *AuthController) clearRefreshCookie(c fiber.Ctx) {
	c.Cookie(&fiber.Cookie{
		Name:     refreshCookieName,
		Value:    "",
		Path:     "/api/v1/auth",
		MaxAge:   -1,
		HTTPOnly: true,
		Secure:   h.isProd,
		SameSite: fiber.CookieSameSiteStrictMode,
	})
}
