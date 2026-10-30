package middleware_test

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Ciptaaaa/Backend-ManagementInternal/middleware"
)

// Regresi keamanan: BodyLimit global dinaikkan agar multipart tertampung,
// sehingga endpoint auth harus punya batas sendiri. Tanpa ini penyerang
// tanpa autentikasi bisa mengirim body besar berulang kali.
func TestBodyLimit_RejectsOversizedAuthRequest(t *testing.T) {
	app := fiber.New(fiber.Config{
		// Meniru BodyLimit global yang besar.
		BodyLimit:    32 * 1024 * 1024,
		ErrorHandler: middleware.ErrorHandler(slog.New(slog.NewTextHandler(io.Discard, nil))),
	})
	app.Post("/auth/login",
		middleware.BodyLimit(middleware.MaxAuthBodyBytes),
		func(c fiber.Ctx) error { return c.SendStatus(http.StatusOK) })

	big := strings.Repeat("a", middleware.MaxAuthBodyBytes+1024)

	req, err := http.NewRequest(http.MethodPost, "/auth/login", bytes.NewReader([]byte(big)))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")

	resp, err := app.Test(req, fiber.TestConfig{Timeout: 10_000})
	require.NoError(t, err)
	defer resp.Body.Close()

	assert.Equal(t, http.StatusRequestEntityTooLarge, resp.StatusCode,
		"body di atas batas auth harus ditolak")
}

func TestBodyLimit_AllowsNormalAuthRequest(t *testing.T) {
	app := fiber.New(fiber.Config{
		BodyLimit:    32 * 1024 * 1024,
		ErrorHandler: middleware.ErrorHandler(slog.New(slog.NewTextHandler(io.Discard, nil))),
	})
	app.Post("/auth/login",
		middleware.BodyLimit(middleware.MaxAuthBodyBytes),
		func(c fiber.Ctx) error { return c.SendStatus(http.StatusOK) })

	body := `{"email":"a@b.test","password":"rahasia12345"}`
	req, err := http.NewRequest(http.MethodPost, "/auth/login", strings.NewReader(body))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")

	resp, err := app.Test(req)
	require.NoError(t, err)
	defer resp.Body.Close()

	assert.Equal(t, http.StatusOK, resp.StatusCode, "login normal harus lolos")
}

func TestMaxAuthBodyBytes_IsSmall(t *testing.T) {
	assert.LessOrEqual(t, middleware.MaxAuthBodyBytes, 128*1024,
		"batas body auth harus kecil; login tidak butuh payload besar")
	assert.GreaterOrEqual(t, middleware.MaxAuthBodyBytes, 4*1024,
		"batas terlalu kecil akan menolak password panjang yang sah")
}
