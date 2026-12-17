package api

import (
	"net/http"
	"net/url"
	"strings"

	"capivaraflow/internal/nodes"
)

// deniedAnswerHeaders are headers a workflow's answer never sets: the answer
// is served from capivaraflow's own origin, so a cookie would land on the
// panel's session, and a security header would weaken the panel's policy.
// Hop-by-hop headers belong to the connection, not to the answer.
var deniedAnswerHeaders = map[string]bool{
	"set-cookie":                true,
	"set-cookie2":               true,
	"strict-transport-security": true,
	"x-frame-options":           true,
	"x-content-type-options":    true,
	"clear-site-data":           true,
	"refresh":                   true,
	"connection":                true,
	"keep-alive":                true,
	"transfer-encoding":         true,
	"te":                        true,
	"trailer":                   true,
	"upgrade":                   true,
}

// deniedAnswerPrefixes are families of headers refused the same way.
var deniedAnswerPrefixes = []string{"content-security-policy", "access-control-", "proxy-"}

// answerHeaderAllowed reports whether a workflow may set this header on its
// answer.
func answerHeaderAllowed(name string) bool {
	n := strings.ToLower(strings.TrimSpace(name))
	if n == "" || deniedAnswerHeaders[n] {
		return false
	}
	for _, p := range deniedAnswerPrefixes {
		if strings.HasPrefix(n, p) {
			return false
		}
	}
	return true
}

// safeRedirect reports whether an address may be sent as a Location (or
// handed to the page to go to): a relative path on this server, or an
// absolute http(s) address. It refuses other schemes (javascript:, data:…)
// and the forms a browser reads as another host: //host, /\host, and any
// backslash, space or control character a browser would drop or rewrite.
func safeRedirect(v string) bool {
	if v == "" {
		return false
	}
	for _, c := range v {
		if c <= ' ' || c == 0x7f || c == '\\' {
			return false
		}
	}
	u, err := url.Parse(v)
	if err != nil {
		return false
	}
	if u.Scheme != "" {
		s := strings.ToLower(u.Scheme)
		return (s == "http" || s == "https") && u.Host != ""
	}
	return !strings.HasPrefix(v, "//") && u.Host == ""
}

// writeAnswer sends the response a workflow chose. Headers that would act on
// capivaraflow's origin are dropped, a Location must pass safeRedirect, and
// capivaraflow's own security headers are written last, so they always win.
func writeAnswer(w http.ResponseWriter, a nodes.HTTPResponse) {
	h := w.Header()
	for k, v := range a.Headers {
		if strings.ContainsAny(k+v, "\r\n") || !answerHeaderAllowed(k) {
			continue
		}
		if strings.EqualFold(k, "Location") {
			if v = strings.TrimSpace(v); !safeRedirect(v) {
				continue
			}
		}
		h.Set(k, v)
	}
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
	// A workflow's page is served from capivaraflow's own origin; the sandbox
	// gives it an origin of its own, so its scripts cannot act as the
	// signed-in member who opens it.
	h.Set("Content-Security-Policy", "sandbox allow-scripts allow-forms allow-popups allow-modals allow-downloads")
	if a.Status == 0 {
		a.Status = http.StatusOK
	}
	w.WriteHeader(a.Status)
	if len(a.Body) > 0 && a.Status != http.StatusNoContent && a.Status != http.StatusNotModified {
		_, _ = w.Write(a.Body)
	}
}
