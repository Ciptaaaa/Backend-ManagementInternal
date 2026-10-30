package routes_test

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math/rand"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gofiber/fiber/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Ciptaaaa/Backend-ManagementInternal/controllers"
)

// appWithBodyLimit meniru konfigurasi server (BodyLimit dari controllers)
// tanpa perlu database: endpoint uji hanya membaca multipart form.
func appWithBodyLimit() *fiber.App {
	app := fiber.New(fiber.Config{BodyLimit: controllers.RequestBodyLimit})
	app.Post("/upload", func(c fiber.Ctx) error {
		form, err := c.MultipartForm()
		if err != nil {
			return c.Status(fiber.StatusRequestEntityTooLarge).SendString(err.Error())
		}
		var total int64
		for _, files := range form.File {
			for _, f := range files {
				total += f.Size
			}
		}
		return c.JSON(fiber.Map{"files_bytes": total})
	})
	return app
}

// noisyPNG menghasilkan PNG berisi piksel acak sehingga tidak dapat
// dikompresi dan ukurannya besar, untuk menguji batas body.
func noisyPNG(t *testing.T, side int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, side, side))
	rng := rand.New(rand.NewSource(42))
	for y := 0; y < side; y++ {
		for x := 0; x < side; x++ {
			img.Set(x, y, color.RGBA{
				R: uint8(rng.Intn(256)),
				G: uint8(rng.Intn(256)),
				B: uint8(rng.Intn(256)),
				A: 255,
			})
		}
	}
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, img))
	return buf.Bytes()
}

func postMultipart(t *testing.T, app *fiber.App, files map[string][]byte) int {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for name, data := range files {
		fw, err := mw.CreateFormFile("certificate", name)
		require.NoError(t, err)
		_, err = fw.Write(data)
		require.NoError(t, err)
	}
	require.NoError(t, mw.Close())

	req := httptest.NewRequest(http.MethodPost, "/upload", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := app.Test(req, fiber.TestConfig{Timeout: 30_000})
	require.NoError(t, err)
	defer resp.Body.Close()
	return resp.StatusCode
}

func TestUpload_BodyLimitAllowsPlannedSize(t *testing.T) {
	app := appWithBodyLimit()
	data := noisyPNG(t, 900) // beberapa MB, di atas BodyLimit lama 1 MB

	require.Greater(t, len(data), 1024*1024, "fixture harus lebih dari 1 MB agar menguji regresi")
	require.Less(t, len(data), controllers.MaxUploadBytes, "fixture harus di bawah batas per file")

	status := postMultipart(t, app, map[string][]byte{"surat.png": data})
	assert.Equal(t, http.StatusOK, status,
		"upload di atas 1 MB harus diterima setelah BodyLimit diselaraskan")
}
