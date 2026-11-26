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
	// Tolak separator di awal, backslash, dan prefix drive Windows di semua OS
	// agar path traversal gaya Windows juga ditolak saat berjalan di Linux.
	if strings.HasPrefix(publicID, "/") ||
		strings.Contains(publicID, `\`) ||
		(len(publicID) >= 2 && publicID[1] == ':') {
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

// openRoot membuka baseDir sebagai os.Root sehingga operasi file tidak bisa
// keluar dari direktori itu, termasuk lewat symlink. Pertahanan ini berlapis
// dengan validasi string di resolve().
func (l *LocalStorage) openRoot() (*os.Root, error) {
	root, err := os.OpenRoot(l.baseDir)
	if err != nil {
		return nil, describe(err)
	}
	return root, nil
}

// toRootPath mengubah PublicID yang sudah divalidasi menjadi path relatif
// terhadap baseDir (selalu memakai pemisah "/" sesuai konvensi os.Root).
func toRootPath(publicID string) string {
	return filepath.ToSlash(filepath.Clean(filepath.FromSlash(publicID)))
}

func (l *LocalStorage) Upload(ctx context.Context, in UploadInput) (UploadResult, error) {
	img, err := ValidateImage(in.Data)
	if err != nil {
		return UploadResult{}, err
	}

	name := uuid.NewString() + extension(img.MimeType)
	rel := path.Join(in.Folder, name)
	if _, err := l.resolve(rel); err != nil {
		return UploadResult{}, err
	}

	root, err := l.openRoot()
	if err != nil {
		return UploadResult{}, err
	}
	defer root.Close()

	clean := toRootPath(rel)
	if dir := path.Dir(clean); dir != "." {
		if err := root.MkdirAll(dir, 0o750); err != nil {
			return UploadResult{}, describe(err)
		}
	}
	if err := root.WriteFile(clean, in.Data, 0o600); err != nil {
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
	if _, err := l.resolve(ref.PublicID); err != nil {
		return nil, FileMeta{}, err
	}

	root, err := l.openRoot()
	if err != nil {
		return nil, FileMeta{}, err
	}

	clean := toRootPath(ref.PublicID)
	f, err := root.Open(clean)
	if err != nil {
		root.Close()
		return nil, FileMeta{}, describe(err)
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		root.Close()
		return nil, FileMeta{}, describe(err)
	}
	if info.IsDir() {
		f.Close()
		root.Close()
		return nil, FileMeta{}, ErrInvalidPublicID
	}
	// root harus hidup selama file dibaca.
	return &rootedFile{File: f, root: root}, FileMeta{
		MimeType: mimeFromExt(clean), Size: info.Size(),
	}, nil
}

// rootedFile menutup os.Root bersama file descriptor-nya.
type rootedFile struct {
	*os.File
	root *os.Root
}

func (r *rootedFile) Close() error {
	errFile := r.File.Close()
	errRoot := r.root.Close()
	if errFile != nil {
		return errFile
	}
	return errRoot
}

func (l *LocalStorage) Delete(ctx context.Context, ref FileRef) error {
	if _, err := l.resolve(ref.PublicID); err != nil {
		return err
	}

	root, err := l.openRoot()
	if err != nil {
		return err
	}
	defer root.Close()

	if err := root.Remove(toRootPath(ref.PublicID)); err != nil && !os.IsNotExist(err) {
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
