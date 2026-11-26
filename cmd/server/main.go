package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/cors"
	"github.com/gofiber/fiber/v3/middleware/helmet"
	"github.com/gofiber/fiber/v3/middleware/recover"

	"github.com/Ciptaaaa/Backend-ManagementInternal/config"
	"github.com/Ciptaaaa/Backend-ManagementInternal/controllers"
	"github.com/Ciptaaaa/Backend-ManagementInternal/database/seeds"
	"github.com/Ciptaaaa/Backend-ManagementInternal/holiday"
	"github.com/Ciptaaaa/Backend-ManagementInternal/jobs"
	"github.com/Ciptaaaa/Backend-ManagementInternal/middleware"
	"github.com/Ciptaaaa/Backend-ManagementInternal/notifier"
	"github.com/Ciptaaaa/Backend-ManagementInternal/repository"
	"github.com/Ciptaaaa/Backend-ManagementInternal/routes"
	"github.com/Ciptaaaa/Backend-ManagementInternal/services"
	"github.com/Ciptaaaa/Backend-ManagementInternal/storage"
	"github.com/Ciptaaaa/Backend-ManagementInternal/utils"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))

	if err := run(log); err != nil {
		log.Error("startup_failed", "error", err.Error())
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	db, err := config.NewDB(cfg.DB, cfg.App.Env)
	if err != nil {
		return err
	}

	if os.Getenv("RUN_SEED") == "true" {
		if err := seeds.Run(context.Background(), db, log); err != nil {
			return fmt.Errorf("seed: %w", err)
		}
	}

	clock := utils.NewClock()
	tm := utils.NewTokenManager(cfg.JWT.Secret, cfg.JWT.AccessTTL)
	repos := repository.New(db)

	auditSvc := services.NewAuditService(repos.AuditLog, clock)
	authSvc := services.NewAuthService(services.AuthDeps{
		Users:       repos.User,
		Tokens:      repos.RefreshToken,
		Tx:          repos.Tx,
		Audit:       auditSvc,
		Clock:       clock,
		Tokens2:     tm,
		RefreshTTL:  cfg.JWT.RefreshTTL,
		GraceWindow: cfg.JWT.RefreshGrace,
		MaxAttempts: cfg.JWT.LoginMaxRetry,
		Lockout:     cfg.JWT.LoginLockout,
	})
	userSvc := services.NewUserService(services.UserDeps{
		Users:     repos.User,
		Tokens:    repos.RefreshToken,
		LeaveReqs: repos.LeaveRequest,
		Reimbs:    repos.Reimb,
		Tx:        repos.Tx,
		Audit:     auditSvc,
		Clock:     clock,
		MinAdmin:  cfg.App.MinActiveAdmin,
	})
	lookup := services.NewAuthLookup(repos.User)

	loc, err := time.LoadLocation(cfg.App.Timezone)
	if err != nil {
		return fmt.Errorf("load timezone: %w", err)
	}

	fileStore, err := buildStorage(cfg)
	if err != nil {
		return err
	}

	var emailNotifier notifier.Notifier = notifier.NoopNotifier{}
	if smtpHost := os.Getenv("SMTP_HOST"); smtpHost != "" {
		emailNotifier = notifier.NewSMTPEmailNotifier(notifier.SMTPConfig{
			Host:     smtpHost,
			Port:     firstNonEmptyEnv("SMTP_PORT", "587"),
			Username: os.Getenv("SMTP_USER"),
			Password: os.Getenv("SMTP_PASSWORD"),
			From:     firstNonEmptyEnv("SMTP_FROM", "no-reply@internal.local"),
		})
	}
	notifSvc := services.NewNotificationService(services.NotificationDeps{
		Repo:     repos.Notification,
		Users:    repos.User,
		Tx:       repos.Tx,
		Notifier: emailNotifier,
		Clock:    clock,
		Log:      log,
		AppURL:   firstNonEmptyEnv("APP_URL", "http://localhost:3000"),
	})

	leaveSvc := services.NewLeaveService(services.LeaveDeps{
		LeaveTypes: repos.LeaveType,
		Balances:   repos.LeaveBalance,
		LeaveReqs:  repos.LeaveRequest,
		Attach:     repos.LeaveAttach,
		Holidays:   repos.Holiday,
		Tx:         repos.Tx,
		Audit:      auditSvc,
		Notif:      notifSvc,
		Clock:      clock,
		Files:      fileStore,
		Location:   loc,
		Env:        cfg.App.Env,
	})

	var holidayProvider holiday.Provider
	if cfg.Holiday.Provider == "apiindonesia" {
		holidayProvider, err = holiday.NewAPIIndonesiaClient(holiday.APIIndonesiaConfig{
			BaseURL: cfg.Holiday.BaseURL,
			APIKey:  cfg.Holiday.APIKey,
			Timeout: cfg.Holiday.Timeout,
		})
		if err != nil {
			return fmt.Errorf("init holiday provider: %w", err)
		}
	}

	holidaySvc := services.NewHolidayService(services.HolidayDeps{
		Admin:        repos.HolidayAdmin,
		Reader:       repos.Holiday,
		LeaveReqs:    repos.LeaveRequest,
		Balances:     repos.LeaveBalance,
		Tx:           repos.Tx,
		Audit:        auditSvc,
		Clock:        clock,
		Provider:     holidayProvider,
		ProviderName: cfg.Holiday.Provider,
		Location:     loc,
	})

	authCtl := controllers.NewAuthController(authSvc, userSvc, cfg.IsProduction(), cfg.JWT.RefreshTTL)
	userCtl := controllers.NewUserController(userSvc)
	leaveCtl := controllers.NewLeaveController(leaveSvc, loc)
	holidayCtl := controllers.NewHolidayController(holidaySvc, loc)
	reimbSvc := services.NewReimbursementService(services.ReimbursementDeps{
		Cats:   repos.ReimbCat,
		Reimbs: repos.Reimb,
		Attach: repos.ReimbAttach,
		Tx:     repos.Tx,
		Audit:  auditSvc,
		Notif:  notifSvc,
		Clock:  clock,
		Files:  fileStore,
		Loc:    loc,
		Env:    cfg.App.Env,
	})
	reimbCtl := controllers.NewReimbursementController(reimbSvc, loc)
	dashSvc := services.NewDashboardService(repos.Dashboard, repos.AuditLog, leaveSvc, clock, loc)
	dashCtl := controllers.NewDashboardController(dashSvc, notifSvc)

	app := fiber.New(fiber.Config{
		// Proxy tepercaya harus didaftarkan eksplisit. Tanpa allowlist,
		// c.IP() memakai alamat koneksi TCP sehingga X-Forwarded-For dari
		// klien tidak bisa dipalsukan untuk melewati rate limit.
		TrustProxy:       len(cfg.App.TrustedProxies) > 0,
		TrustProxyConfig: fiber.TrustProxyConfig{Proxies: cfg.App.TrustedProxies},
		ProxyHeader:      fiber.HeaderXForwardedFor,
		AppName:          "Backend-ManagementInternal",
		ErrorHandler:     middleware.ErrorHandler(log),
		// BodyLimit bersifat global di Fiber v3; angka ini diturunkan dari
		// batas upload agar multipart 5 MB tidak ditolak sebelum validasi.
		BodyLimit:    controllers.RequestBodyLimit,
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 30 * time.Second,
		IdleTimeout:  60 * time.Second,
	})

	app.Use(recover.New())
	if cfg.IsProduction() {
		app.Use(helmet.New())
	}
	app.Use(cors.New(cors.Config{
		AllowOrigins:     cfg.CORS.AllowedOrigins,
		AllowMethods:     []string{"GET", "POST", "PATCH", "PUT", "DELETE", "OPTIONS"},
		AllowHeaders:     []string{"Origin", "Content-Type", "Accept", "Authorization", "X-Request-ID"},
		AllowCredentials: true,
	}))
	app.Use(middleware.RequestID())
	app.Use(middleware.Logger(log))

	loginLimiter := middleware.NewIPRateLimiterWithCapacity(
		cfg.Security.RateLimitPerMinute, time.Minute, cfg.Security.RateLimitMaxKeys)
	refreshLimiter := middleware.NewIPRateLimiterWithCapacity(
		cfg.Security.RefreshRatePerMinute, time.Minute, cfg.Security.RateLimitMaxKeys)

	// Hitungan juga disimpan di PostgreSQL agar batas tetap satu meski aplikasi
	// berjalan di beberapa instance. Limiter memori tetap jadi lapis pertama.
	sharedLogin := middleware.NewSharedLimiter(loginLimiter, repos.RateLimit, clock, time.Minute, log)
	sharedRefresh := middleware.NewSharedLimiter(refreshLimiter, repos.RateLimit, clock, time.Minute, log)
	startRateLimitSweeper(context.Background(), log, sharedLogin, sharedRefresh)

	if os.Getenv("SCHEDULER_ENABLED") == "true" {
		jobs.Start(context.Background(), jobs.SchedulerDeps{
			Log:       log,
			Loc:       loc,
			Notif:     notifSvc,
			Holiday:   holidaySvc,
			Dashboard: dashSvc,
		})
	}

	routes.Register(routes.Deps{
		App:            app,
		Auth:           authCtl,
		Users:          userCtl,
		Leave:          leaveCtl,
		Holiday:        holidayCtl,
		Reimbursement:  reimbCtl,
		Dashboard:      dashCtl,
		AuthMiddleware: middleware.Auth(tm, lookup),
		MustChange:     middleware.MustChangePassword(),
		LoginLimiter:   middleware.LoginRateLimitShared(sharedLogin),
		RefreshLimiter: middleware.RateLimitShared(sharedRefresh),
	})

	shutdown := make(chan os.Signal, 1)
	signal.Notify(shutdown, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-shutdown
		log.Info("shutdown_requested")
		_ = app.ShutdownWithTimeout(10 * time.Second)
	}()

	log.Info("server_started", "env", cfg.App.Env, "port", cfg.App.Port)
	if err := app.Listen(":" + cfg.App.Port); err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	return nil
}

func startRateLimitSweeper(ctx context.Context, log *slog.Logger, limiters ...*middleware.SharedLimiter) {
	go func() {
		ticker := time.NewTicker(10 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				for _, l := range limiters {
					l.Sweep(ctx)
				}
			}
		}
	}()
}

func buildStorage(cfg *config.Config) (storage.FileStorage, error) {
	switch cfg.Storage.Driver {
	case "local":
		return storage.NewLocalStorage(cfg.Storage.LocalDir)
	case "cloudinary":
		cldCfg := storage.CloudinaryConfig{Folder: cfg.Storage.CloudinaryFolder}
		if cfg.Storage.CloudinaryURL != "" {
			parsed, err := storage.ParseCloudinaryURL(cfg.Storage.CloudinaryURL)
			if err != nil {
				return nil, err
			}
			cldCfg = parsed
			cldCfg.Folder = cfg.Storage.CloudinaryFolder
		} else {
			cldCfg.CloudName = cfg.Storage.CloudinaryCloud
			cldCfg.APIKey = cfg.Storage.CloudinaryKey
			cldCfg.APISecret = cfg.Storage.CloudinarySecret
		}
		return storage.NewCloudinaryStorage(cldCfg)
	default:
		return nil, fmt.Errorf("storage driver %q tidak dikenal", cfg.Storage.Driver)
	}
}

func firstNonEmptyEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
