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
	// Endpoint cuti hanya menerima 1 surat per pengajuan; angka ini menjadi
	// batas atas untuk reimbursement (maks 5 lampiran) di fase berikutnya.
	MaxUploadFiles = 5
	// MultipartOverhead memberi ruang untuk boundary dan header multipart.
	MultipartOverhead = 512 * 1024
	// RequestBodyLimit adalah batas body untuk endpoint upload. Endpoint JSON
	// kecil (login, refresh) memakai batas sendiri yang jauh lebih kecil agar
	// tidak bisa dipakai menghabiskan memori tanpa autentikasi.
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
