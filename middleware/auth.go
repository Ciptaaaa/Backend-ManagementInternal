package middleware

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/google/uuid"

	"github.com/Ciptaaaa/Backend-ManagementInternal/utils"
	"github.com/Ciptaaaa/Backend-ManagementInternal/utils/apperror"
)

const (
	localsRequestID = "request_id"
	localsAuthUser  = "auth_user"
)

type AuthUser struct {
	ID         uuid.UUID
	Role       string
	MustChange bool
}

func GetRequestID(c fiber.Ctx) string {
	if v, ok := c.Locals(localsRequestID).(string); ok {
		return v
	}
	return ""
}

func GetAuthUser(c fiber.Ctx) (AuthUser, bool) {
	v, ok := c.Locals(localsAuthUser).(AuthUser)
	return v, ok
}

func SetAuthUser(c fiber.Ctx, u AuthUser) {
	c.Locals(localsAuthUser, u)
}

// RequestID memasang request ID (dari header bila ada, atau UUID baru)
// dan mengembalikannya di response agar operator bisa melacak log.
func RequestID() fiber.Handler {
	return func(c fiber.Ctx) error {
		rid := strings.TrimSpace(c.Get("X-Request-ID"))
		if rid == "" || len(rid) > 64 {
			rid = uuid.NewString()
		}
		c.Locals(localsRequestID, rid)
		c.Set("X-Request-ID", rid)
		return c.Next()
	}
}

func Logger(log *slog.Logger) fiber.Handler {
	return func(c fiber.Ctx) error {
		start := time.Now()
		err := c.Next()

		status := c.Response().StatusCode()
		if err != nil {
			// Logger berjalan sebelum ErrorHandler; error belum ditulis ke
			// response, jadi status diambil dari AppError agar log tidak
			// menampilkan 200 untuk request yang gagal.
			if appErr, ok := err.(*apperror.AppError); ok {
				status = appErr.HTTPStatus
			} else {
				status = fiber.StatusInternalServerError
			}
		}

		attrs := []any{
			"request_id", GetRequestID(c),
			"method", c.Method(),
			"path", c.Path(),
			"status", status,
			"duration_ms", time.Since(start).Milliseconds(),
		}
		if u, ok := GetAuthUser(c); ok {
			attrs = append(attrs, "user_id", u.ID.String())
		}
		if err != nil {
			attrs = append(attrs, "error", err.Error())
		}
		log.Info("http_request", attrs...)
		return err
	}
}

// Auth memverifikasi access token dan memuat ulang status user dari DB
// sehingga perubahan must_change_password/is_active langsung berlaku.
type UserLookup interface {
	LookupForAuth(ctx context.Context, id uuid.UUID) (AuthUser, error)
}

func Auth(tm *utils.TokenManager, lookup UserLookup) fiber.Handler {
	return func(c fiber.Ctx) error {
		header := c.Get("Authorization")
		if !strings.HasPrefix(header, "Bearer ") {
			return apperror.Unauthorized("")
		}
		raw := strings.TrimSpace(strings.TrimPrefix(header, "Bearer "))
		claims, err := tm.ParseAccess(raw)
		if err != nil {
			return apperror.Unauthorized("")
		}
		id, err := uuid.Parse(claims.Subject)
		if err != nil {
			return apperror.Unauthorized("")
		}
		user, err := lookup.LookupForAuth(c.Context(), id)
		if err != nil {
			return apperror.Unauthorized("")
		}
		SetAuthUser(c, user)
		return c.Next()
	}
}

func RequireRole(role string) fiber.Handler {
	return func(c fiber.Ctx) error {
		u, ok := GetAuthUser(c)
		if !ok {
			return apperror.Unauthorized("")
		}
		if u.Role != role {
			return apperror.Forbidden("")
		}
		return c.Next()
	}
}

// MustChangePassword memblokir akses selain change-password, logout, dan me.
func MustChangePassword() fiber.Handler {
	return func(c fiber.Ctx) error {
		u, ok := GetAuthUser(c)
		if !ok {
			return apperror.Unauthorized("")
		}
		if !u.MustChange {
			return c.Next()
		}
		switch c.Path() {
		case "/api/v1/auth/change-password", "/api/v1/auth/logout", "/api/v1/auth/me":
			return c.Next()
		}
		return apperror.New(apperror.CodeMustChangePass,
			"Anda wajib mengganti password terlebih dahulu", 403)
	}
}

// IPRateLimiter membatasi request per key dalam jendela waktu tertentu.
// Di memori karena aplikasi satu instance (ARCHITECTURE §6).
//
// Tanpa eviction, penyerang yang mengirim banyak key unik (IP/acak atau
// email acak pada login) bisa membuat map tumbuh tanpa batas dan menghabiskan
// memori. Karena itu ada dua pengaman:
//   - sweep berkala membuang key yang seluruh riwayatnya sudah kedaluwarsa,
//   - maxKeys membatasi jumlah key; saat penuh, key kedaluwarsa dibuang dulu,
//     dan bila masih penuh key ditolak (fail-closed) alih-alih menambah memori.
type IPRateLimiter struct {
	mu         sync.Mutex
	hits       map[string][]time.Time
	limit      int
	window     time.Duration
	maxKeys    int
	lastSweep  time.Time
	sweepEvery time.Duration
}

const (
	defaultMaxKeys    = 10_000
	defaultSweepEvery = time.Minute
)

func NewIPRateLimiter(limit int, window time.Duration) *IPRateLimiter {
	return NewIPRateLimiterWithCapacity(limit, window, defaultMaxKeys)
}

func NewIPRateLimiterWithCapacity(limit int, window time.Duration, maxKeys int) *IPRateLimiter {
	if limit < 1 {
		limit = 5
	}
	if maxKeys < 1 {
		maxKeys = defaultMaxKeys
	}
	return &IPRateLimiter{
		hits:       make(map[string][]time.Time),
		limit:      limit,
		window:     window,
		maxKeys:    maxKeys,
		sweepEvery: defaultSweepEvery,
	}
}

func (l *IPRateLimiter) Allow(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()

	l.sweepLocked(now)

	cutoff := now.Add(-l.window)
	prev := l.hits[key]
	kept := make([]time.Time, 0, len(prev)+1)
	for _, t := range prev {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}

	if len(kept) >= l.limit {
		l.hits[key] = kept
		return false
	}

	if _, exists := l.hits[key]; !exists && len(l.hits) >= l.maxKeys {
		// Kapasitas penuh: buang key kedaluwarsa; bila tetap penuh, tolak
		// request baru agar memori tidak tumbuh (fail-closed).
		l.evictExpiredLocked(cutoff)
		if len(l.hits) >= l.maxKeys {
			return false
		}
	}

	l.hits[key] = append(kept, now)
	return true
}

// sweepLocked membersihkan map secara berkala agar key yang tidak pernah
// dipakai lagi ikut terbuang.
func (l *IPRateLimiter) sweepLocked(now time.Time) {
	if now.Sub(l.lastSweep) < l.sweepEvery {
		return
	}
	l.lastSweep = now
	l.evictExpiredLocked(now.Add(-l.window))
}

func (l *IPRateLimiter) evictExpiredLocked(cutoff time.Time) {
	for k, times := range l.hits {
		if len(times) == 0 || !times[len(times)-1].After(cutoff) {
			delete(l.hits, k)
		}
	}
}

// Size mengembalikan jumlah key aktif; dipakai test dan pemantauan.
func (l *IPRateLimiter) Size() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.hits)
}

func RateLimit(l *IPRateLimiter, clock utils.Clock) fiber.Handler {
	return func(c fiber.Ctx) error {
		// Cegah header X-Forwarded-For palsu dipakai untuk melewati limit:
		// kunci memakai remote IP koneksi TCP.
		ip := c.IP()
		if !l.Allow(ip, clock.Now()) {
			return apperror.New(apperror.CodeRateLimited,
				"Terlalu banyak percobaan, coba lagi nanti", 429)
		}
		return c.Next()
	}
}

// LoginRateLimit membatasi percobaan login per IP+email. Body request di-peek
// (tidak dikonsumsi) agar kunci memakai email; jika body tidak valid, jatuh
// kembali ke IP saja sehingga request rusak pun tetap dibatasi.
func LoginRateLimit(l *IPRateLimiter, clock utils.Clock) fiber.Handler {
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
		if !l.Allow(key, clock.Now()) {
			return apperror.New(apperror.CodeRateLimited,
				"Terlalu banyak percobaan, coba lagi nanti", 429)
		}
		return c.Next()
	}
}
