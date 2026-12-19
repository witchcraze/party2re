package pagination

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	// DefaultLimit is the standard number of items returned per page.
	DefaultLimit = 20

	// MaxLimit is the maximum allowable page size across all endpoints.
	MaxLimit = 100

	// DefaultOffset is the starting offset when none is specified.
	DefaultOffset = 0
)

// Params encapsulates standardized pagination parameters.
type Params struct {
	Limit  int `json:"limit"`
	Offset int `json:"offset"`
}

// Page is the standardized generic paginated response container.
type Page[T any] struct {
	Items  []T `json:"items"`
	Total  int `json:"total"`
	Limit  int `json:"limit"`
	Offset int `json:"offset"`
}

// Normalize ensures limit and offset stay within allowed system bounds.
func Normalize(limit, offset int) (int, int) {
	return NormalizeWithDefaults(limit, offset, DefaultLimit, MaxLimit)
}

// NormalizeWithDefaults ensures limit and offset stay within specified bounds.
func NormalizeWithDefaults(limit, offset, defaultLimit, maxLimit int) (int, int) {
	if defaultLimit <= 0 {
		defaultLimit = DefaultLimit
	}
	if maxLimit <= 0 {
		maxLimit = MaxLimit
	}
	if defaultLimit > maxLimit {
		defaultLimit = maxLimit
	}

	if limit <= 0 {
		limit = defaultLimit
	} else if limit > maxLimit {
		limit = maxLimit
	}

	if offset < 0 {
		offset = DefaultOffset
	}

	return limit, offset
}

// NewParamsWithDefaults creates a Params struct normalized with custom defaults.
func NewParamsWithDefaults(limit, offset, defaultLimit, maxLimit int) Params {
	l, o := NormalizeWithDefaults(limit, offset, defaultLimit, maxLimit)
	return Params{
		Limit:  l,
		Offset: o,
	}
}

// ParseWithDefaults extracts and validates pagination parameters with custom defaults.
func ParseWithDefaults(limitStr, offsetStr string, defaultLimit, maxLimit int) Params {
	limit := defaultLimit
	if limitStr != "" {
		if val, err := strconv.Atoi(limitStr); err == nil {
			limit = val
		}
	}

	offset := DefaultOffset
	if offsetStr != "" {
		if val, err := strconv.Atoi(offsetStr); err == nil {
			offset = val
		}
	}

	return NewParamsWithDefaults(limit, offset, defaultLimit, maxLimit)
}

// ParseRequest extracts and validates pagination parameters from an HTTP request query string.
func ParseRequest(r *http.Request) Params {
	return ParseRequestWithDefaults(r, DefaultLimit, MaxLimit)
}

// ParseRequestWithDefaults extracts and validates pagination parameters from an HTTP request query string with custom defaults.
func ParseRequestWithDefaults(r *http.Request, defaultLimit, maxLimit int) Params {
	if r == nil || r.URL == nil {
		return NewParamsWithDefaults(defaultLimit, DefaultOffset, defaultLimit, maxLimit)
	}
	q := r.URL.Query()
	return ParseWithDefaults(q.Get("limit"), q.Get("offset"), defaultLimit, maxLimit)
}

// NewPage constructs a Page container ensuring non-nil items slice and valid metadata.
func NewPage[T any](items []T, total, limit, offset int) Page[T] {
	return NewPageWithDefaults(items, total, limit, offset, DefaultLimit, MaxLimit)
}

// NewPageWithDefaults constructs a Page container ensuring non-nil items slice and valid metadata with custom limits.
func NewPageWithDefaults[T any](items []T, total, limit, offset, defaultLimit, maxLimit int) Page[T] {
	if items == nil {
		items = make([]T, 0)
	}
	if total < 0 {
		total = 0
	}
	limit, offset = NormalizeWithDefaults(limit, offset, defaultLimit, maxLimit)

	return Page[T]{
		Items:  items,
		Total:  total,
		Limit:  limit,
		Offset: offset,
	}
}

// CursorPage is the standardized generic cursor-paginated response container.
type CursorPage[T any] struct {
	Items      []T    `json:"items"`
	NextCursor string `json:"next_cursor,omitempty"`
	PrevCursor string `json:"prev_cursor,omitempty"`
	Limit      int    `json:"limit"`
	HasMore    bool   `json:"has_more"`
}

// EncodeCursor encodes a timestamp and secondary unique ID into an opaque, URL-safe base64 cursor token.
func EncodeCursor(t time.Time, id string) string {
	if t.IsZero() && id == "" {
		return ""
	}
	raw := fmt.Sprintf("%d:%s", t.UnixNano(), id)
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

// DecodeCursor decodes an opaque base64 cursor token into a timestamp and secondary ID.
func DecodeCursor(token string) (time.Time, string, error) {
	trimmed := strings.TrimSpace(token)
	if trimmed == "" {
		return time.Time{}, "", nil
	}
	data, err := base64.RawURLEncoding.DecodeString(trimmed)
	if err != nil {
		data, err = base64.URLEncoding.DecodeString(trimmed)
		if err != nil {
			return time.Time{}, "", errors.New("invalid cursor encoding")
		}
	}
	parts := strings.SplitN(string(data), ":", 2)
	if len(parts) != 2 {
		return time.Time{}, "", errors.New("invalid cursor format")
	}
	nano, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return time.Time{}, "", errors.New("invalid cursor timestamp")
	}
	return time.Unix(0, nano).UTC(), parts[1], nil
}

// DecodeIDCursor decodes a single identifier opaque base64 cursor token.
func DecodeIDCursor(token string) (string, error) {
	trimmed := strings.TrimSpace(token)
	if trimmed == "" {
		return "", nil
	}
	data, err := base64.RawURLEncoding.DecodeString(trimmed)
	if err != nil {
		data, err = base64.URLEncoding.DecodeString(trimmed)
		if err != nil {
			return "", errors.New("invalid cursor encoding")
		}
	}
	return string(data), nil
}

// NewCursorPage constructs a CursorPage container ensuring non-nil items slice and valid metadata.
func NewCursorPage[T any](items []T, nextCursor, prevCursor string, limit int, hasMore bool) CursorPage[T] {
	return NewCursorPageWithDefaults(items, nextCursor, prevCursor, limit, hasMore, DefaultLimit, MaxLimit)
}

// NewCursorPageWithDefaults constructs a CursorPage container with custom bounds.
func NewCursorPageWithDefaults[T any](items []T, nextCursor, prevCursor string, limit int, hasMore bool, defaultLimit, maxLimit int) CursorPage[T] {
	if items == nil {
		items = make([]T, 0)
	}
	limit, _ = NormalizeWithDefaults(limit, 0, defaultLimit, maxLimit)
	return CursorPage[T]{
		Items:      items,
		NextCursor: nextCursor,
		PrevCursor: prevCursor,
		Limit:      limit,
		HasMore:    hasMore,
	}
}

// DecodeCursorParts decodes an opaque cursor string, attempting compound (time, id) decoding first,
// with graceful fallback to single ID cursor decoding.
func DecodeCursorParts(cursor string) (time.Time, string) {
	trimmed := strings.TrimSpace(cursor)
	if trimmed == "" {
		return time.Time{}, ""
	}
	t, id, err := DecodeCursor(trimmed)
	if err == nil && (!t.IsZero() || id != "") {
		return t, id
	}
	id, _ = DecodeIDCursor(trimmed)
	return time.Time{}, id
}

// BuildCursorPage constructs a CursorPage from a slice of fetched items (typically fetched with limit+1),
// automatically handling truncation to limit, hasMore detection, nextCursor generation, and prevCursor retention.
func BuildCursorPage[T any](rawItems []T, limit int, reqCursor string, getCursor func(item T) (time.Time, string)) CursorPage[T] {
	limit, _ = Normalize(limit, 0)

	hasMore := false
	items := rawItems
	if len(items) > limit {
		hasMore = true
		items = items[:limit]
	}

	var nextCursor string
	if hasMore && len(items) > 0 && getCursor != nil {
		last := items[len(items)-1]
		t, id := getCursor(last)
		nextCursor = EncodeCursor(t, id)
	}

	return NewCursorPage(items, nextCursor, reqCursor, limit, hasMore)
}
