package services

import (
	"errors"
	"time"
)

// Hari kerja dihitung dari kalender WIB. Semua waktu tanggal direpresentasikan
// sebagai time.Time dengan jam 00:00 pada lokasi yang diberikan (Asia/Jakarta).
type PolicyError struct {
	Code    string
	Message string
}

func (e *PolicyError) Error() string { return e.Code + ": " + e.Message }

var (
	ErrNoWorkingDays       = &PolicyError{"NO_WORKING_DAYS", "Rentang tanggal tidak memiliki hari kerja"}
	ErrCrossYear           = &PolicyError{"CROSS_YEAR_NOT_ALLOWED", "Pengajuan cuti tidak boleh lintas tahun"}
	ErrMinNoticeNotMet     = &PolicyError{"MIN_NOTICE_NOT_MET", "Pengajuan terlalu dekat dengan tanggal mulai"}
	ErrStartDateNotAllowed = &PolicyError{"START_DATE_NOT_ALLOWED", "Tanggal mulai tidak diizinkan"}
	ErrMaxConsecutive      = &PolicyError{"MAX_CONSECUTIVE_DAYS_EXCEEDED", "Melebihi batas hari kerja beruntun"}
	ErrCertificateRequired = &PolicyError{"CERTIFICATE_REQUIRED", "Surat dokter wajib dilampirkan saat pengajuan"}
	ErrHolidaysNotLoaded   = &PolicyError{"HOLIDAYS_NOT_LOADED", "Data hari libur belum tersedia"}
)

// LeavePolicy tidak menyimpan parameter. Seluruh kebijakan dibaca dari
// EvaluateInput.Type agar hanya ada satu sumber nilai dan tidak mungkin
// parameter terbaca sebagai nol (yang berarti batas nol).
type LeavePolicy struct{}

type LeaveTypePolicy struct {
	Code                string
	AnnualQuotaDays     *int
	MaxConsecWithout    int
	MaxConsecWith       *int
	AllowAttachment     bool
	DeductsQuota        bool
	CertificateGraceDay int
	BackdateDays        int
	MaxAdvanceDays      *int
	MinNoticeDays       int
}

type HolidaySet struct {
	// Dates berisi tanggal (00:00 WIB) yang merupakan hari libur aktif.
	Dates map[string]struct{}
	// LoadedYears menandai tahun yang datanya sudah tersedia; tahun yang tidak
	// ada di sini memicu HOLIDAYS_NOT_LOADED.
	LoadedYears map[int]bool
}

func NewHolidaySet() *HolidaySet {
	return &HolidaySet{Dates: map[string]struct{}{}, LoadedYears: map[int]bool{}}
}

func (h *HolidaySet) Add(t time.Time) {
	h.Dates[t.Format("2006-01-02")] = struct{}{}
}

func (h *HolidaySet) MarkYearLoaded(year int) { h.LoadedYears[year] = true }

func (h *HolidaySet) IsHoliday(t time.Time) bool {
	_, ok := h.Dates[t.Format("2006-01-02")]
	return ok
}

func (h *HolidaySet) IsWeekend(t time.Time) bool {
	wd := t.Weekday()
	return wd == time.Saturday || wd == time.Sunday
}

func (h *HolidaySet) IsWorkingDay(t time.Time) bool {
	return !h.IsWeekend(t) && !h.IsHoliday(t)
}

type ExistingLeave struct {
	StartDate time.Time
	EndDate   time.Time
	TotalDays int
}

type EvaluateInput struct {
	Type      LeaveTypePolicy
	StartDate time.Time
	EndDate   time.Time
	Now       time.Time
	Holidays  *HolidaySet
	HasCert   bool
	// ConsecutiveExisting adalah pengajuan aktif sejenis yang mungkin
	// bersambung dengan rentang baru.
	ConsecutiveExisting []ExistingLeave
}

type EvaluateResult struct {
	TotalDays        int
	DeductedDays     int
	StreakTotalDays  int
	CertificateDueAt *time.Time
	LeaveYear        int
	Warnings         []string
}

// Evaluate adalah satu-satunya sumber kebijakan cuti. Preview dan Submit
// memanggil fungsi ini agar angka di frontend dan backend tidak berbeda.
func (p LeavePolicy) Evaluate(in EvaluateInput) (*EvaluateResult, error) {
	start := day(in.StartDate)
	end := day(in.EndDate)
	now := day(in.Now)

	if end.Before(start) {
		return nil, ErrStartDateNotAllowed
	}
	if start.Year() != end.Year() {
		return nil, ErrCrossYear
	}

	if missing := p.missingHolidayYears(start, end, in.Holidays); len(missing) > 0 {
		return nil, ErrHolidaysNotLoaded
	}

	totalDays := countWorkingDays(start, end, in.Holidays)
	if totalDays == 0 {
		return nil, ErrNoWorkingDays
	}

	if err := p.validateStartDate(in.Type, start, now, in.Holidays); err != nil {
		return nil, err
	}

	streak, err := p.checkStreak(in.Type, start, end, totalDays, in.HasCert, in.ConsecutiveExisting, in.Holidays)
	if err != nil {
		return nil, err
	}

	deducted := 0
	if in.Type.DeductsQuota && !in.HasCert {
		deducted = totalDays
	}

	result := &EvaluateResult{
		TotalDays:       totalDays,
		DeductedDays:    deducted,
		StreakTotalDays: streak,
		LeaveYear:       start.Year(),
	}

	if in.Type.AllowAttachment && in.Type.DeductsQuota {
		due := endOfDay(now.AddDate(0, 0, in.Type.CertificateGraceDay))
		result.CertificateDueAt = &due
	}
	return result, nil
}

func (p LeavePolicy) missingHolidayYears(start, end time.Time, h *HolidaySet) []int {
	var missing []int
	for y := start.Year(); y <= end.Year(); y++ {
		if !h.LoadedYears[y] {
			missing = append(missing, y)
		}
	}
	return missing
}

func (p LeavePolicy) validateStartDate(t LeaveTypePolicy, start, now time.Time, h *HolidaySet) error {
	// Semua perbandingan memakai tanggal (00:00), bukan jam, agar
	// max_advance_days = 0 berarti "boleh mulai hari ini, bukan besok".
	if t.MaxAdvanceDays != nil {
		limit := now.AddDate(0, 0, *t.MaxAdvanceDays)
		if start.After(limit) {
			return ErrStartDateNotAllowed
		}
	}
	if t.MinNoticeDays > 0 {
		required := nthWorkingDayAfter(now, t.MinNoticeDays, h)
		if start.Before(required) {
			return ErrMinNoticeNotMet
		}
		return nil
	}
	earliest := now.AddDate(0, 0, -t.BackdateDays)
	if start.Before(earliest) {
		return ErrStartDateNotAllowed
	}
	return nil
}

// checkStreak memastikan total hari kerja rangkaian (pengajuan baru + pengajuan
// bersambung) tidak melewati batas. Pengajuan sakit > batas tanpa surat wajib
// melampirkan surat saat submit.
func (p LeavePolicy) checkStreak(
	t LeaveTypePolicy,
	start, end time.Time,
	totalDays int,
	hasCert bool,
	existing []ExistingLeave,
	h *HolidaySet,
) (int, error) {
	workingDays := workingDaysOf(start, end, h)
	merged := append([]time.Time{}, workingDays...)
	for _, e := range existing {
		if !isContinuous(workingDays, workingDaysOf(e.StartDate, e.EndDate, h), h) {
			continue
		}
		merged = append(merged, workingDaysOf(e.StartDate, e.EndDate, h)...)
	}
	streak := countUniqueDays(merged)

	limit := t.MaxConsecWithout
	hasCertLimit := hasCert && t.MaxConsecWith != nil
	if hasCertLimit {
		limit = *t.MaxConsecWith
	}

	if streak > limit {
		if !hasCertLimit && t.MaxConsecWith != nil {
			return streak, ErrCertificateRequired
		}
		return streak, ErrMaxConsecutive
	}
	return streak, nil
}

// isContinuous menentukan apakah dua himpunan hari kerja tidak memiliki celah
// hari kerja di antaranya. Jumat + Senin bersambung; Jumat + Selasa tidak.
func isContinuous(a, b []time.Time, h *HolidaySet) bool {
	if len(a) == 0 || len(b) == 0 {
		return false
	}
	first, second := a, b
	if b[0].Before(a[0]) {
		first, second = b, a
	}
	lastOfFirst := first[len(first)-1]
	cursor := lastOfFirst.AddDate(0, 0, 1)
	for cursor.Before(second[0]) {
		if h.IsWorkingDay(cursor) {
			return false
		}
		cursor = cursor.AddDate(0, 0, 1)
	}
	return true
}

func countWorkingDays(start, end time.Time, h *HolidaySet) int {
	return len(workingDaysOf(start, end, h))
}

func workingDaysOf(start, end time.Time, h *HolidaySet) []time.Time {
	var out []time.Time
	for d := start; !d.After(end); d = d.AddDate(0, 0, 1) {
		if h.IsWorkingDay(d) {
			out = append(out, d)
		}
	}
	return out
}

// nthWorkingDayAfter mengembalikan hari kerja ke-n setelah `from` (from
// eksklusif). Dipakai untuk aturan min notice berbasis hari kerja.
func nthWorkingDayAfter(from time.Time, n int, h *HolidaySet) time.Time {
	cursor := from
	for counted := 0; counted < n; {
		cursor = cursor.AddDate(0, 0, 1)
		if h.IsWorkingDay(cursor) {
			counted++
		}
	}
	return cursor
}

func countUniqueDays(days []time.Time) int {
	seen := make(map[string]struct{}, len(days))
	for _, d := range days {
		seen[d.Format("2006-01-02")] = struct{}{}
	}
	return len(seen)
}

func day(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}

func endOfDay(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 23, 59, 59, 0, t.Location())
}

func IsPolicyError(err error) bool {
	var pe *PolicyError
	return errors.As(err, &pe)
}
