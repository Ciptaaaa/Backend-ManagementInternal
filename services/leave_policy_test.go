package services

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var jakarta = mustLoadLocation()

func mustLoadLocation() *time.Location {
	loc, err := time.LoadLocation("Asia/Jakarta")
	if err != nil {
		panic(err)
	}
	return loc
}

// helper membangun tanggal pada zona WIB.
func d(year int, month time.Month, dayOfMonth int) time.Time {
	return time.Date(year, month, dayOfMonth, 0, 0, 0, 0, jakarta)
}

func loadedHolidays(year int, dates ...time.Time) *HolidaySet {
	h := NewHolidaySet()
	h.MarkYearLoaded(year)
	for _, dt := range dates {
		h.Add(dt)
	}
	return h
}

func annualPolicy(minNotice int) LeaveTypePolicy {
	q := 12
	return LeaveTypePolicy{
		Code:             "ANNUAL",
		AnnualQuotaDays:  &q,
		MaxConsecWithout: 3,
		MaxConsecWith:    nil,
		AllowAttachment:  false,
		DeductsQuota:     true,
		BackdateDays:     0,
		MaxAdvanceDays:   nil,
		MinNoticeDays:    minNotice,
	}
}

func sickPolicy() LeaveTypePolicy {
	with := 7
	advance := 0
	return LeaveTypePolicy{
		Code:                "SICK",
		AnnualQuotaDays:     nil,
		MaxConsecWithout:    3,
		MaxConsecWith:       &with,
		AllowAttachment:     true,
		DeductsQuota:        true,
		CertificateGraceDay: 1,
		BackdateDays:        1,
		MaxAdvanceDays:      &advance,
		MinNoticeDays:       0,
	}
}

// Senin 5 Jan 2026.
var monday = d(2026, time.January, 5)

func TestEvaluate_WorkingDays(t *testing.T) {
	holidays := loadedHolidays(2026)
	// Batas beruntun dimatikan agar test ini hanya mengukur hitungan hari kerja.
	policy := annualPolicy(0)
	policy.MaxConsecWithout = 100

	tests := []struct {
		name  string
		start time.Time
		end   time.Time
		want  int
	}{
		{"satu hari kerja", d(2026, 1, 12), d(2026, 1, 12), 1},
		{"lima hari kerja", d(2026, 1, 12), d(2026, 1, 16), 5},
		{"termasuk akhir pekan", d(2026, 1, 12), d(2026, 1, 18), 5},
		{"seluruh akhir pekan", d(2026, 1, 17), d(2026, 1, 18), 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := LeavePolicy{Type: policy}.Evaluate(EvaluateInput{
				Type: policy, StartDate: tt.start, EndDate: tt.end,
				Now: tt.start.AddDate(0, 0, -7), Holidays: holidays,
			})
			if tt.want == 0 {
				assert.ErrorIs(t, err, ErrNoWorkingDays)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got.TotalDays)
		})
	}
}

func TestEvaluate_HolidayDoesNotCountAsWorkingDay(t *testing.T) {
	// Kamis 1 Jan 2026 libur nasional.
	holidays := loadedHolidays(2026, d(2026, 1, 1))

	res, err := LeavePolicy{Type: annualPolicy(0)}.Evaluate(EvaluateInput{
		Type:      annualPolicy(0),
		StartDate: d(2026, 1, 1),
		EndDate:   d(2026, 1, 2),
		Now:       d(2025, 12, 20),
		Holidays:  holidays,
	})
	require.NoError(t, err)
	assert.Equal(t, 1, res.TotalDays, "1 Jan libur, hanya 2 Jan yang dihitung")
}

func TestEvaluate_MinNoticeH2(t *testing.T) {
	holidays := loadedHolidays(2026)
	policy := LeavePolicy{Type: annualPolicy(2)}

	tests := []struct {
		name      string
		now       time.Time
		start     time.Time
		wantError bool
	}{
		{"Senin -> Selasa (H+1) ditolak", monday, d(2026, 1, 6), true},
		{"Senin -> Rabu (H+2) diterima", monday, d(2026, 1, 7), false},
		{"Senin -> Kamis diterima", monday, d(2026, 1, 8), false},
		{"Kamis -> Jumat (H+1) ditolak", d(2026, 1, 8), d(2026, 1, 9), true},
		{"Kamis -> Senin (H+2 kerja) diterima", d(2026, 1, 8), d(2026, 1, 12), false},
		{"Jumat -> Senin (H+1) ditolak", d(2026, 1, 9), d(2026, 1, 12), true},
		{"Jumat -> Selasa (H+2) diterima", d(2026, 1, 9), d(2026, 1, 13), false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := policy.Evaluate(EvaluateInput{
				Type: policy.Type, StartDate: tt.start, EndDate: tt.start,
				Now: tt.now, Holidays: holidays,
			})
			if tt.wantError {
				assert.ErrorIs(t, err, ErrMinNoticeNotMet)
				return
			}
			assert.NoError(t, err)
		})
	}
}

func TestEvaluate_MinNoticeSkipsHoliday(t *testing.T) {
	// Rabu 7 Jan 2026 submit, Kamis 8 Jan libur. Hari kerja ke-1 = Jumat 9,
	// ke-2 = Senin 12.
	holidays := loadedHolidays(2026, d(2026, 1, 8))
	policy := LeavePolicy{Type: annualPolicy(2)}

	_, err := policy.Evaluate(EvaluateInput{
		Type: policy.Type, StartDate: d(2026, 1, 9), EndDate: d(2026, 1, 9),
		Now: d(2026, 1, 7), Holidays: holidays,
	})
	assert.ErrorIs(t, err, ErrMinNoticeNotMet, "Jumat hanya hari kerja ke-1 karena Kamis libur")

	_, err = policy.Evaluate(EvaluateInput{
		Type: policy.Type, StartDate: d(2026, 1, 12), EndDate: d(2026, 1, 12),
		Now: d(2026, 1, 7), Holidays: holidays,
	})
	assert.NoError(t, err, "Senin adalah hari kerja ke-2")
}

func TestEvaluate_SickBackdateAndNoFuture(t *testing.T) {
	holidays := loadedHolidays(2026)
	policy := LeavePolicy{Type: sickPolicy()}

	tests := []struct {
		name      string
		now       time.Time
		start     time.Time
		wantError bool
	}{
		{"sakit hari ini diterima", monday, monday, false},
		{"sakit kemarin diterima", d(2026, 1, 6), monday, false},
		{"sakit 2 hari lalu ditolak", d(2026, 1, 7), monday, true},
		{"sakit besok ditolak", monday, d(2026, 1, 6), true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := policy.Evaluate(EvaluateInput{
				Type: policy.Type, StartDate: tt.start, EndDate: tt.start,
				Now: tt.now, Holidays: holidays,
			})
			if tt.wantError {
				assert.ErrorIs(t, err, ErrStartDateNotAllowed)
				return
			}
			assert.NoError(t, err)
		})
	}
}

func TestEvaluate_CrossYearRejected(t *testing.T) {
	holidays := loadedHolidays(2026)
	holidays.MarkYearLoaded(2027)

	_, err := LeavePolicy{Type: annualPolicy(0)}.Evaluate(EvaluateInput{
		Type:      annualPolicy(0),
		StartDate: d(2026, 12, 30),
		EndDate:   d(2027, 1, 2),
		Now:       d(2026, 12, 1),
		Holidays:  holidays,
	})
	assert.ErrorIs(t, err, ErrCrossYear)
}

func TestEvaluate_HolidaysNotLoaded(t *testing.T) {
	holidays := NewHolidaySet() // tidak ada tahun yang ditandai

	_, err := LeavePolicy{Type: annualPolicy(0)}.Evaluate(EvaluateInput{
		Type:      annualPolicy(0),
		StartDate: d(2026, 1, 12),
		EndDate:   d(2026, 1, 12),
		Now:       d(2026, 1, 1),
		Holidays:  holidays,
	})
	assert.ErrorIs(t, err, ErrHolidaysNotLoaded)
}

func TestEvaluate_StreakAnnual(t *testing.T) {
	holidays := loadedHolidays(2026)
	policy := LeavePolicy{Type: annualPolicy(0)}

	t.Run("4 hari kerja beruntun ditolak", func(t *testing.T) {
		_, err := policy.Evaluate(EvaluateInput{
			Type: annualPolicy(0), StartDate: d(2026, 1, 12), EndDate: d(2026, 1, 15),
			Now: d(2026, 1, 1), Holidays: holidays,
		})
		assert.ErrorIs(t, err, ErrMaxConsecutive)
	})

	t.Run("3 hari diterima", func(t *testing.T) {
		res, err := policy.Evaluate(EvaluateInput{
			Type: annualPolicy(0), StartDate: d(2026, 1, 12), EndDate: d(2026, 1, 14),
			Now: d(2026, 1, 1), Holidays: holidays,
		})
		require.NoError(t, err)
		assert.Equal(t, 3, res.StreakTotalDays)
	})

	t.Run("Jumat + Senin bersambung jadi 4 hari, ditolak", func(t *testing.T) {
		existing := []ExistingLeave{{
			StartDate: d(2026, 1, 9), EndDate: d(2026, 1, 9), TotalDays: 1,
		}}
		_, err := policy.Evaluate(EvaluateInput{
			Type: annualPolicy(0), StartDate: d(2026, 1, 12), EndDate: d(2026, 1, 14),
			Now: d(2026, 1, 1), Holidays: holidays, ConsecutiveExisting: existing,
		})
		assert.ErrorIs(t, err, ErrMaxConsecutive, "Jumat+Senin..Rabu = 4 hari kerja")
	})

	t.Run("Jumat + Selasa tidak bersambung", func(t *testing.T) {
		existing := []ExistingLeave{{
			StartDate: d(2026, 1, 9), EndDate: d(2026, 1, 9), TotalDays: 1,
		}}
		res, err := policy.Evaluate(EvaluateInput{
			Type: annualPolicy(0), StartDate: d(2026, 1, 13), EndDate: d(2026, 1, 14),
			Now: d(2026, 1, 1), Holidays: holidays, ConsecutiveExisting: existing,
		})
		require.NoError(t, err)
		assert.Equal(t, 2, res.StreakTotalDays, "Senin adalah celah, streak tidak digabung")
	})
}

func TestEvaluate_StreakSickWithCertificate(t *testing.T) {
	holidays := loadedHolidays(2026)
	policy := LeavePolicy{Type: sickPolicy()}

	t.Run("7 hari dengan surat diterima", func(t *testing.T) {
		res, err := policy.Evaluate(EvaluateInput{
			Type: sickPolicy(), StartDate: d(2026, 1, 5), EndDate: d(2026, 1, 13),
			Now: d(2026, 1, 5), Holidays: holidays, HasCert: true,
		})
		require.NoError(t, err)
		assert.Equal(t, 7, res.TotalDays)
		assert.Equal(t, 0, res.DeductedDays, "surat dilampirkan saat submit = tidak memotong kuota")
	})

	t.Run("7 hari tanpa surat ditolak CERTIFICATE_REQUIRED", func(t *testing.T) {
		_, err := policy.Evaluate(EvaluateInput{
			Type: sickPolicy(), StartDate: d(2026, 1, 5), EndDate: d(2026, 1, 13),
			Now: d(2026, 1, 5), Holidays: holidays, HasCert: false,
		})
		assert.ErrorIs(t, err, ErrCertificateRequired)
	})

	t.Run("8 hari dengan surat ditolak MAX_CONSECUTIVE", func(t *testing.T) {
		_, err := policy.Evaluate(EvaluateInput{
			Type: sickPolicy(), StartDate: d(2026, 1, 5), EndDate: d(2026, 1, 14),
			Now: d(2026, 1, 5), Holidays: holidays, HasCert: true,
		})
		assert.ErrorIs(t, err, ErrMaxConsecutive)
	})
}

func TestEvaluate_DeductedDays(t *testing.T) {
	holidays := loadedHolidays(2026)

	t.Run("annual selalu memotong", func(t *testing.T) {
		res, err := LeavePolicy{Type: annualPolicy(0)}.Evaluate(EvaluateInput{
			Type: annualPolicy(0), StartDate: d(2026, 1, 12), EndDate: d(2026, 1, 14),
			Now: d(2026, 1, 1), Holidays: holidays,
		})
		require.NoError(t, err)
		assert.Equal(t, 3, res.DeductedDays)
	})

	t.Run("sakit tanpa surat memotong semua", func(t *testing.T) {
		res, err := LeavePolicy{Type: sickPolicy()}.Evaluate(EvaluateInput{
			Type: sickPolicy(), StartDate: d(2026, 1, 5), EndDate: d(2026, 1, 6),
			Now: d(2026, 1, 5), Holidays: holidays,
		})
		require.NoError(t, err)
		assert.Equal(t, 2, res.DeductedDays)
	})
}

func TestEvaluate_CertificateDueAt(t *testing.T) {
	holidays := loadedHolidays(2026)

	res, err := LeavePolicy{Type: sickPolicy()}.Evaluate(EvaluateInput{
		Type: sickPolicy(), StartDate: d(2026, 1, 5), EndDate: d(2026, 1, 5),
		Now: d(2026, 1, 5), Holidays: holidays,
	})
	require.NoError(t, err)
	require.NotNil(t, res.CertificateDueAt)
	assert.Equal(t, d(2026, 1, 6).Day(), res.CertificateDueAt.Day(), "batas = akhir H+1")
	assert.Equal(t, 23, res.CertificateDueAt.Hour())
	assert.Equal(t, 59, res.CertificateDueAt.Minute())
}

func TestEvaluate_NullCertLimitMeansNoLimit(t *testing.T) {
	holidays := loadedHolidays(2026)
	policy := annualPolicy(0)
	policy.MaxConsecWithout = 3
	policy.MaxConsecWith = nil

	_, err := LeavePolicy{Type: policy}.Evaluate(EvaluateInput{
		Type: policy, StartDate: d(2026, 1, 12), EndDate: d(2026, 1, 14),
		Now: d(2026, 1, 1), Holidays: holidays, HasCert: false,
	})
	assert.NoError(t, err, "HasCert true pada ANNUAL tidak boleh mengubah batas menjadi 0")

	policy.MaxConsecWith = intPtrForTest(0)
	_, err = LeavePolicy{Type: policy}.Evaluate(EvaluateInput{
		Type: policy, StartDate: d(2026, 1, 12), EndDate: d(2026, 1, 14),
		Now: d(2026, 1, 1), Holidays: holidays, HasCert: true,
	})
	assert.Error(t, err, "0 berarti batas nol (semua ditolak), berbeda dari NULL")
}

func intPtrForTest(v int) *int { return &v }
