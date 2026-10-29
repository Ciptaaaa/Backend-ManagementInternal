package utils

import "strconv"

const (
	DefaultPage  = 1
	DefaultLimit = 10
	MaxLimit     = 100
)

type ListQuery struct {
	Page  int
	Limit int
}

func NewListQuery(pageRaw, limitRaw string) ListQuery {
	page := parsePositive(pageRaw, DefaultPage)
	limit := parsePositive(limitRaw, DefaultLimit)
	if limit > MaxLimit {
		limit = MaxLimit
	}
	return ListQuery{Page: page, Limit: limit}
}

func (q ListQuery) Offset() int { return (q.Page - 1) * q.Limit }

func parsePositive(raw string, fallback int) int {
	if raw == "" {
		return fallback
	}
	v, err := strconv.Atoi(raw)
	if err != nil || v < 1 {
		return fallback
	}
	return v
}
