package repository

import (
	"strings"
)

// ErrDuplicateDate menandai tanggal hari libur yang sudah ada.
var ErrDuplicateDate = errDuplicateDate{}

type errDuplicateDate struct{}

func (errDuplicateDate) Error() string { return "tanggal hari libur sudah terdaftar" }

// ErrDuplicateEmail menandai email user yang sudah dipakai.
var ErrDuplicateEmail = errDuplicateEmail{}

type errDuplicateEmail struct{}

func (errDuplicateEmail) Error() string { return "email sudah terdaftar" }

// isUniqueViolation memeriksa error PostgreSQL SQLSTATE 23505 pada constraint
// tertentu. Dipakai agar service bisa mengembalikan 409 alih-alih 500.
func isUniqueViolation(err error, constraint string) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	if !strings.Contains(msg, "23505") && !strings.Contains(msg, "duplicate key value") {
		return false
	}
	return constraint == "" || strings.Contains(msg, constraint)
}
