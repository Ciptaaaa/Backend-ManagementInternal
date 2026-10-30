package services

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCertificateDeadline_TimezoneIndependent(t *testing.T) {
	wib := time.Date(2026, 10, 31, 23, 59, 59, 0, jakarta)
	utcView := wib.UTC()

	t.Run("sebelum deadline diterima", func(t *testing.T) {
		now := time.Date(2026, 10, 31, 12, 0, 0, 0, jakarta)
		assert.False(t, now.After(utcView), "12:00 WIB masih sebelum 23:59:59 WIB")
	})

	t.Run("tepat deadline masih diterima", func(t *testing.T) {
		now := wib
		assert.False(t, now.After(utcView))
	})

	t.Run("setelah deadline ditolak", func(t *testing.T) {
		now := time.Date(2026, 11, 1, 0, 0, 1, 0, jakarta)
		assert.True(t, now.After(utcView), "00:00:01 WIB H+2 sudah lewat")
	})

	t.Run("instant sama walau zona beda", func(t *testing.T) {
		assert.True(t, wib.Equal(utcView), "23:59:59 WIB == 16:59:59 UTC")
	})
}

// endOfDay harus menghasilkan akhir hari pada zona input, bukan UTC.
func TestEndOfDay_UsesInputLocation(t *testing.T) {
	start := time.Date(2026, 11, 9, 0, 0, 0, 0, jakarta)
	due := endOfDay(start)

	assert.Equal(t, 2026, due.Year())
	assert.Equal(t, time.November, due.Month())
	assert.Equal(t, 9, due.Day())
	assert.Equal(t, 23, due.Hour(), "harus 23:59 di zona input")
	assert.Equal(t, 59, due.Minute())
	assert.Equal(t, 59, due.Second())
	assert.Equal(t, jakarta, due.Location())
}

// Deadline terhitung dari tanggal submit (hari ini WIB), bukan dari start_date.
func TestEvaluate_CertificateDueComputedFromSubmissionDay(t *testing.T) {
	holidays := loadedHolidays(2026)
	submittedOn := time.Date(2026, 10, 30, 9, 0, 0, 0, jakarta) // Jumat

	res, err := LeavePolicy{}.Evaluate(EvaluateInput{
		Type:      sickPolicy(),
		StartDate: submittedOn, // sakit hari ini
		EndDate:   submittedOn,
		Now:       submittedOn,
		Holidays:  holidays,
		HasCert:   false,
	})
	require.NoError(t, err)
	require.NotNil(t, res.CertificateDueAt)
	assert.Equal(t, 31, res.CertificateDueAt.Day(), "batas = akhir H+1")
}

func TestEvaluate_CertificateDueNotBasedOnBackdatedStart(t *testing.T) {
	holidays := loadedHolidays(2026)
	yesterday := time.Date(2026, 10, 30, 0, 0, 0, 0, jakarta)
	today := time.Date(2026, 10, 31, 9, 0, 0, 0, jakarta)

	res, err := LeavePolicy{}.Evaluate(EvaluateInput{
		Type:      sickPolicy(),
		StartDate: yesterday,
		EndDate:   today,
		Now:       today,
		Holidays:  holidays,
		HasCert:   true,
	})
	require.NoError(t, err)
	require.NotNil(t, res.CertificateDueAt)
	assert.Equal(t, time.November, res.CertificateDueAt.Month(),
		"deadline dihitung dari hari submit (31 Okt) + 1 = 1 Nov")
	assert.Equal(t, 1, res.CertificateDueAt.Day())
}
