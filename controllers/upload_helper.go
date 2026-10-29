package controllers

import (
	"io"
	"mime/multipart"

	"github.com/Ciptaaaa/Backend-ManagementInternal/services"
	"github.com/Ciptaaaa/Backend-ManagementInternal/utils/apperror"
)

// maxUploadBytes membatasi file yang dibaca ke memori sebelum divalidasi ulang
// oleh lapisan storage (5 MB sesuai PRD).
const maxUploadBytes = 5 * 1024 * 1024

func firstForm(values []string) string {
	if len(values) == 0 {
		return ""
	}
	return values[0]
}

func readUpload(fh *multipart.FileHeader) (*services.FileUpload, error) {
	if fh.Size > maxUploadBytes {
		return nil, apperror.New("FILE_TOO_LARGE", "Ukuran file maksimal 5 MB", 413)
	}
	f, err := fh.Open()
	if err != nil {
		return nil, apperror.New("STORAGE_ERROR", "Gagal membaca file", 502)
	}
	defer f.Close()

	data, err := io.ReadAll(io.LimitReader(f, maxUploadBytes+1))
	if err != nil {
		return nil, apperror.New("STORAGE_ERROR", "Gagal membaca file", 502)
	}
	if len(data) > maxUploadBytes {
		return nil, apperror.New("FILE_TOO_LARGE", "Ukuran file maksimal 5 MB", 413)
	}
	return &services.FileUpload{
		FileName: fh.Filename,
		MimeType: fh.Header.Get("Content-Type"),
		Data:     data,
	}, nil
}
