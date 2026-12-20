package pam

import (
	"encoding/json"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Loosely typed JSON of the platform (answers whose format varies or was
// never seen on a tenant): keys matched ignoring case, "_" and "-", scalars
// read whatever their JSON type.

// normKey compares keys without case, underscores nor dashes
// ("request_id" = "requestId" = "RequestID").
func normKey(k string) string {
	return strings.NewReplacer("_", "", "-", "").Replace(strings.ToLower(k))
}

// field returns the first value of m found under one of names (see normKey).
func field(m map[string]any, names ...string) any {
	if m == nil {
		return nil
	}
	for _, n := range names {
		if v, ok := m[n]; ok && v != nil {
			return v
		}
	}
	for _, n := range names {
		want := normKey(n)
		for k, v := range m {
			if v != nil && normKey(k) == want {
				return v
			}
		}
	}
	return nil
}

func asMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func asList(v any) []any {
	l, _ := v.([]any)
	return l
}

// str returns a scalar as text ("" for objects, lists and null).
func str(v any) string {
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	case float64:
		if x == math.Trunc(x) && math.Abs(x) < 1e15 {
			return strconv.FormatInt(int64(x), 10)
		}
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(x)
	case json.Number:
		return x.String()
	}
	return ""
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

// parseTime reads a date: epoch seconds (or milliseconds), RFC 3339, ISO
// without zone (UTC), /Date(ms)/.
func parseTime(v any) time.Time {
	if f, ok := v.(float64); ok {
		return epoch(f)
	}
	s := str(v)
	if s == "" {
		return time.Time{}
	}
	if strings.HasPrefix(s, "/Date(") {
		s = strings.TrimSuffix(strings.TrimPrefix(s, "/Date("), ")/")
		if i := strings.IndexAny(s[1:], "+-"); i >= 0 {
			s = s[:i+1]
		}
	}
	if f, err := strconv.ParseFloat(s, 64); err == nil {
		return epoch(f)
	}
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.999999999", "2006-01-02T15:04", "2006-01-02 15:04:05", "2006-01-02"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t
		}
	}
	return time.Time{}
}

func epoch(f float64) time.Time {
	if f <= 0 {
		return time.Time{}
	}
	if f > 1e12 { // milliseconds
		return time.UnixMilli(int64(f))
	}
	return time.Unix(int64(f), 0)
}

// keepScalars copies the scalar values of m not already read into details.
func keepScalars(details map[string]string, m map[string]any, used map[string]bool) {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if used[normKey(k)] {
			continue
		}
		if s := str(m[k]); s != "" {
			details[k] = s
		}
	}
}
