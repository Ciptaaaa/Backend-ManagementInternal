package utils

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPasswordPolicy(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		wantErr bool
	}{
		{"valid", "rahasia12345", false},
		{"terlalu pendek", "rahasia1", true},
		{"tanpa angka", "rahasiasaja", true},
		{"tanpa huruf", "1234567890", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			problems := ValidatePasswordPolicy(tt.input)
			assert.Equal(t, tt.wantErr, len(problems) > 0, "problems: %v", problems)
		})
	}
}

func TestHashAndComparePassword(t *testing.T) {
	hash, err := HashPassword("rahasia12345")
	require.NoError(t, err)

	assert.True(t, ComparePassword(hash, "rahasia12345"))
	assert.False(t, ComparePassword(hash, "salah123456"))
}

func TestDummyCompareDoesNotPanic(t *testing.T) {
	assert.NotPanics(t, func() { DummyCompare("apa-saja") })
}

func TestTokenIssueAndParse(t *testing.T) {
	tm := NewTokenManager("0123456789abcdef0123456789abcdef", 15*time.Minute)
	// Token diverifikasi terhadap waktu nyata, jadi ttl tidak boleh 0.
	now := time.Now().UTC()

	token, exp, err := tm.IssueAccess([16]byte{1}, "ADMIN", now)
	require.NoError(t, err)
	assert.WithinDuration(t, now.Add(15*time.Minute), exp, time.Second)

	claims, err := tm.ParseAccess(token)
	require.NoError(t, err)
	assert.Equal(t, "ADMIN", claims.Role)
}

func TestParseAccessRejectsExpiredToken(t *testing.T) {
	tm := NewTokenManager("0123456789abcdef0123456789abcdef", 15*time.Minute)

	token, _, err := tm.IssueAccess([16]byte{1}, "ADMIN", time.Now().UTC().Add(-time.Hour))
	require.NoError(t, err)

	_, err = tm.ParseAccess(token)
	assert.Error(t, err, "token kedaluwarsa harus ditolak")
}

func TestParseAccessRejectsWrongSecret(t *testing.T) {
	tm1 := NewTokenManager("0123456789abcdef0123456789abcdef", 15*time.Minute)
	tm2 := NewTokenManager("fedcba9876543210fedcba9876543210", 15*time.Minute)

	token, _, err := tm1.IssueAccess([16]byte{1}, "ADMIN", time.Now())
	require.NoError(t, err)

	_, err = tm2.ParseAccess(token)
	assert.Error(t, err)
}

func TestRefreshTokenRoundTrip(t *testing.T) {
	raw, hash, err := GenerateRefreshToken()
	require.NoError(t, err)

	assert.NotEmpty(t, raw)
	assert.Len(t, hash, 64, "hash SHA-256 hex harus 64 karakter")
	assert.Equal(t, hash, HashToken(raw))
	assert.NotEqual(t, raw, hash, "raw token tidak boleh sama dengan hash")
}
