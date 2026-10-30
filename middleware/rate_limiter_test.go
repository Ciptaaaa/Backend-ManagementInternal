package middleware_test

import (
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/Ciptaaaa/Backend-ManagementInternal/middleware"
)

func TestRateLimiter_AllowsUpToLimit(t *testing.T) {
	l := middleware.NewIPRateLimiter(3, time.Minute)
	now := time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC)

	for i := 0; i < 3; i++ {
		assert.True(t, l.Allow("ip", now), "request ke-%d harus lolos", i+1)
	}
	assert.False(t, l.Allow("ip", now), "request ke-4 harus ditolak")
}

func TestRateLimiter_WindowResets(t *testing.T) {
	l := middleware.NewIPRateLimiter(2, time.Minute)
	now := time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC)

	l.Allow("ip", now)
	l.Allow("ip", now)
	assert.False(t, l.Allow("ip", now))

	assert.True(t, l.Allow("ip", now.Add(61*time.Second)), "jendela baru harus mengizinkan lagi")
}

func TestRateLimiter_DoesNotGrowUnbounded(t *testing.T) {
	// Kapasitas kecil agar mudah diuji.
	l := middleware.NewIPRateLimiterWithCapacity(5, time.Minute, 100)
	now := time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC)

	// Penyerang mengirim 10.000 key unik dalam satu milidetik.
	for i := 0; i < 10_000; i++ {
		l.Allow("attacker-"+strconv.Itoa(i), now)
	}

	size := l.Size()
	assert.LessOrEqual(t, size, 100, "jumlah key tidak boleh melebihi kapasitas (size=%d)", size)
}

func TestRateLimiter_EvictsExpiredKeysOnSweep(t *testing.T) {
	l := middleware.NewIPRateLimiterWithCapacity(5, time.Minute, 1000)
	start := time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC)

	for i := 0; i < 50; i++ {
		l.Allow("old-"+strconv.Itoa(i), start)
	}
	assert.Equal(t, 50, l.Size())

	// Setelah jendela lewat + interval sweep, key lama harus dibuang
	// walaupun key tersebut tidak pernah dipakai lagi.
	l.Allow("fresh", start.Add(2*time.Minute))
	assert.Less(t, l.Size(), 50, "key kedaluwarsa harus dibersihkan oleh sweep (size=%d)", l.Size())
}

func TestRateLimiter_RejectsWhenCapacityFullAndNoExpiry(t *testing.T) {
	l := middleware.NewIPRateLimiterWithCapacity(5, time.Hour, 3)
	now := time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC)

	assert.True(t, l.Allow("a", now))
	assert.True(t, l.Allow("b", now))
	assert.True(t, l.Allow("c", now))
	// Kapasitas penuh dan belum ada yang kedaluwarsa: fail-closed.
	assert.False(t, l.Allow("d", now), "key baru harus ditolak saat kapasitas penuh")
	assert.Equal(t, 3, l.Size(), "map tidak boleh bertambah")

	// Key yang sudah ada tetap bisa di-limit secara normal.
	assert.True(t, l.Allow("a", now), "key lama tetap dilayani")
}

func TestRateLimiter_KeepsHistoryConsistentAfterReject(t *testing.T) {
	l := middleware.NewIPRateLimiterWithCapacity(2, time.Minute, 10)
	now := time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC)

	l.Allow("ip", now)
	l.Allow("ip", now)
	assert.False(t, l.Allow("ip", now))

	// Reject tidak boleh menambah riwayat sehingga unlock lebih cepat.
	assert.False(t, l.Allow("ip", now.Add(30*time.Second)))
	assert.True(t, l.Allow("ip", now.Add(61*time.Second)))
}
