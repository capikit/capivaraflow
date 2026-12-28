package script

import (
	"crypto/hmac"
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/url"
	"strings"
	"time"

	"github.com/dop251/goja"
	"github.com/google/uuid"
)

// installHelpers adds a small standard library available as `$h` (and a few
// top-level shortcuts) to every runtime.
func installHelpers(rt *goja.Runtime) {
	h := rt.NewObject()
	_ = h.Set("uuid", func() string { return uuid.NewString() })
	_ = h.Set("sha256", func(s string) string { x := sha256.Sum256([]byte(s)); return hex.EncodeToString(x[:]) })
	_ = h.Set("sha1", func(s string) string { x := sha1.Sum([]byte(s)); return hex.EncodeToString(x[:]) })
	_ = h.Set("md5", func(s string) string { x := md5.Sum([]byte(s)); return hex.EncodeToString(x[:]) })
	_ = h.Set("base64", func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) })
	_ = h.Set("unbase64", func(s string) string {
		b, err := base64.StdEncoding.DecodeString(s)
		if err != nil {
			panic(rt.NewTypeError("invalid base64"))
		}
		return string(b)
	})
	_ = h.Set("base64url", func(s string) string { return base64.RawURLEncoding.EncodeToString([]byte(s)) })
	_ = h.Set("unbase64url", func(s string) string {
		b, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(s, "="))
		if err != nil {
			panic(rt.NewTypeError("invalid base64url"))
		}
		return string(b)
	})
	// form encodes an object as a form body (a=1&b=2), keys in order; empty
	// and missing values are left out, arrays repeat the key.
	_ = h.Set("form", func(v map[string]any) string {
		vals := url.Values{}
		for k, x := range v {
			switch t := x.(type) {
			case nil:
			case []any:
				for _, e := range t {
					vals.Add(k, Stringify(e))
				}
			default:
				if str := Stringify(t); str != "" {
					vals.Set(k, str)
				}
			}
		}
		return vals.Encode()
	})
	// hmacSha256 signs msg and answers in hex. The key is text, or hex when
	// keyIsHex is true (to chain signatures).
	_ = h.Set("hmacSha256", func(key, msg string, keyIsHex bool) string {
		k := []byte(key)
		if keyIsHex {
			b, err := hex.DecodeString(key)
			if err != nil {
				panic(rt.NewTypeError("invalid hex key"))
			}
			k = b
		}
		m := hmac.New(sha256.New, k)
		m.Write([]byte(msg))
		return hex.EncodeToString(m.Sum(nil))
	})
	_ = h.Set("slug", func(s string) string {
		var b strings.Builder
		dash := false
		for _, r := range strings.ToLower(s) {
			if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
				b.WriteRune(r)
				dash = false
			} else if !dash && b.Len() > 0 {
				b.WriteRune('-')
				dash = true
			}
		}
		return strings.TrimSuffix(b.String(), "-")
	})
	// inZone puts a date on the clock of a time zone (none: the one it is
	// written in). A day with no time is the same day in every zone.
	inZone := func(v goja.Value, zone string, asDay bool) time.Time {
		t := toTime(rt, v)
		loc := t.Location()
		if zone != "" {
			l, err := time.LoadLocation(zone)
			if err != nil {
				panic(rt.NewTypeError("unknown time zone %q (use names like UTC or America/Sao_Paulo)", zone))
			}
			loc = l
		}
		if d, ok := wholeDay(v, t); ok && asDay {
			return time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, loc)
		}
		return t.In(loc)
	}
	// formatDate(date|string|ms, pattern, time zone) using tokens YYYY MM DD
	// HH mm ss. Without a time zone it is the server's. This and the others
	// give nothing for a date that is missing: a form's question left empty is
	// not today.
	_ = h.Set("formatDate", func(v goja.Value, pattern, zone string) string {
		if noDate(v) {
			return ""
		}
		// Asked for its hour, midnight in UTC is a moment, not a day.
		hour := strings.Contains(pattern, "HH") || strings.Contains(pattern, "mm")
		return formatDate(inZone(v, zone, !hour), pattern)
	})
	// startOf(date, "day" | "week" | "month" | "year", time zone) is when the
	// period a date is in began, as an ISO string; weeks begin on Monday.
	_ = h.Set("startOf", func(v goja.Value, period, zone string) string {
		if noDate(v) {
			return ""
		}
		t := inZone(v, zone, true)
		y, m, d := t.Date()
		switch period {
		case "day":
		case "week":
			d -= (int(t.Weekday()) + 6) % 7
		case "month":
			d = 1
		case "year":
			m, d = 1, 1
		default:
			panic(rt.NewTypeError("startOf takes day, week, month or year, not %q", period))
		}
		return time.Date(y, m, d, 0, 0, 0, 0, t.Location()).Format(time.RFC3339)
	})
	// addDays(date, n) returns an ISO string.
	_ = h.Set("addDays", func(v goja.Value, n int) string {
		if noDate(v) {
			return ""
		}
		return toTime(rt, v).AddDate(0, 0, n).UTC().Format(time.RFC3339)
	})
	_ = h.Set("addHours", func(v goja.Value, n float64) string {
		if noDate(v) {
			return ""
		}
		return toTime(rt, v).Add(time.Duration(n * float64(time.Hour))).UTC().Format(time.RFC3339)
	})
	_ = h.Set("isEmpty", func(v goja.Value) bool {
		if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
			return true
		}
		switch x := v.Export().(type) {
		case string:
			return strings.TrimSpace(x) == ""
		case []any:
			return len(x) == 0
		case map[string]any:
			return len(x) == 0
		}
		return false
	})
	_ = rt.Set("$h", h)
	_ = rt.Set("$if", func(c bool, a, b goja.Value) goja.Value {
		if c {
			return a
		}
		return b
	})
}

// formatDate writes a date as a pattern says. What is not one of its tokens
// stays as written, digits too: "YYYY-MM-01" is the first day of the month.
func formatDate(t time.Time, pattern string) string {
	return strings.NewReplacer("YYYY", t.Format("2006"), "MM", t.Format("01"), "DD", t.Format("02"),
		"HH", t.Format("15"), "mm", t.Format("04"), "ss", t.Format("05")).Replace(pattern)
}

// wholeDay tells a day with no time of its own ("2026-12-01") from a moment:
// tables, and most services, hand such a day over as its midnight in UTC. Read
// as a moment it would be the evening before in every time zone west of
// Greenwich, and a sale of the 1st would count in the month before.
func wholeDay(v goja.Value, t time.Time) (time.Time, bool) {
	if v == nil {
		return t, false
	}
	switch v.Export().(type) {
	case time.Time: // a JavaScript date has no time zone of its own
		t = t.UTC()
	case string:
		if _, off := t.Zone(); off != 0 {
			return t, false
		}
	default:
		return t, false
	}
	h, m, s := t.Clock()
	return t, h == 0 && m == 0 && s == 0 && t.Nanosecond() == 0
}

// noDate reports a date that is missing or empty.
func noDate(v goja.Value) bool {
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return true
	}
	s, ok := v.Export().(string)
	return ok && strings.TrimSpace(s) == ""
}

func toTime(rt *goja.Runtime, v goja.Value) time.Time {
	switch x := v.Export().(type) {
	case time.Time:
		return x
	case int64:
		return time.UnixMilli(x)
	case float64:
		return time.UnixMilli(int64(x))
	case string:
		for _, l := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04:05", "2006-01-02T15:04:05", "2006-01-02T15:04", "2006-01-02 15:04", "2006-01-02"} {
			if t, err := time.Parse(l, strings.TrimSpace(x)); err == nil {
				return t
			}
		}
	}
	panic(failure(rt, "cannot parse date %q: write it as 2026-12-31 or 2026-12-31T18:30:00Z", v.String()))
}
