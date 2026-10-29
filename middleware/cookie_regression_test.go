package middleware_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gofiber/fiber/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Regresi: di Fiber v3, c.GetCookie membaca cookie response, bukan request.
// Membaca cookie kiriman client harus lewat c.Cookies (Req.Cookies).
func TestRequestBodyCookieIsReadable(t *testing.T) {
	app := fiber.New()

	app.Post("/refresh", func(c fiber.Ctx) error {
		return c.JSON(fiber.Map{"value": c.Cookies("refresh_token")})
	})

	req := httptest.NewRequest(http.MethodPost, "/refresh", nil)
	req.Header.Set("Cookie", "refresh_token=abc123")
	resp, err := app.Test(req)
	require.NoError(t, err)
	defer resp.Body.Close()

	buf := make([]byte, 256)
	n, _ := resp.Body.Read(buf)
	assert.Contains(t, string(buf[:n]), "abc123",
		"cookie dari request harus terbaca; jika kosong berarti memakai GetCookie (response)")
}

func TestResponseCookieDoesNotLeakIntoRequestCookie(t *testing.T) {
	app := fiber.New()

	app.Post("/refresh", func(c fiber.Ctx) error {
		c.Cookie(&fiber.Cookie{Name: "refresh_token", Value: "response-only"})
		return c.JSON(fiber.Map{"request_value": c.Cookies("refresh_token")})
	})

	req := httptest.NewRequest(http.MethodPost, "/refresh", nil)
	resp, err := app.Test(req)
	require.NoError(t, err)
	defer resp.Body.Close()

	buf := make([]byte, 256)
	n, _ := resp.Body.Read(buf)
	assert.NotContains(t, string(buf[:n]), "response-only",
		"cookie yang diset server tidak boleh terbaca sebagai cookie request")
}
