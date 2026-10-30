package storage

import (
	"strings"

	"github.com/google/uuid"
)

// Folder kinds memisahkan jenis lampiran di penyimpanan agar mudah diaudit
// dan dibersihkan per kategori.
const (
	FolderSickNotes      = "sick-notes"
	FolderReimbursements = "reimbursements"
)

// AttachmentFolder menyusun path penyimpanan sesuai ARCHITECTURE 5:
//
//	{env}/users/{user_id}/{kind}/{parent_id}
//
// Contoh: development/users/4e1f.../sick-notes/13f9...
//
// Helper ini satu-satunya tempat yang membentuk path agar struktur tidak
// berbeda antar service.
func AttachmentFolder(env string, userID uuid.UUID, kind string, parentID uuid.UUID) string {
	cleanEnv := sanitizeSegment(env)
	cleanKind := sanitizeSegment(kind)
	parts := make([]string, 0, 5)

	if cleanEnv != "" {
		parts = append(parts, cleanEnv)
	}
	parts = append(parts, "users", userID.String(), cleanKind, parentID.String())

	return strings.Join(parts, "/")
}

// sanitizeSegment membuang karakter yang tidak boleh muncul di path storage
// agar path tidak bisa keluar dari folder yang dimaksud.
func sanitizeSegment(s string) string {
	s = strings.TrimSpace(strings.ToLower(s))
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-', r == '_':
			b.WriteRune(r)
		}
	}
	return b.String()
}
