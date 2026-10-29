package storage

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func makePNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	img.Set(0, 0, color.White)
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, img))
	return buf.Bytes()
}

func makeJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	img.Set(0, 0, color.White)
	var buf bytes.Buffer
	require.NoError(t, jpeg.Encode(&buf, img, nil))
	return buf.Bytes()
}

func TestValidateImage_AcceptsValidPNG(t *testing.T) {
	data := makePNG(t, 700, 900)
	res, err := ValidateImage(data)
	require.NoError(t, err)
	assert.Equal(t, "image/png", res.MimeType)
	assert.Equal(t, 700, res.Width)
	assert.Equal(t, 900, res.Height)
	assert.Len(t, res.SHA256, 64)
}

func TestValidateImage_AcceptsValidJPEG(t *testing.T) {
	res, err := ValidateImage(makeJPEG(t, 800, 600))
	require.NoError(t, err)
	assert.Equal(t, "image/jpeg", res.MimeType)
}

func TestValidateImage_RejectsTooSmall(t *testing.T) {
	_, err := ValidateImage(makePNG(t, 500, 2000))
	assert.ErrorIs(t, err, ErrImageTooSmall, "sisi terpendek 500 px < 600 px")
}

func TestValidateImage_RejectsTooLargeDimension(t *testing.T) {
	// Lebar 9000 melebihi batas 8000 px; sisi pendek 700 supaya lolos cek minimum.
	_, err := ValidateImage(makePNG(t, 9000, 700))
	assert.ErrorIs(t, err, ErrImageTooLarge)
}

func TestValidateImage_RejectsNonImage(t *testing.T) {
	_, err := ValidateImage([]byte("ini bukan gambar"))
	assert.ErrorIs(t, err, ErrUnsupportedType)
}

func TestValidateImage_RejectsTruncatedFile(t *testing.T) {
	data := makePNG(t, 700, 700)
	truncated := data[:len(data)/3]

	// Header PNG tetap valid, sehingga sniff lolos; decode penuh harus menolak.
	_, err := ValidateImage(truncated)
	assert.Error(t, err, "file terpotong tidak boleh lolos hanya karena sniff header")
}

func TestValidateImage_RejectsPDFDisguised(t *testing.T) {
	_, err := ValidateImage([]byte("%PDF-1.4 fake pdf content"))
	assert.ErrorIs(t, err, ErrUnsupportedType)
}

func TestValidateImage_EmptyFile(t *testing.T) {
	_, err := ValidateImage(nil)
	assert.ErrorIs(t, err, ErrUnsupportedType)
}

func TestValidateImage_HashDependsOnContent(t *testing.T) {
	a, err := ValidateImage(makePNG(t, 700, 700))
	require.NoError(t, err)
	b, err := ValidateImage(makePNG(t, 700, 701))
	require.NoError(t, err)
	assert.NotEqual(t, a.SHA256, b.SHA256, "hash harus berbeda untuk konten berbeda")
}
