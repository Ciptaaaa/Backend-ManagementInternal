package services

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestLoginTracker_LocksAfterMaxAttempts(t *testing.T) {
	now := time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC)
	tr := NewLoginTracker(10, 15*time.Minute)

	for i := 0; i < 9; i++ {
		tr.RegisterFailure("a@x.com", "1.1.1.1", now)
	}
	assert.False(t, tr.IsLocked("a@x.com", "1.1.1.1", now), "belum boleh terkunci di attempt ke-9")

	tr.RegisterFailure("a@x.com", "1.1.1.1", now)
	assert.True(t, tr.IsLocked("a@x.com", "1.1.1.1", now), "harus terkunci di attempt ke-10")
}

func TestLoginTracker_UnlocksAfterLockout(t *testing.T) {
	now := time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC)
	tr := NewLoginTracker(3, 15*time.Minute)

	for i := 0; i < 3; i++ {
		tr.RegisterFailure("a@x.com", "1.1.1.1", now)
	}
	assert.True(t, tr.IsLocked("a@x.com", "1.1.1.1", now))

	assert.True(t, tr.IsLocked("a@x.com", "1.1.1.1", now.Add(14*time.Minute)))
	assert.False(t, tr.IsLocked("a@x.com", "1.1.1.1", now.Add(15*time.Minute)))
}

func TestLoginTracker_IsolatesByIPAndEmail(t *testing.T) {
	now := time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC)
	tr := NewLoginTracker(2, 15*time.Minute)

	tr.RegisterFailure("a@x.com", "1.1.1.1", now)
	tr.RegisterFailure("a@x.com", "1.1.1.1", now)

	assert.True(t, tr.IsLocked("a@x.com", "1.1.1.1", now))
	assert.False(t, tr.IsLocked("a@x.com", "2.2.2.2", now), "IP lain tidak boleh terkunci")
	assert.False(t, tr.IsLocked("b@x.com", "1.1.1.1", now), "email lain tidak boleh terkunci")
}

func TestLoginTracker_ResetOnSuccess(t *testing.T) {
	now := time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC)
	tr := NewLoginTracker(2, 15*time.Minute)

	tr.RegisterFailure("a@x.com", "1.1.1.1", now)
	tr.Reset("a@x.com", "1.1.1.1")
	tr.RegisterFailure("a@x.com", "1.1.1.1", now)

	assert.False(t, tr.IsLocked("a@x.com", "1.1.1.1", now), "counter harus mulai dari nol setelah reset")
}

func TestLoginTracker_CountsResetAfterWindow(t *testing.T) {
	now := time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC)
	tr := NewLoginTracker(2, 15*time.Minute)

	tr.RegisterFailure("a@x.com", "1.1.1.1", now)
	later := now.Add(16 * time.Minute)
	attempts := tr.RegisterFailure("a@x.com", "1.1.1.1", later)

	assert.Equal(t, 1, attempts, "percobaan lama di luar jendela harus diabaikan")
	assert.False(t, tr.IsLocked("a@x.com", "1.1.1.1", later))
}
