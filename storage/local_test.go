package storage

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newLocal(t *testing.T) *LocalStorage {
	t.Helper()
	s, err := NewLocalStorage(t.TempDir())
	require.NoError(t, err)
	return s
}

func TestLocalStorage_PathTraversalRejected(t *testing.T) {
	s := newLocal(t)
	ctx := context.Background()

	cases := []struct {
		name     string
		publicID string
	}{
		{"parent dir", "../secret.txt"},
		{"nested parent", "users/../../secret.txt"},
		{"absolute path", "/etc/passwd"},
		{"windows absolute", `C:\Windows\win.ini`},
		{"empty", ""},
		{"just dotdot", ".."},
		{"mixed separators", `users\..\..\secret.txt`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := s.Open(ctx, FileRef{PublicID: tc.publicID})
			assert.ErrorIs(t, err, ErrInvalidPublicID, "Open harus menolak %q", tc.publicID)

			err = s.Delete(ctx, FileRef{PublicID: tc.publicID})
			assert.ErrorIs(t, err, ErrInvalidPublicID, "Delete harus menolak %q", tc.publicID)
		})
	}
}

// Pastikan file di luar baseDir tidak bisa dibaca walaupun namanya cocok
// dengan pola yang terlihat sah.
func TestLocalStorage_CannotReadFileOutsideBaseDir(t *testing.T) {
	base := t.TempDir()
	outside := t.TempDir()

	secretPath := filepath.Join(outside, "rahasia.txt")
	require.NoError(t, os.WriteFile(secretPath, []byte("rahasia"), 0o600))

	s, err := NewLocalStorage(base)
	require.NoError(t, err)

	// Coba akses relatif dari base ke folder luar.
	rel, err := filepath.Rel(base, secretPath)
	require.NoError(t, err)

	_, _, err = s.Open(context.Background(), FileRef{PublicID: rel})
	assert.ErrorIs(t, err, ErrInvalidPublicID, "harus ditolak sebelum menyentuh filesystem")
}

func TestLocalStorage_UploadAndOpenWithinBase(t *testing.T) {
	s := newLocal(t)
	ctx := context.Background()

	res, err := s.Upload(ctx, UploadInput{
		FileName: "surat.png",
		Data:     makePNG(t, 700, 700),
		Folder:   "users/u1/sick-notes/r1",
	})
	require.NoError(t, err)
	assert.Contains(t, res.PublicID, "users/u1/sick-notes/r1/")

	rc, meta, err := s.Open(ctx, FileRef{PublicID: res.PublicID})
	require.NoError(t, err)
	defer rc.Close()
	assert.Equal(t, "image/png", meta.MimeType)
	assert.Greater(t, meta.Size, int64(0))
}

func TestLocalStorage_DeleteWithinBase(t *testing.T) {
	s := newLocal(t)
	ctx := context.Background()

	res, err := s.Upload(ctx, UploadInput{Data: makePNG(t, 700, 700), Folder: "users/u1"})
	require.NoError(t, err)

	require.NoError(t, s.Delete(ctx, FileRef{PublicID: res.PublicID}))

	_, _, err = s.Open(ctx, FileRef{PublicID: res.PublicID})
	assert.Error(t, err, "file yang sudah dihapus tidak bisa dibuka")
}

func TestLocalStorage_DeleteMissingFileIsNoop(t *testing.T) {
	s := newLocal(t)
	err := s.Delete(context.Background(), FileRef{PublicID: "users/tidak-ada/file.png"})
	assert.NoError(t, err, "menghapus file yang tidak ada bukan error")
}

func TestLocalStorage_OpenDirectoryRejected(t *testing.T) {
	s := newLocal(t)
	ctx := context.Background()

	_, err := s.Upload(ctx, UploadInput{Data: makePNG(t, 700, 700), Folder: "dir"})
	require.NoError(t, err)

	_, _, err = s.Open(ctx, FileRef{PublicID: "dir"})
	assert.ErrorIs(t, err, ErrInvalidPublicID, "membuka direktori harus ditolak")
}
