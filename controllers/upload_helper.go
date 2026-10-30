package controllers

import (
	"io"
	"mime/multipart"

	"github.com/Ciptaaaa/Backend-ManagementInternal/services"
	"github.com/Ciptaaaa/Backend-ManagementInternal/utils/apperror"
)

const (
	// MaxUploadBytes adalah batas satu file lampiran (PRD 5.3 & 5.5).
	MaxUploadBytes = 5 * 1024 * 1024
	// MaxUploadFiles adalah jumlah lampiran paling banyak dalam satu request.
	MaxUploadFiles = 5
	// MultipartOverhead memberi ruang untuk boundary, header part, dan
	// field non-file. BodyLimit di Fiber v3 bersifat global sehingga angka
	// ini menjadi batas body untuk semua endpoint; batas file individual
	// tetap ditegakkan per file di readUpload.
	MultipartOverhead = 1 * 1024 * 1024
	// RequestBodyLimit adalah batas body request yang dipakai di fiber.Config.
	RequestBodyLimit = MaxUploadBytes*MaxUploadFiles + MultipartOverhead
)

func firstForm(values []string) string {
	if len(values) == 0 {
		return ""
	}
	return values[0]
}

func readUpload(fh *multipart.FileHeader) (*services.FileUpload, error) {
	if fh.Size > MaxUploadBytes {
		return nil, apperror.New("FILE_TOO_LARGE", "Ukuran file maksimal 5 MB", 413)
	}
	f, err := fh.Open()
	if err != nil {
		return nil, apperror.New("STORAGE_ERROR", "Gagal membaca file", 502)
	}
	defer f.Close()

	data, err := io.ReadAll(io.LimitReader(f, MaxUploadBytes+1))
	if err != nil {
		return nil, apperror.New("STORAGE_ERROR", "Gagal membaca file", 502)
	}
	if len(data) > MaxUploadBytes {
		return nil, apperror.New("FILE_TOO_LARGE", "Ukuran file maksimal 5 MB", 413)
	}
	return &services.FileUpload{
		FileName: fh.Filename,
		MimeType: fh.Header.Get("Content-Type"),
		Data:     data,
	}, nil
}
