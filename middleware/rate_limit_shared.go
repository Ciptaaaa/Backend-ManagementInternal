package middleware

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"

	"github.com/Ciptaaaa/Backend-ManagementInternal/utils"
	"github.com/Ciptaaaa/Backend-ManagementInternal/utils/apperror"
)

// RateLimitStore adalah hitungan bersama antar-instance. Interface ini
// didefinisikan di sisi pemakai (middleware) dan diimplementasikan repository.
type RateLimitStore interface {
	Hit(ctx context.Context, scope, key string, window time.Duration) (int, error)
	Sweep(ctx context.Context, olderThan time.Time) (int64, error)
}

// SharedLimiter membatasi percobaan memakai dua lapis:
//   - IPRateLimiter di memori: murah dan menahan banjir lokal tanpa sentuh DB;
//   - store bersama (PostgreSQL): hitungan yang sama untuk SEMUA instance.
//
// Tanpa lapis kedua, dua instance berarti batas efektif menjadi dua kali lipat
// dan restart menghapus seluruh hitungan.
type SharedLimiter struct {
	local  *IPRateLimiter
	store  RateLimitStore
	log    *slog.Logger
	clock  utils.Clock
	window time.Duration
	limit  int
}

func NewSharedLimiter(local *IPRateLimiter, store RateLimitStore, clock utils.Clock, window time.Duration, log *slog.Logger) *SharedLimiter {
	return &SharedLimiter{
		local: local, store: store, clock: clock,
		window: window, log: log, limit: local.limit,
	}
}

// Allow mengembalikan true bila percobaan masih dalam batas.
func (l *SharedLimiter) Allow(ctx context.Context, scope, key string) bool {
	now := l.clock.Now()
	// Limiter memori dipisah per scope: login dan refresh punya batas berbeda,
	// jadi kuota login tidak boleh memakan kuota refresh.
	if !l.local.Allow(scope+"|"+key, now) {
		return false
	}
	if l.store == nil {
		return true
	}
	hits, err := l.store.Hit(ctx, scope, key, l.window)
	if err != nil {
		// Store bermasalah: batas per proses tetap berlaku (sudah dicek di
		// atas), dan kegagalan dicatat agar tidak diam-diam hilang.
		l.log.Error("rate_limit_store_failed", "scope", scope, "error", err.Error())
		return true
	}
	return hits <= l.limit
}

// Sweep membuang jendela lama dari store bersama; dipanggil berkala.
func (l *SharedLimiter) Sweep(ctx context.Context) {
	if l.store == nil {
		return
	}
	if _, err := l.store.Sweep(ctx, l.clock.Now().Add(-10*l.window)); err != nil && l.log != nil {
		l.log.Warn("rate_limit_sweep_failed", "error", err.Error())
	}
}

func rateLimitedError() error {
	return apperror.New(apperror.CodeRateLimited,
		"Terlalu banyak percobaan, coba lagi nanti", 429)
}

// RateLimitShared membatasi per IP memakai limiter bersama.
func RateLimitShared(l *SharedLimiter) fiber.Handler {
	return func(c fiber.Ctx) error {
		// Kunci memakai IP koneksi TCP sehingga X-Forwarded-For palsu tidak
		// bisa dipakai untuk melewati limit (lihat TrustProxyConfig).
		if !l.Allow(c.Context(), "ip", c.IP()) {
			return rateLimitedError()
		}
		return c.Next()
	}
}

// LoginRateLimitShared membatasi per IP+email memakai limiter bersama.
func LoginRateLimitShared(l *SharedLimiter) fiber.Handler {
	return func(c fiber.Ctx) error {
		key := c.IP()
		var peek struct {
			Email string `json:"email"`
		}
		if err := json.Unmarshal(c.Body(), &peek); err == nil {
			if email := strings.ToLower(strings.TrimSpace(peek.Email)); email != "" {
				key = c.IP() + "|" + email
			}
		}
		if !l.Allow(c.Context(), "login", key) {
			return rateLimitedError()
		}
		return c.Next()
	}
}
