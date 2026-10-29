package utils

import "time"

const (
	DateFormat = "2006-01-02"
)

// UTC memastikan timestamp yang dikirim ke client selalu UTC,
// sesuai kontrak API (RULES §9), apa pun zona mesin/DB.
func UTC(t time.Time) time.Time {
	return t.UTC()
}

func FormatDate(t time.Time) string {
	return t.Format(DateFormat)
}
