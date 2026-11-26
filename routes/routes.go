package routes

import (
	"github.com/gofiber/fiber/v3"

	"github.com/Ciptaaaa/Backend-ManagementInternal/controllers"
	"github.com/Ciptaaaa/Backend-ManagementInternal/middleware"
	"github.com/Ciptaaaa/Backend-ManagementInternal/models"
)

type Deps struct {
	App            *fiber.App
	Auth           *controllers.AuthController
	Users          *controllers.UserController
	Leave          *controllers.LeaveController
	Holiday        *controllers.HolidayController
	AuthMiddleware fiber.Handler
	MustChange     fiber.Handler
	LoginLimiter   fiber.Handler
	RefreshLimiter fiber.Handler
}

func Register(d Deps) {
	d.App.Get("/health", func(c fiber.Ctx) error {
		return c.JSON(fiber.Map{"status": "ok"})
	})

	api := d.App.Group("/api/v1")
	publicAuth := api.Group("/auth", middleware.BodyLimit(middleware.MaxAuthBodyBytes))
	publicAuth.Post("/login", d.LoginLimiter, d.Auth.Login)
	publicAuth.Post("/refresh", d.RefreshLimiter, d.Auth.Refresh)

	// Endpoint butuh login. Logout/me tetap bisa diakses saat must_change_password.
	authed := api.Group("", d.AuthMiddleware)
	authed.Post("/auth/logout", d.Auth.Logout)
	authed.Get("/auth/me", d.Auth.Me)
	authed.Patch("/auth/change-password", d.MustChange, d.Auth.ChangePassword)

	// Endpoint admin: butuh login, password sudah diganti, dan role ADMIN.
	admin := api.Group("/users", d.AuthMiddleware, d.MustChange,
		middleware.RequireRole(string(models.RoleAdmin)))
	admin.Get("/", d.Users.List)
	admin.Post("/", d.Users.Create)
	admin.Get("/:id", d.Users.Get)
	admin.Patch("/:id", d.Users.Update)
	admin.Patch("/:id/status", d.Users.SetStatus)
	admin.Post("/:id/reset-password", d.Users.ResetPassword)

	registerLeaveRoutes(api, d)
	registerHolidayRoutes(api, d)
}

func registerLeaveRoutes(api fiber.Router, d Deps) {
	user := api.Group("/leave", d.AuthMiddleware, d.MustChange)
	// Route statis didaftarkan sebelum "/:id" agar tidak tertangkap sebagai param.
	user.Get("/types", d.Leave.ListTypes)
	user.Get("/balances/me", d.Leave.MyBalance)
	user.Post("/requests/preview", d.Leave.Preview)
	user.Post("/requests", d.Leave.Submit)
	user.Get("/requests/me", d.Leave.ListMine)
	user.Get("/requests/:id", d.Leave.Get)
	user.Post("/requests/:id/certificates", d.Leave.UpsertCertificate)
	user.Get("/requests/:id/certificates/:attachmentId", d.Leave.DownloadCertificate)
	user.Patch("/requests/:id/cancel", d.Leave.CancelMine)

	adminLeave := api.Group("/admin/leave", d.AuthMiddleware, d.MustChange,
		middleware.RequireRole(string(models.RoleAdmin)))
	adminLeave.Get("/requests", d.Leave.AdminList)
	adminLeave.Post("/requests/recalculate", d.Leave.AdminRecalculate)
	adminLeave.Patch("/requests/:id/approve", d.Leave.AdminApprove)
	adminLeave.Patch("/requests/:id/reject", d.Leave.AdminReject)
	adminLeave.Patch("/requests/:id/cancel", d.Leave.AdminCancel)
	adminLeave.Patch("/requests/:id/certificates/:attachmentId/review", d.Leave.AdminReviewCertificate)
}

func registerHolidayRoutes(api fiber.Router, d Deps) {
	// Daftar hari libur bisa dilihat semua user terautentikasi.
	authed := api.Group("/holidays", d.AuthMiddleware, d.MustChange)
	authed.Get("/", d.Holiday.List)

	// Operasi admin: sinkronisasi, CRUD manual, dan riwayat sinkronisasi.
	admin := api.Group("/admin/holidays", d.AuthMiddleware, d.MustChange,
		middleware.RequireRole(string(models.RoleAdmin)))
	// Route statis didaftarkan sebelum "/:id".
	admin.Post("/sync", d.Holiday.AdminSync)
	admin.Post("/readiness", d.Holiday.AdminMarkYearReady)
	admin.Delete("/readiness/:year", d.Holiday.AdminUnmarkYearReady)
	admin.Get("/sync-logs", d.Holiday.AdminSyncLogs)
	admin.Post("/", d.Holiday.AdminCreate)
	admin.Patch("/:id", d.Holiday.AdminUpdate)
	admin.Delete("/:id", d.Holiday.AdminDelete)
}
