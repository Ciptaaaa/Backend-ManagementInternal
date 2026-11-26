package middleware_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Ciptaaaa/Backend-ManagementInternal/middleware"
	"github.com/Ciptaaaa/Backend-ManagementInternal/utils"
)

// storeFake meniru hitungan bersama antar-instance.
type storeFake struct {
	mu     sync.Mutex
	hits   map[string]int
	fail   bool
	sweeps int
}

func newStoreFake() *storeFake { return &storeFake{hits: map[string]int{}} }

func (s *storeFake) Hit(_ context.Context, scope, key string, _ time.Duration) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail {
		return 0, errors.New("db down")
	}
	s.hits[scope+"|"+key]++
	return s.hits[scope+"|"+key], nil
}

func (s *storeFake) Sweep(context.Context, time.Time) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sweeps++
	return 0, nil
}

func quietLogger() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func fixedClock(now time.Time) *utils.FakeClock { return &utils.FakeClock{T: now} }

// Regresi P3: dua instance yang berbagi store harus memakai SATU hitungan.
// Dulu tiap instance punya map sendiri sehingga batas efektif menjadi 2x.
func TestSharedLimiter_TwoInstancesShareBudget(t *testing.T) {
	store := newStoreFake()
	clock := fixedClock(time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC))

	instanceA := middleware.NewSharedLimiter(middleware.NewIPRateLimiter(3, time.Minute), store, clock, time.Minute, quietLogger())
	instanceB := middleware.NewSharedLimiter(middleware.NewIPRateLimiter(3, time.Minute), store, clock, time.Minute, quietLogger())

	ctx := context.Background()
	// 3 percobaan dari instance bergantian harus tetap dihitung 3.
	assert.True(t, instanceA.Allow(ctx, "login", "1.2.3.4|a@x"))
	assert.True(t, instanceB.Allow(ctx, "login", "1.2.3.4|a@x"))
	assert.True(t, instanceA.Allow(ctx, "login", "1.2.3.4|a@x"))
	// Percobaan ke-4 ditolak walau dilayani instance lain.
	assert.False(t, instanceB.Allow(ctx, "login", "1.2.3.4|a@x"),
		"percobaan ke-4 harus ditolak oleh instance mana pun")
}

func TestSharedLimiter_KeyAndScopeAreSeparated(t *testing.T) {
	store := newStoreFake()
	clock := fixedClock(time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC))
	l := middleware.NewSharedLimiter(middleware.NewIPRateLimiter(1, time.Minute), store, clock, time.Minute, quietLogger())
	ctx := context.Background()

	assert.True(t, l.Allow(ctx, "login", "1.1.1.1|a@x"))
	assert.False(t, l.Allow(ctx, "login", "1.1.1.1|a@x"))
	assert.True(t, l.Allow(ctx, "login", "1.1.1.1|b@x"), "akun lain tidak boleh terkunci")
	assert.True(t, l.Allow(ctx, "login", "2.2.2.2|a@x"), "IP lain tidak boleh terkunci")
	assert.True(t, l.Allow(ctx, "refresh", "1.1.1.1|a@x"), "scope berbeda punya kuota sendiri")
}

// Saat store bermasalah, batas per proses tetap berlaku dan kegagalan dicatat
// (tidak diam-diam membuka akses penuh).
func TestSharedLimiter_StoreFailureKeepsLocalLimit(t *testing.T) {
	store := newStoreFake()
	store.fail = true
	clock := fixedClock(time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC))
	l := middleware.NewSharedLimiter(middleware.NewIPRateLimiter(2, time.Minute), store, clock, time.Minute, quietLogger())
	ctx := context.Background()

	assert.True(t, l.Allow(ctx, "ip", "9.9.9.9"))
	assert.True(t, l.Allow(ctx, "ip", "9.9.9.9"))
	assert.False(t, l.Allow(ctx, "ip", "9.9.9.9"), "limiter memori tetap menolak")
}

func TestSharedLimiter_SweepDelegates(t *testing.T) {
	store := newStoreFake()
	clock := fixedClock(time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC))
	l := middleware.NewSharedLimiter(middleware.NewIPRateLimiter(5, time.Minute), store, clock, time.Minute, quietLogger())
	l.Sweep(context.Background())

	store.mu.Lock()
	defer store.mu.Unlock()
	require.Equal(t, 1, store.sweeps)
}

func TestSharedLimiter_NilStoreUsesLocalOnly(t *testing.T) {
	clock := fixedClock(time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC))
	l := middleware.NewSharedLimiter(middleware.NewIPRateLimiter(1, time.Minute), nil, clock, time.Minute, quietLogger())
	ctx := context.Background()

	assert.True(t, l.Allow(ctx, "ip", "8.8.8.8"))
	assert.False(t, l.Allow(ctx, "ip", "8.8.8.8"))
	l.Sweep(ctx) // tidak panic tanpa store
}
