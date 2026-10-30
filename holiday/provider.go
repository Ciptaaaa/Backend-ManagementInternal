// Package holiday mengambil data hari libur nasional dan cuti bersama dari
// Holiday API Indonesia (github.com/ilramdhan/holidayApi).
//
// Layanan itu di-host sendiri karena endpoint publiknya belum tersedia stabil.
// Paket ini hanya bertugas mengambil dan memvalidasi bentuk data; penyimpanan
// dan kebijakan override ada di service.
package holiday

import (
	"context"
	"time"
)

// Type adalah jenis hari libur dari API.
type Type string

const (
	TypeNational        Type = "national"
	TypeCollectiveLeave Type = "collective_leave"
)

// Valid memastikan nilai hanya salah satu dari yang dikenal.
func (t Type) Valid() bool {
	return t == TypeNational || t == TypeCollectiveLeave
}

// ExternalHoliday adalah satu entri hari libur dari API.
type ExternalHoliday struct {
	Date        time.Time
	Name        string
	Type        Type
	Description string
}

// Provider mengambil data hari libur satu tahun.
//
// Implementasi wajib:
//   - menghormati context (timeout dikelola pemanggil)
//   - mengembalikan error bila respons tidak valid atau kosong
//   - tidak pernah membuat data jika sumber gagal
type Provider interface {
	FetchYear(ctx context.Context, year int) ([]ExternalHoliday, error)
}

// ErrEmptyResponse menandai API mengembalikan sukses tanpa data. Kondisi ini
// HARUS dianggap gagal: respons kosong tidak boleh menghapus cache lokal,
// karena perhitungan hari kerja akan salah dan potongan cuti tidak direkalkulasi.
var ErrEmptyResponse = errEmptyResponse{}

type errEmptyResponse struct{}

func (errEmptyResponse) Error() string {
	return "holiday api mengembalikan data kosong"
}
