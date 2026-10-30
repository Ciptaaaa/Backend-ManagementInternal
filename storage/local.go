package storage

import (
	"context"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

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

// resolve menggabungkan baseDir dengan PublicID dan memastikan hasilnya tetap
// berada di dalam baseDir. PublicID saat ini selalu dibuat aplikasi (UUID),
// tetapi lapisan storage tidak boleh bergantung pada asumsi itu: nilai yang
// tidak valid harus ditolak, bukan diserahkan ke os.Open.
func (l *LocalStorage) resolve(publicID string) (string, error) {
	if publicID == "" {
		return "", ErrInvalidPublicID
	}
	// Tolak separator di awal secara eksplisit: filepath.IsAbs("/etc/passwd")
	// bernilai false di Windows sehingga tidak cukup sebagai satu-satunya cek.
	if strings.HasPrefix(publicID, "/") || strings.HasPrefix(publicID, `\`) {
		return "", ErrInvalidPublicID
	}
	clean := filepath.Clean(filepath.FromSlash(publicID))
	if filepath.IsAbs(clean) ||
		filepath.VolumeName(clean) != "" ||
		clean == ".." ||
		strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", ErrInvalidPublicID
	}
	full := filepath.Join(l.baseDir, clean)

	baseAbs, err := filepath.Abs(l.baseDir)
	if err != nil {
		return "", describe(err)
	}
	fullAbs, err := filepath.Abs(full)
	if err != nil {
		return "", describe(err)
	}
	rel, err := filepath.Rel(baseAbs, fullAbs)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", ErrInvalidPublicID
	}
	return fullAbs, nil
}

func (l *LocalStorage) Upload(ctx context.Context, in UploadInput) (UploadResult, error) {
	img, err := ValidateImage(in.Data)
	if err != nil {
		return UploadResult{}, err
	}

	name := uuid.NewString() + extension(img.MimeType)
	rel := path.Join(in.Folder, name)
	full, err := l.resolve(rel)
	if err != nil {
		return UploadResult{}, err
	}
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
	full, err := l.resolve(ref.PublicID)
	if err != nil {
		return nil, FileMeta{}, err
	}
	f, err := os.Open(full)
	if err != nil {
		return nil, FileMeta{}, describe(err)
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, FileMeta{}, describe(err)
	}
	if info.IsDir() {
		f.Close()
		return nil, FileMeta{}, ErrInvalidPublicID
	}
	return f, FileMeta{MimeType: mimeFromExt(full), Size: info.Size()}, nil
}

func (l *LocalStorage) Delete(ctx context.Context, ref FileRef) error {
	full, err := l.resolve(ref.PublicID)
	if err != nil {
		return err
	}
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
