package domain

import (
	"time"
)

// Page 稳定分页结果：按主键升序，游标为最后一条主键。
type Page[T any] struct {
	Items      []T   `json:"items"`
	NextCursor int64 `json:"next_cursor"`
}

// PageParams 分页参数。
type PageParams struct {
	Cursor int64
	Limit  int
}

// NormalizePage 规范化分页参数。
func NormalizePage(cursor int64, limit int) PageParams {
	if cursor < 0 {
		cursor = 0
	}
	if limit <= 0 {
		limit = 20
	}
	if limit > 200 {
		limit = 200
	}
	return PageParams{Cursor: cursor, Limit: limit}
}

// FormatTime 时间统一格式化（UTC RFC3339Nano）。
func FormatTime(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

// ParseTime 解析时间字符串。
func ParseTime(s string) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t.UTC(), nil
	}
	return time.Parse(time.RFC3339, s)
}

// FormatTimePtr 可空时间格式化。
func FormatTimePtr(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := FormatTime(*t)
	return &s
}
