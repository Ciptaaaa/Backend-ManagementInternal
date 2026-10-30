package storage

import (
	"context"
	"errors"
	"io"
)

var (
	ErrUnsupportedType = errors.New("unsupported file type")
	ErrImageTooSmall   = errors.New("image too small")
	ErrImageTooLarge   = errors.New("image too large")
	ErrFileTooLarge    = errors.New("file too large")
	ErrInvalidPublicID = errors.New("invalid storage public id")
)

type FileRef struct {
	PublicID     string
	ResourceType string
}

type UploadInput struct {
	FileName string
	MimeType string
	Data     []byte
	// Folder menentukan prefix public_id, mis. "users/<id>/sick-notes/<req>".
	Folder string
}

type UploadResult struct {
	PublicID     string
	ResourceType string
	SizeBytes    int64
	Width        int
	Height       int
	SHA256       string
	MimeType     string
}

type FileMeta struct {
	MimeType string
	Size     int64
}

type FileStorage interface {
	Upload(ctx context.Context, in UploadInput) (UploadResult, error)
	Open(ctx context.Context, ref FileRef) (io.ReadCloser, FileMeta, error)
	Delete(ctx context.Context, ref FileRef) error
}
