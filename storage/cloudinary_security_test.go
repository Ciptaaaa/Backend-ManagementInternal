package storage

import (
	"context"
	"net/http"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Bukti keamanan: aset authenticated TIDAK bisa diakses lewat URL publik
// walaupun public_id diketahui. Ini alasan URL Cloudinary tidak boleh
// dikirim ke client (RULES 6).
func TestCloudinaryStorage_PublicURLIsNotAccessible(t *testing.T) {
	cloud := os.Getenv("CLOUDINARY_CLOUD_NAME")
	raw := os.Getenv("CLOUDINARY_URL")
	if cloud == "" && raw == "" {
		t.Skip("kredensial Cloudinary tidak diset")
	}

	cfg := CloudinaryConfig{}
	if raw != "" {
		parsed, err := ParseCloudinaryURL(raw)
		require.NoError(t, err)
		cfg = parsed
	} else {
		cfg = CloudinaryConfig{
			CloudName: cloud,
			APIKey:    os.Getenv("CLOUDINARY_API_KEY"),
			APISecret: os.Getenv("CLOUDINARY_API_SECRET"),
		}
	}
	cfg.Folder = "internal-sec-check"

	s, err := NewCloudinaryStorage(cfg)
	require.NoError(t, err)

	ctx := context.Background()
	res, err := s.Upload(ctx, UploadInput{Data: makeTestPNG(t, 700, 700), Folder: "probe"})
	require.NoError(t, err)
	defer func() {
		_ = s.Delete(ctx, FileRef{PublicID: res.PublicID, ResourceType: "image"})
	}()

	// URL delivery biasa (tanpa signature) harus ditolak.
	publicURL := "https://res.cloudinary.com/" + cfg.CloudName + "/image/upload/" + res.PublicID
	resp, err := http.Get(publicURL)
	require.NoError(t, err)
	defer resp.Body.Close()

	assert.NotEqual(t, http.StatusOK, resp.StatusCode,
		"aset authenticated tidak boleh bisa dibuka lewat URL publik")
	t.Logf("status URL publik: %d (diharapkan 401/404)", resp.StatusCode)
}
