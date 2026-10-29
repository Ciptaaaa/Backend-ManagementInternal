package utils

import (
	"fmt"
	"regexp"
	"unicode"

	"golang.org/x/crypto/bcrypt"
)

const bcryptCost = 12

var (
	hasLetter = regexp.MustCompile(`[A-Za-z]`)
	hasDigit  = regexp.MustCompile(`[0-9]`)
)

func HashPassword(plain string) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(plain), bcryptCost)
	if err != nil {
		return "", fmt.Errorf("hash password: %w", err)
	}
	return string(hash), nil
}

func ComparePassword(hash, plain string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(plain)) == nil
}

// dummyHash dipakai saat email tidak ditemukan agar waktu respons setara
// dan penyerang tidak bisa mengukur apakah email terdaftar.
var dummyHash = "$2a$12$LQv3c1yqBWVHxkd0LHAkCOYz6TtxMQJqhN8/LewdBPj4J/HS.iK2i"

func DummyCompare(plain string) {
	_ = bcrypt.CompareHashAndPassword([]byte(dummyHash), []byte(plain))
}

func ValidatePasswordPolicy(p string) []string {
	var problems []string
	if len(p) < 10 {
		problems = append(problems, "password minimal 10 karakter")
	}
	if !hasLetter.MatchString(p) {
		problems = append(problems, "password harus mengandung huruf")
	}
	if !hasDigit.MatchString(p) {
		problems = append(problems, "password harus mengandung angka")
	}
	if len(p) > 72 {
		// bcrypt memotong input di 72 byte.
		problems = append(problems, "password maksimal 72 karakter")
	}
	return problems
}

func HasControlChars(s string) bool {
	for _, r := range s {
		if unicode.IsControl(r) {
			return true
		}
	}
	return false
}
