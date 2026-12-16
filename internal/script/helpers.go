package script

import (
	"crypto/hmac"
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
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
	// formatDate(date|string|ms, layout) using tokens YYYY MM DD HH mm ss.
	_ = h.Set("formatDate", func(v goja.Value, layout string) string {
		t := toTime(v)
		r := strings.NewReplacer("YYYY", "2006", "MM", "01", "DD", "02", "HH", "15", "mm", "04", "ss", "05")
		return t.Format(r.Replace(layout))
	})
	// addDays(date, n) returns an ISO string.
	_ = h.Set("addDays", func(v goja.Value, n int) string { return toTime(v).AddDate(0, 0, n).UTC().Format(time.RFC3339) })
	_ = h.Set("addHours", func(v goja.Value, n float64) string {
		return toTime(v).Add(time.Duration(n * float64(time.Hour))).UTC().Format(time.RFC3339)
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

func toTime(v goja.Value) time.Time {
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return time.Now()
	}
	switch x := v.Export().(type) {
	case time.Time:
		return x
	case int64:
		return time.UnixMilli(x)
	case float64:
		return time.UnixMilli(int64(x))
	case string:
		for _, l := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04:05", "2006-01-02"} {
			if t, err := time.Parse(l, x); err == nil {
				return t
			}
		}
		panic(fmt.Sprintf("cannot parse date %q", x))
	}
	return time.Now()
}
