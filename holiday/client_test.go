package holiday

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newTestServer mengembalikan server palsu dengan handler yang bisa diatur.
func newTestServer(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)

	c, err := NewClient(ClientConfig{
		BaseURL:  srv.URL + "/api/v1",
		Timeout:  time.Second,
		MaxRetry: 0,
		Client:   srv.Client(),
	})
	require.NoError(t, err)
	return c
}

func validBody() string {
	return `{
		"success": true,
		"data": [
			{"id": 1, "date": "2026-01-01", "name": "Tahun Baru 2026", "type": "national", "description": "Libur nasional"},
			{"id": 2, "date": "2026-03-19", "name": "Cuti Bersama Nyepi", "type": "collective_leave", "description": ""}
		],
		"meta": {"total": 2, "year": 2026}
	}`
}

func TestFetchYear_Success(t *testing.T) {
	c := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Contains(t, r.URL.Path, "/holidays/year/2026")
		assert.Equal(t, "application/json", r.Header.Get("Accept"))
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(validBody()))
	})

	got, err := c.FetchYear(context.Background(), 2026)
	require.NoError(t, err)
	require.Len(t, got, 2)

	assert.Equal(t, "Tahun Baru 2026", got[0].Name)
	assert.Equal(t, TypeNational, got[0].Type)
	assert.Equal(t, "Cuti Bersama Nyepi", got[1].Name)
	assert.Equal(t, TypeCollectiveLeave, got[1].Type)
	assert.Equal(t, 2026, got[0].Date.Year())
}

// Kasus paling berbahaya: API membalas sukses tetapi data kosong.
// Ini tidak boleh dianggap "tidak ada hari libur tahun ini".
func TestFetchYear_EmptyDataIsError(t *testing.T) {
	c := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"success": true, "data": [], "meta": {"total": 0}}`))
	})

	_, err := c.FetchYear(context.Background(), 2026)
	require.Error(t, err)
	assert.True(t, errors.Is(err, ErrEmptyResponse),
		"respons kosong harus menjadi ErrEmptyResponse, bukan sukses")
}

func TestFetchYear_ServerError(t *testing.T) {
	c := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	})

	_, err := c.FetchYear(context.Background(), 2026)
	require.Error(t, err)
}

func TestFetchYear_NotFound(t *testing.T) {
	c := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	})

	_, err := c.FetchYear(context.Background(), 2026)
	require.Error(t, err)
}

func TestFetchYear_InvalidJSON(t *testing.T) {
	c := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`ini bukan json`))
	})

	_, err := c.FetchYear(context.Background(), 2026)
	require.Error(t, err)
}

func TestFetchYear_SuccessFalse(t *testing.T) {
	c := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"success": false, "data": []}`))
	})

	_, err := c.FetchYear(context.Background(), 2026)
	require.Error(t, err)
}

// Entri rusak dilewati, bukan menggagalkan semuanya.
func TestFetchYear_SkipsInvalidEntries(t *testing.T) {
	c := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{
			"success": true,
			"data": [
				{"date": "2026-01-01", "name": "Valid", "type": "national"},
				{"date": "bukan-tanggal", "name": "Tanggal rusak", "type": "national"},
				{"date": "2025-12-25", "name": "Tahun lain", "type": "national"},
				{"date": "2026-02-10", "name": "", "type": "national"}
			]
		}`))
	})

	got, err := c.FetchYear(context.Background(), 2026)
	require.NoError(t, err)
	require.Len(t, got, 1, "hanya entri valid yang dipakai")
	assert.Equal(t, "Valid", got[0].Name)
}

func TestFetchYear_AllInvalidIsError(t *testing.T) {
	c := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"success": true, "data": [{"date": "xx", "name": "", "type": "national"}]}`))
	})

	_, err := c.FetchYear(context.Background(), 2026)
	require.Error(t, err, "tidak ada entri valid harus dianggap gagal")
}

// Duplikat tanggal: NATIONAL diutamakan.
func TestFetchYear_DuplicateDatePrefersNational(t *testing.T) {
	c := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{
			"success": true,
			"data": [
				{"date": "2026-03-19", "name": "Cuti Bersama", "type": "collective_leave"},
				{"date": "2026-03-19", "name": "Nyepi", "type": "national"}
			]
		}`))
	})

	got, err := c.FetchYear(context.Background(), 2026)
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, "Nyepi", got[0].Name)
	assert.Equal(t, TypeNational, got[0].Type)
}

// Tipe tak dikenal dianggap nasional (aman: hari non-kerja).
func TestFetchYear_UnknownTypeDefaultsToNational(t *testing.T) {
	c := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"success": true, "data": [{"date": "2026-05-01", "name": "X", "type": "something_new"}]}`))
	})

	got, err := c.FetchYear(context.Background(), 2026)
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, TypeNational, got[0].Type)
}

func TestFetchYear_SortsByDate(t *testing.T) {
	c := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{
			"success": true,
			"data": [
				{"date": "2026-12-25", "name": "Natal", "type": "national"},
				{"date": "2026-01-01", "name": "Tahun Baru", "type": "national"},
				{"date": "2026-08-17", "name": "Kemerdekaan", "type": "national"}
			]
		}`))
	})

	got, err := c.FetchYear(context.Background(), 2026)
	require.NoError(t, err)
	require.Len(t, got, 3)
	assert.Equal(t, "Tahun Baru", got[0].Name)
	assert.Equal(t, "Kemerdekaan", got[1].Name)
	assert.Equal(t, "Natal", got[2].Name)
}

func TestFetchYear_RetriesOnServerError(t *testing.T) {
	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.Write([]byte(validBody()))
	}))
	defer srv.Close()

	c, err := NewClient(ClientConfig{
		BaseURL:  srv.URL + "/api/v1",
		Timeout:  time.Second,
		MaxRetry: 1,
		Client:   srv.Client(),
	})
	require.NoError(t, err)

	got, err := c.FetchYear(context.Background(), 2026)
	require.NoError(t, err, "percobaan kedua harus berhasil")
	assert.Len(t, got, 2)
	assert.Equal(t, 2, calls)
}

func TestFetchYear_HonorsContextCancellation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(2 * time.Second)
	}))
	defer srv.Close()

	c, err := NewClient(ClientConfig{
		BaseURL: srv.URL + "/api/v1", Timeout: 100 * time.Millisecond, Client: srv.Client(),
	})
	require.NoError(t, err)

	start := time.Now()
	_, err = c.FetchYear(context.Background(), 2026)
	require.Error(t, err)
	assert.Less(t, time.Since(start), time.Second, "timeout harus dipatuhi")
}

func TestNewClient_RejectsInvalidConfig(t *testing.T) {
	_, err := NewClient(ClientConfig{BaseURL: ""})
	assert.Error(t, err)

	_, err = NewClient(ClientConfig{BaseURL: "ftp://contoh"})
	assert.Error(t, err)

	_, err = NewClient(ClientConfig{BaseURL: "http://contoh/api/v1"})
	assert.NoError(t, err)
}

func TestType_Valid(t *testing.T) {
	assert.True(t, TypeNational.Valid())
	assert.True(t, TypeCollectiveLeave.Valid())
	assert.False(t, Type("lainnya").Valid())
}
