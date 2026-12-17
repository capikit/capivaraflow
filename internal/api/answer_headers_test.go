package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"capivaraflow/internal/nodes"
)

// A workflow's answer to a webhook cannot set cookies or weaken the
// security headers of capivaraflow's origin, and cannot redirect to a script
// or to another host written in a form a browser bends.
func TestWebhookAnswerHeaders(t *testing.T) {
	answer := func(headers map[string]string) http.Header {
		h := securityHeaders(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			writeAnswer(w, nodes.HTTPResponse{Status: 302, Headers: headers, Body: []byte("x")})
		}))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("POST", "/webhook/x", nil))
		return w.Header()
	}
	got := answer(map[string]string{
		"Set-Cookie":                          "capivaraflow_session=attacker; Path=/",
		"set-cookie2":                         "a=b",
		"Content-Security-Policy":             "default-src *",
		"content-security-policy-report-only": "default-src *",
		"Strict-Transport-Security":           "max-age=0",
		"X-Frame-Options":                     "ALLOWALL",
		"X-Content-Type-Options":              "sniff",
		"Access-Control-Allow-Origin":         "*",
		"Access-Control-Allow-Credentials":    "true",
		"Clear-Site-Data":                     `"*"`,
		"Refresh":                             "0; url=https://evil.example",
		"Connection":                          "close",
		"Keep-Alive":                          "timeout=5",
		"Transfer-Encoding":                   "chunked",
		"TE":                                  "trailers",
		"Trailer":                             "X",
		"Upgrade":                             "websocket",
		"Proxy-Authenticate":                  "Basic",
		"Referrer-Policy":                     "unsafe-url",
		"Location":                            "//evil.example",
		"X-Custom":                            "kept",
		"Content-Type":                        "text/html",
	})
	for _, k := range []string{"Set-Cookie", "Set-Cookie2", "Content-Security-Policy-Report-Only", "Strict-Transport-Security",
		"Access-Control-Allow-Origin", "Access-Control-Allow-Credentials", "Clear-Site-Data", "Refresh", "Connection",
		"Keep-Alive", "Transfer-Encoding", "Te", "Trailer", "Upgrade", "Proxy-Authenticate", "Location"} {
		if v := got.Values(k); len(v) > 0 {
			t.Errorf("%s reached the answer: %v", k, v)
		}
	}
	if !strings.HasPrefix(got.Get("Content-Security-Policy"), "sandbox") || len(got.Values("Content-Security-Policy")) != 1 {
		t.Errorf("CSP: %v", got.Values("Content-Security-Policy"))
	}
	if got.Get("X-Frame-Options") != "DENY" || got.Get("X-Content-Type-Options") != "nosniff" || got.Get("Referrer-Policy") != "strict-origin-when-cross-origin" {
		t.Errorf("security headers overwritten: %v", got)
	}
	if got.Get("X-Custom") != "kept" || got.Get("Content-Type") != "text/html" {
		t.Errorf("ordinary headers lost: %v", got)
	}

	for loc, ok := range map[string]bool{
		"/thanks":                   true,
		"thanks?x=1":                true,
		"https://example.com/a?b=c": true,
		"http://example.com":        true,
		" https://example.com ":     true, // trimmed
		"//evil.example":            false,
		"/\\evil.example":           false,
		"\\\\evil.example":          false,
		"/\t/evil.example":          false,
		"javascript:alert(1)":       false,
		"JavaScript:alert(1)":       false,
		"data:text/html,x":          false,
		"ftp://example.com":         false,
		"https:evil.example":        false,
		"https:///evil.example":     false,
	} {
		got := answer(map[string]string{"Location": loc}).Get("Location")
		if ok && got == "" || !ok && got != "" {
			t.Errorf("Location %q: answered %q, allowed want %v", loc, got, ok)
		}
	}
}
