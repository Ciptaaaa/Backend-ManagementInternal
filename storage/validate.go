package storage

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"image"
	// Mendaftarkan decoder JPEG/PNG agar image.Decode bisa membaca penuh.
	_ "image/jpeg"
	_ "image/png"
	"net/http"
)

const (
	maxSidePx    = 8000
	maxTotalPx   = 40_000_000
	minSidePx    = 600
	maxFileBytes = 5 * 1024 * 1024
)

// ValidatedImage adalah hasil validasi file sebelum diunggah.
type ValidatedImage struct {
	MimeType string
	Width    int
	Height   int
	Size     int64
	SHA256   string
}

// ValidateImage melakukan validasi berlapis: sniff bytes, decode penuh,
// dimensi minimum/maksimum, lalu hitung hash dari isi file.
func ValidateImage(data []byte) (ValidatedImage, error) {
	if len(data) == 0 {
		return ValidatedImage{}, ErrUnsupportedType
	}
	if len(data) > maxFileBytes {
		return ValidatedImage{}, ErrFileTooLarge
	}

	sniffed := http.DetectContentType(data)
	if sniffed != "image/jpeg" && sniffed != "image/png" {
		return ValidatedImage{}, ErrUnsupportedType
	}

	// Decode penuh, bukan hanya DecodeConfig, agar file terpotong/rusak ditolak.
	cfg, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return ValidatedImage{}, ErrUnsupportedType
	}
	bounds := cfg.Bounds()
	w, h := bounds.Dx(), bounds.Dy()

	if w < minSidePx || h < minSidePx {
		return ValidatedImage{}, ErrImageTooSmall
	}
	if w > maxSidePx || h > maxSidePx || w*h > maxTotalPx {
		return ValidatedImage{}, ErrImageTooLarge
	}

	sum := sha256.Sum256(data)
	return ValidatedImage{
		MimeType: sniffed,
		Width:    w,
		Height:   h,
		Size:     int64(len(data)),
		SHA256:   hex.EncodeToString(sum[:]),
	}, nil
}

// extension menentukan ekstensi dari MIME yang sudah tervalidasi.
func extension(mimeType string) string {
	if mimeType == "image/png" {
		return ".png"
	}
	return ".jpg"
}

func describe(err error) error {
	return fmt.Errorf("storage: %w", err)
}
