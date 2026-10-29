package storage

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/google/uuid"
)

// LocalStorage menyimpan file di disk. Dipakai untuk development dan test
// karena tidak butuh kredensial cloud; produksi memakai Cloudinary.
type LocalStorage struct {
	baseDir string
}

func NewLocalStorage(baseDir string) (*LocalStorage, error) {
	if err := os.MkdirAll(baseDir, 0o750); err != nil {
		return nil, fmt.Errorf("create storage dir: %w", err)
	}
	return &LocalStorage{baseDir: baseDir}, nil
}

func (l *LocalStorage) Upload(ctx context.Context, in UploadInput) (UploadResult, error) {
	img, err := ValidateImage(in.Data)
	if err != nil {
		return UploadResult{}, err
	}

	name := uuid.NewString() + extension(img.MimeType)
	rel := filepath.Join(in.Folder, name)
	full := filepath.Join(l.baseDir, rel)
	if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
		return UploadResult{}, describe(err)
	}
	if err := os.WriteFile(full, in.Data, 0o600); err != nil {
		return UploadResult{}, describe(err)
	}

	return UploadResult{
		PublicID:     rel,
		ResourceType: "image",
		SizeBytes:    img.Size,
		Width:        img.Width,
		Height:       img.Height,
		SHA256:       img.SHA256,
		MimeType:     img.MimeType,
	}, nil
}

func (l *LocalStorage) Open(ctx context.Context, ref FileRef) (io.ReadCloser, FileMeta, error) {
	full := filepath.Join(l.baseDir, ref.PublicID)
	f, err := os.Open(full)
	if err != nil {
		return nil, FileMeta{}, describe(err)
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, FileMeta{}, describe(err)
	}
	return f, FileMeta{MimeType: mimeFromExt(full), Size: info.Size()}, nil
}

func (l *LocalStorage) Delete(ctx context.Context, ref FileRef) error {
	full := filepath.Join(l.baseDir, ref.PublicID)
	if err := os.Remove(full); err != nil && !os.IsNotExist(err) {
		return describe(err)
	}
	return nil
}

func mimeFromExt(path string) string {
	if filepath.Ext(path) == ".png" {
		return "image/png"
	}
	return "image/jpeg"
}
