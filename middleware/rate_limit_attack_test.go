package middleware_test

import (
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Ciptaaaa/Backend-ManagementInternal/middleware"
	"github.com/Ciptaaaa/Backend-ManagementInternal/utils"
)

// serverFor menjalankan app di listener lokal supaya c.IP() membaca alamat TCP
// sungguhan. app.Test() tidak menyetel RemoteAddr sehingga semua request
// akan terlihat berasal dari 0.0.0.0.
func serverFor(t *testing.T, trustedProxies []string) (baseURL string, close func()) {
	t.Helper()

	// ErrorHandler dipasang seperti di cmd/server/main.go: tanpa itu AppError
	// dari middleware akan menjadi 500 alih-alih 429.
	app := fiber.New(fiber.Config{
		ErrorHandler:     middleware.ErrorHandler(slog.New(slog.NewTextHandler(io.Discard, nil))),
		TrustProxy:       len(trustedProxies) > 0,
		TrustProxyConfig: fiber.TrustProxyConfig{Proxies: trustedProxies},
		ProxyHeader:      fiber.HeaderXForwardedFor,
	})

	clock := &utils.FakeClock{T: time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC)}
	loginLimiter := middleware.NewIPRateLimiterWithCapacity(5, time.Minute, 1000)
	refreshLimiter := middleware.NewIPRateLimiterWithCapacity(60, time.Minute, 1000)

	app.Post("/auth/login", middleware.LoginRateLimit(loginLimiter, clock), func(c fiber.Ctx) error {
		return c.JSON(fiber.Map{"ip": c.IP()})
	})
	app.Post("/auth/refresh", middleware.RateLimit(refreshLimiter, clock), func(c fiber.Ctx) error {
		return c.JSON(fiber.Map{"ip": c.IP()})
	})

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)

	go func() {
		_ = app.Listener(ln)
	}()

	return "http://" + ln.Addr().String(), func() {
		_ = app.Shutdown()
		_ = ln.Close()
	}
}

func postJSON(t *testing.T, url, body string, headers map[string]string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, url, strings.NewReader(body))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()

	buf := make([]byte, 512)
	n, _ := resp.Body.Read(buf)
	return resp.StatusCode, string(buf[:n])
}

func TestLoginRateLimit_BlocksBruteForceOnSameAccount(t *testing.T) {
	base, stop := serverFor(t, nil)
	defer stop()

	for i := 0; i < 5; i++ {
		status, _ := postJSON(t, base+"/auth/login", `{"email":"target@corp.test","password":"x"}`, nil)
		assert.Equal(t, http.StatusOK, status, "percobaan %d harus lolos", i+1)
	}
	status, _ := postJSON(t, base+"/auth/login", `{"email":"target@corp.test","password":"x"}`, nil)
	assert.Equal(t, http.StatusTooManyRequests, status, "percobaan ke-6 harus 429")
}

func TestLoginRateLimit_VaryingEmailsDoNotLockOthers(t *testing.T) {
	base, stop := serverFor(t, nil)
	defer stop()

	for i := 0; i < 10; i++ {
		postJSON(t, base+"/auth/login", fmt.Sprintf(`{"email":"acak%d@corp.test","password":"x"}`, i), nil)
	}

	status, _ := postJSON(t, base+"/auth/login", `{"email":"korban@corp.test","password":"x"}`, nil)
	assert.Equal(t, http.StatusOK, status,
		"email yang belum pernah dicoba tidak boleh terkunci oleh percobaan email lain")
}

func TestLoginRateLimit_IgnoresSpoofedForwardedForWithoutTrustedProxy(t *testing.T) {
	base, stop := serverFor(t, nil)
	defer stop()

	// Respons 200 memuat IP yang dipakai sebagai kunci.
	_, body := postJSON(t, base+"/auth/login", `{"email":"target@corp.test","password":"x"}`,
		map[string]string{"X-Forwarded-For": "10.0.0.1"})
	assert.Contains(t, body, "127.0.0.1",
		"tanpa proxy tepercaya, kunci harus dari koneksi TCP bukan header")
	assert.NotContains(t, body, "10.0.0.1", "X-Forwarded-For dari klien tidak boleh dipercaya")

	for i := 0; i < 4; i++ {
		postJSON(t, base+"/auth/login", `{"email":"target@corp.test","password":"x"}`,
			map[string]string{"X-Forwarded-For": fmt.Sprintf("10.0.0.%d", i+2)})
	}

	status, _ := postJSON(t, base+"/auth/login", `{"email":"target@corp.test","password":"x"}`,
		map[string]string{"X-Forwarded-For": "10.0.0.200"})
	assert.Equal(t, http.StatusTooManyRequests, status,
		"spoof X-Forwarded-For tidak boleh mereset jatah")
}

func TestLoginRateLimit_UsesForwardedForBehindTrustedProxy(t *testing.T) {
	// Proxy tepercaya di test adalah loopback tempat koneksi dibuat.
	base, stop := serverFor(t, []string{"127.0.0.1"})
	defer stop()

	_, body := postJSON(t, base+"/auth/login", `{"email":"target@corp.test","password":"x"}`,
		map[string]string{"X-Forwarded-For": "198.51.100.7"})
	assert.Contains(t, body, "198.51.100.7",
		"IP asli dari proxy tepercaya harus dipakai sebagai kunci")

	for i := 0; i < 4; i++ {
		postJSON(t, base+"/auth/login", `{"email":"target@corp.test","password":"x"}`,
			map[string]string{"X-Forwarded-For": "198.51.100.7"})
	}

	status, _ := postJSON(t, base+"/auth/login", `{"email":"target@corp.test","password":"x"}`,
		map[string]string{"X-Forwarded-For": "198.51.100.7"})
	assert.Equal(t, http.StatusTooManyRequests, status)
}

func TestLoginRateLimit_DifferentForwardedIPsGetOwnQuotaBehindProxy(t *testing.T) {
	base, stop := serverFor(t, []string{"127.0.0.1"})
	defer stop()

	for i := 0; i < 5; i++ {
		postJSON(t, base+"/auth/login", `{"email":"a@corp.test","password":"x"}`,
			map[string]string{"X-Forwarded-For": "198.51.100.7"})
	}
	status, _ := postJSON(t, base+"/auth/login", `{"email":"a@corp.test","password":"x"}`,
		map[string]string{"X-Forwarded-For": "198.51.100.7"})
	require.Equal(t, http.StatusTooManyRequests, status)

	status, _ = postJSON(t, base+"/auth/login", `{"email":"a@corp.test","password":"x"}`,
		map[string]string{"X-Forwarded-For": "198.51.100.8"})
	assert.Equal(t, http.StatusOK, status, "klien berbeda IP punya jatah sendiri")
}

func TestRefreshRateLimit_IsSeparateFromLogin(t *testing.T) {
	base, stop := serverFor(t, nil)
	defer stop()

	for i := 0; i < 5; i++ {
		postJSON(t, base+"/auth/login", `{"email":"a@corp.test","password":"x"}`, nil)
	}
	status, _ := postJSON(t, base+"/auth/login", `{"email":"a@corp.test","password":"x"}`, nil)
	require.Equal(t, http.StatusTooManyRequests, status)

	status, _ = postJSON(t, base+"/auth/refresh", `{}`, nil)
	assert.Equal(t, http.StatusOK, status, "refresh tidak boleh ikut terkunci limiter login")
}

// Banyak koneksi dengan IP/email unik tidak boleh membuat memori tumbuh.
func TestLoginRateLimit_ManyUniqueKeysStayBounded(t *testing.T) {
	clock := &utils.FakeClock{T: time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC)}
	limiter := middleware.NewIPRateLimiterWithCapacity(5, time.Minute, 500)

	app := fiber.New()
	app.Post("/auth/login", middleware.LoginRateLimit(limiter, clock), func(c fiber.Ctx) error {
		return c.SendStatus(http.StatusOK)
	})

	for i := 0; i < 5000; i++ {
		body := fmt.Sprintf(`{"email":"acak%d@corp.test","password":"x"}`, i)
		req := httptest.NewRequest(http.MethodPost, "/auth/login", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		resp, err := app.Test(req)
		require.NoError(t, err)
		resp.Body.Close()
	}

	assert.LessOrEqual(t, limiter.Size(), 500,
		"key harus dibatasi walau serangan mengirim banyak email unik")
}
