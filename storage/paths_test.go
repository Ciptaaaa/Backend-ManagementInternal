package storage

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
)

func TestAttachmentFolder_Structure(t *testing.T) {
	userID := uuid.MustParse("4e1f92a9-31a6-41e2-8b16-4f3ca2a43b05")
	leaveID := uuid.MustParse("13f914c5-d95d-4d04-a157-e9bfe27e77bc")

	got := AttachmentFolder("development", userID, FolderSickNotes, leaveID)
	want := "development/users/4e1f92a9-31a6-41e2-8b16-4f3ca2a43b05/sick-notes/13f914c5-d95d-4d04-a157-e9bfe27e77bc"

	assert.Equal(t, want, got)
}

func TestAttachmentFolder_DistinguishesKind(t *testing.T) {
	userID := uuid.New()
	parentID := uuid.New()

	sick := AttachmentFolder("production", userID, FolderSickNotes, parentID)
	reimb := AttachmentFolder("production", userID, FolderReimbursements, parentID)

	assert.NotEqual(t, sick, reimb, "surat sakit dan struk reimbursement harus di folder berbeda")
	assert.Contains(t, sick, "/sick-notes/")
	assert.Contains(t, reimb, "/reimbursements/")
}

func TestAttachmentFolder_SeparatesEnvironment(t *testing.T) {
	userID := uuid.New()
	parentID := uuid.New()

	dev := AttachmentFolder("development", userID, FolderSickNotes, parentID)
	prod := AttachmentFolder("production", userID, FolderSickNotes, parentID)

	assert.NotEqual(t, dev, prod, "file development tidak boleh bercampur dengan production")
	assert.Contains(t, dev, "development/users/")
	assert.Contains(t, prod, "production/users/")
}

func TestAttachmentFolder_EmptyEnvOmitsPrefix(t *testing.T) {
	userID := uuid.New()
	parentID := uuid.New()

	got := AttachmentFolder("", userID, FolderSickNotes, parentID)
	assert.Regexp(t, `^users/[0-9a-f-]{36}/sick-notes/[0-9a-f-]{36}$`, got,
		"tanpa env, path dimulai dari users/")
}

// Env yang berisi karakter aneh tidak boleh menyusup ke path.
func TestAttachmentFolder_SanitizesEnv(t *testing.T) {
	userID := uuid.New()
	parentID := uuid.New()

	got := AttachmentFolder("../EVIL/env", userID, FolderSickNotes, parentID)
	assert.NotContains(t, got, "..", "traversal harus dibuang")
	assert.Contains(t, got, "evilenv/users/",
		"hanya huruf/angka yang disisakan dan tidak ada separator tambahan")
}
