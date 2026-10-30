package holiday

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Uji nyata ke API Indonesia. Dilewati bila HOLIDAY_API_KEY tidak diset.
// Memakai 2 kredit per request, jadi test ini sengaja hanya 1 tahun.
func TestAPIIndonesia_LiveFetch2026(t *testing.T) {
	key := os.Getenv("HOLIDAY_API_KEY")
	if key == "" {
		t.Skip("HOLIDAY_API_KEY tidak diset; test live dilewati")
	}

	c, err := NewAPIIndonesiaClient(APIIndonesiaConfig{
		BaseURL:  "https://use.apiindonesia.id",
		APIKey:   key,
		Timeout:  20 * time.Second,
		MaxRetry: 0,
	})
	require.NoError(t, err)

	got, err := c.FetchYear(context.Background(), 2026)
	require.NoError(t, err, "fetch 2026 harus berhasil")

	assert.GreaterOrEqual(t, len(got), 20, "hari libur 2026 harus lengkap")

	var national, collective int
	for _, h := range got {
		switch h.Type {
		case TypeNational:
			national++
		case TypeCollectiveLeave:
			collective++
		}
		assert.NotEmpty(t, h.Name)
		assert.Equal(t, 2026, h.Date.Year())
	}

	t.Logf("2026: total=%d nasional=%d cuti_bersama=%d", len(got), national, collective)
	assert.Greater(t, national, 0)
	assert.Greater(t, collective, 0, "harus ada cuti bersama")

	// Pastikan hari libur keagamaan besar ikut terbaca.
	names := make(map[string]bool, len(got))
	for _, h := range got {
		names[h.Name] = true
	}
	found := 0
	for name := range names {
		if containsAny(name, "Idul Fitri", "Natal", "Nyepi", "Imlek") {
			found++
		}
	}
	assert.GreaterOrEqual(t, found, 3, "hari libur keagamaan besar harus ada")
}

func containsAny(s string, subs ...string) bool {
	for _, sub := range subs {
		if len(sub) > 0 && len(s) >= len(sub) {
			for i := 0; i+len(sub) <= len(s); i++ {
				if s[i:i+len(sub)] == sub {
					return true
				}
			}
		}
	}
	return false
}
