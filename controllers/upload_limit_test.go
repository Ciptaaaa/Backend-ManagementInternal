package controllers

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// Regresi: BodyLimit global sebelumnya 1 MB sehingga upload surat dokter
// berukuran 2 MB ditolak sebelum sempat divalidasi, padahal kontrak
// mengizinkan 5 MB per file.
func TestRequestBodyLimit_CoversPlannedUpload(t *testing.T) {
	assert.GreaterOrEqual(t, RequestBodyLimit, MaxUploadBytes,
		"body limit harus minimal sebesar batas satu file")

	// Satu file 5 MB + overhead harus lolos.
	assert.Greater(t, RequestBodyLimit, MaxUploadBytes,
		"harus ada ruang untuk boundary dan header multipart")

	// Lima file 5 MB (batas maksimal) juga harus tertampung.
	assert.GreaterOrEqual(t, RequestBodyLimit, MaxUploadBytes*MaxUploadFiles)
}

func TestRequestBodyLimit_IsBounded(t *testing.T) {
	// Naik dari 1 MB, tapi tidak boleh tak terbatas.
	assert.LessOrEqual(t, RequestBodyLimit, 32*1024*1024,
		"body limit tidak boleh terlalu besar agar memori aman")
}
