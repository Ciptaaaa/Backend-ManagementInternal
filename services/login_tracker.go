package services

import (
	"strings"
	"sync"
	"time"
)

type loginKey struct {
	email string
	ip    string
}

type attemptRecord struct {
	count    int
	lastSeen time.Time
	lockedAt time.Time
}

// LoginTracker menyimpan percobaan login di memori. Aman karena aplikasi
// berjalan satu instance (ARCHITECTURE §6); bila multi-instance, ganti ke Redis.
type LoginTracker struct {
	mu      sync.Mutex
	records map[loginKey]*attemptRecord
	max     int
	lockout time.Duration
}

func NewLoginTracker(maxAttempts int, lockout time.Duration) *LoginTracker {
	if maxAttempts < 1 {
		maxAttempts = 10
	}
	if lockout <= 0 {
		lockout = 15 * time.Minute
	}
	return &LoginTracker{
		records: make(map[loginKey]*attemptRecord),
		max:     maxAttempts,
		lockout: lockout,
	}
}

func (t *LoginTracker) key(email, ip string) loginKey {
	return loginKey{email: strings.ToLower(strings.TrimSpace(email)), ip: ip}
}

func (t *LoginTracker) RegisterFailure(email, ip string, now time.Time) int {
	t.mu.Lock()
	defer t.mu.Unlock()

	k := t.key(email, ip)
	rec, ok := t.records[k]
	if !ok || now.Sub(rec.lastSeen) > t.lockout {
		rec = &attemptRecord{}
		t.records[k] = rec
	}
	rec.count++
	rec.lastSeen = now
	if rec.count >= t.max && rec.lockedAt.IsZero() {
		rec.lockedAt = now
	}
	return rec.count
}

func (t *LoginTracker) IsLocked(email, ip string, now time.Time) bool {
	t.mu.Lock()
	defer t.mu.Unlock()

	rec, ok := t.records[t.key(email, ip)]
	if !ok || rec.lockedAt.IsZero() {
		return false
	}
	if now.Sub(rec.lockedAt) >= t.lockout {
		delete(t.records, t.key(email, ip))
		return false
	}
	return true
}

func (t *LoginTracker) Reset(email, ip string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.records, t.key(email, ip))
}
