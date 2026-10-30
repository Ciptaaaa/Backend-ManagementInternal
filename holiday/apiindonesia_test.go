package holiday

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newAPITestClient(t *testing.T, handler http.HandlerFunc) (*APIIndonesiaClient, *httptest.Server) {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)

	c, err := NewAPIIndonesiaClient(APIIndonesiaConfig{
		BaseURL:  srv.URL,
		APIKey:   "aip_live_test",
		Timeout:  time.Second,
		MaxRetry: 0,
		Client:   srv.Client(),
	})
	require.NoError(t, err)
	return c, srv
}

// Fixture meniru bentuk respons API Indonesia untuk 2026.
func apiFixture() string {
	return `{
		"data": [
			{"id":"hol_2026_001","date":"2026-01-01","name":"Tahun Baru 2026 Masehi","type":"nasional","is_joint_leave":0,"description":null,"year":2026,"is_active":1},
			{"id":"hol_2026_002","date":"2026-01-16","name":"Isra Mikraj Nabi Muhammad SAW","type":"keagamaan","is_joint_leave":0,"description":null,"year":2026,"is_active":1},
			{"id":"hol_2026_004","date":"2026-02-16","name":"Cuti Bersama Tahun Baru Imlek","type":"cuti_bersama","is_joint_leave":1,"description":null,"year":2026,"is_active":1},
			{"id":"hol_2026_005","date":"2026-02-17","name":"Tahun Baru Imlek 2577","type":"keagamaan","is_joint_leave":0,"description":null,"year":2026,"is_active":1}
		]
	}`
}

func TestAPIIndonesia_SendsAPIKeyAndYear(t *testing.T) {
	var gotKey, gotYear string
	c, _ := newAPITestClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotKey = r.Header.Get("x-api-key")
		gotYear = r.URL.Query().Get("tahun")
		assert.Equal(t, "/api/v1/libur", r.URL.Path)
		w.Write([]byte(apiFixture()))
	})

	_, err := c.FetchYear(context.Background(), 2026)
	require.NoError(t, err)
	assert.Equal(t, "aip_live_test", gotKey, "API key wajib dikirim di header x-api-key")
	assert.Equal(t, "2026", gotYear)
}

// Inti kebijakan: type 'keagamaan' juga hari libur nasional.
// Jika dianggap hari kerja, cuti akan memotong kuota lebih banyak.
func TestAPIIndonesia_KeagamaanIsNonWorkingDay(t *testing.T) {
	c, _ := newAPITestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(apiFixture()))
	})

	got, err := c.FetchYear(context.Background(), 2026)
	require.NoError(t, err)

	byName := map[string]ExternalHoliday{}
	for _, h := range got {
		byName[h.Name] = h
	}

	isra, ok := byName["Isra Mikraj Nabi Muhammad SAW"]
	require.True(t, ok, "entri keagamaan harus ada")
	assert.Equal(t, TypeNational, isra.Type,
		"keagamaan harus dipetakan ke NATIONAL agar dianggap non-kerja")

	imlek, ok := byName["Tahun Baru Imlek 2577"]
	require.True(t, ok)
	assert.Equal(t, TypeNational, imlek.Type)
}

func TestAPIIndonesia_CutiBersamaMappedToCollectiveLeave(t *testing.T) {
	c, _ := newAPITestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(apiFixture()))
	})

	got, err := c.FetchYear(context.Background(), 2026)
	require.NoError(t, err)

	for _, h := range got {
		if strings.Contains(h.Name, "Cuti Bersama") {
			assert.Equal(t, TypeCollectiveLeave, h.Type,
				"cuti bersama harus dipetakan ke COLLECTIVE_LEAVE")
			return
		}
	}
	t.Fatal("entri cuti bersama tidak ditemukan")
}

// is_joint_leave=1 menjadi penentu utama, walau type-nya lain.
func TestAPIIndonesia_JointLeaveFlagWins(t *testing.T) {
	c, _ := newAPITestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"data":[{"date":"2026-03-18","name":"Cuti Bersama Nyepi","type":"nasional","is_joint_leave":1,"is_active":1}]}`))
	})

	got, err := c.FetchYear(context.Background(), 2026)
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, TypeCollectiveLeave, got[0].Type,
		"is_joint_leave=1 harus menang atas string type")
}

func TestAPIIndonesia_ParsesDateWithoutTimezone(t *testing.T) {
	c, _ := newAPITestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"data":[{"date":"2026-08-17","name":"Kemerdekaan","type":"nasional","is_active":1}]}`))
	})

	got, err := c.FetchYear(context.Background(), 2026)
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, 2026, got[0].Date.Year())
	assert.Equal(t, time.August, got[0].Date.Month())
	assert.Equal(t, 17, got[0].Date.Day())
}

func TestAPIIndonesia_SkipsInactiveAndForeignYear(t *testing.T) {
	c, _ := newAPITestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"data":[
			{"date":"2026-01-01","name":"Aktif","type":"nasional","is_active":1},
			{"date":"2026-02-02","name":"Nonaktif","type":"nasional","is_active":0},
			{"date":"2025-12-25","name":"Tahun lain","type":"nasional","is_active":1}
		]}`))
	})

	got, err := c.FetchYear(context.Background(), 2026)
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, "Aktif", got[0].Name)
}

func TestAPIIndonesia_EmptyDataIsError(t *testing.T) {
	c, _ := newAPITestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"data":[]}`))
	})

	_, err := c.FetchYear(context.Background(), 2026)
	require.Error(t, err)
	assert.ErrorIs(t, err, ErrEmptyResponse,
		"data kosong tidak boleh menghapus cache lokal")
}

func TestAPIIndonesia_UnauthorizedNotRetried(t *testing.T) {
	var calls int
	c, _ := newAPITestClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(http.StatusUnauthorized)
		w.Write([]byte(`{"error":{"code":"INVALID_API_KEY","message":"API key tidak valid"}}`))
	})

	_, err := c.FetchYear(context.Background(), 2026)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "401")
	assert.Equal(t, 1, calls, "401 tidak boleh diretry")
}

func TestAPIIndonesia_QuotaExceededNotRetried(t *testing.T) {
	var calls int
	c, _ := newAPITestClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(http.StatusPaymentRequired)
		w.Write([]byte(`{"error":{"code":"INSUFFICIENT_CREDITS","message":"Saldo habis"}}`))
	})

	_, err := c.FetchYear(context.Background(), 2026)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "402")
	assert.Equal(t, 1, calls, "402 tidak boleh diretry")
}

func TestAPIIndonesia_ServerErrorRetried(t *testing.T) {
	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.Write([]byte(apiFixture()))
	}))
	defer srv.Close()

	c, err := NewAPIIndonesiaClient(APIIndonesiaConfig{
		BaseURL: srv.URL, APIKey: "k", Timeout: time.Second, MaxRetry: 1, Client: srv.Client(),
	})
	require.NoError(t, err)

	got, err := c.FetchYear(context.Background(), 2026)
	require.NoError(t, err)
	assert.Len(t, got, 4)
	assert.Equal(t, 2, calls)
}

func TestAPIIndonesia_ErrorEnvelopeHandled(t *testing.T) {
	c, _ := newAPITestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"error":{"code":"VALIDATION_ERROR","message":"tahun wajib diisi"}}`))
	})

	_, err := c.FetchYear(context.Background(), 2026)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "VALIDATION_ERROR")
}

func TestNewAPIIndonesiaClient_RequiresAPIKey(t *testing.T) {
	_, err := NewAPIIndonesiaClient(APIIndonesiaConfig{BaseURL: "https://use.apiindonesia.id"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "API_KEY")
}

func TestNewAPIIndonesiaClient_DefaultBaseURL(t *testing.T) {
	c, err := NewAPIIndonesiaClient(APIIndonesiaConfig{APIKey: "k"})
	require.NoError(t, err)
	assert.Equal(t, defaultAPIIndonesiaBaseURL, c.baseURL.String())
}

func TestAPIIndonesia_DescriptionNullableHandled(t *testing.T) {
	c, _ := newAPITestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"data":[
			{"date":"2026-01-01","name":"A","type":"nasional","description":null,"is_active":1},
			{"date":"2026-01-02","name":"B","type":"nasional","description":"ada isi","is_active":1}
		]}`))
	})

	got, err := c.FetchYear(context.Background(), 2026)
	require.NoError(t, err)
	require.Len(t, got, 2)
	assert.Equal(t, "", got[0].Description)
	assert.Equal(t, "ada isi", got[1].Description)
}
