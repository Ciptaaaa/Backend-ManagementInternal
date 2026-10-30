package storage

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func makeTestPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	img.Set(0, 0, color.White)
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, img))
	return buf.Bytes()
}

func TestParseCloudinaryURL(t *testing.T) {
	cfg, err := ParseCloudinaryURL("cloudinary://123456:abcdef@mycloud")
	require.NoError(t, err)
	assert.Equal(t, "mycloud", cfg.CloudName)
	assert.Equal(t, "123456", cfg.APIKey)
	assert.Equal(t, "abcdef", cfg.APISecret)
}

func TestParseCloudinaryURL_RejectsWrongScheme(t *testing.T) {
	_, err := ParseCloudinaryURL("https://example.com")
	assert.Error(t, err)
}

func TestParseCloudinaryURL_RejectsMissingParts(t *testing.T) {
	_, err := ParseCloudinaryURL("cloudinary://onlykey@")
	assert.Error(t, err)
}

// Integration dengan Cloudinary sungguhan. Hanya berjalan bila
// CLOUDINARY_URL diset, agar test unit biasa tetap offline.
func TestCloudinaryStorage_RealUploadOpenDelete(t *testing.T) {
	raw := os.Getenv("CLOUDINARY_URL")
	if raw == "" {
		t.Skip("CLOUDINARY_URL tidak diset; test Cloudinary dilewati")
	}

	cfg, err := ParseCloudinaryURL(raw)
	require.NoError(t, err)
	cfg.Folder = "internal-test"

	s, err := NewCloudinaryStorage(cfg)
	require.NoError(t, err)

	ctx := context.Background()
	data := makeTestPNG(t, 700, 700)

	res, err := s.Upload(ctx, UploadInput{Data: data, Folder: "attachment-test"})
	require.NoError(t, err, "upload ke Cloudinary harus berhasil")
	t.Logf("uploaded public_id=%s", res.PublicID)
	assert.Contains(t, res.PublicID, "internal-test/attachment-test/")
	assert.Equal(t, 700, res.Width)
	assert.Len(t, res.SHA256, 64)

	// Backend harus bisa mengambil file lewat signed URL.
	rc, meta, err := s.Open(ctx, FileRef{PublicID: res.PublicID, ResourceType: "image"})
	require.NoError(t, err, "Open lewat signed URL harus berhasil")
	got := make([]byte, 64)
	n, _ := rc.Read(got)
	rc.Close()
	assert.Greater(t, n, 0, "file harus bisa dibaca")
	t.Logf("download ok: mime=%s size=%d", meta.MimeType, meta.Size)

	// Bersihkan agar tidak menumpuk di akun.
	require.NoError(t, s.Delete(ctx, FileRef{PublicID: res.PublicID, ResourceType: "image"}),
		"hapus aset uji harus berhasil")
}
