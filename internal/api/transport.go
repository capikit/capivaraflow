package api

import (
	"context"
	"net"
	"net/http"
	"strings"
)

// ctxHTTPS marks a request that reached capivaraflow over HTTPS: directly,
// or through a trusted proxy that says so.
const ctxHTTPS ctxKey = 101

// hstsValue keeps browsers on HTTPS for a year once they have seen it over
// HTTPS. No includeSubDomains: other names under the domain are not ours.
const hstsValue = "max-age=31536000"

// transportSecurity runs before realIP, while the peer is still the
// connection's own address: it notes whether the request came over HTTPS
// (TLS here, or X-Forwarded-Proto: https from a trusted proxy; anyone else's
// header is ignored) and then sends Strict-Transport-Security, but only on
// such a request or when cookies are Secure anyway. Over plain HTTP the
// header would be ignored at best and lock a plain-HTTP install out at worst.
func (s *Server) transportSecurity(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		https := r.TLS != nil
		if !https && strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https") {
			if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
				if _, internal := internalFrom(r); !internal && s.trustedPeer(net.ParseIP(host)) {
					https = true
				}
			}
		}
		if https {
			r = r.WithContext(context.WithValue(r.Context(), ctxHTTPS, true))
		}
		if s.secureRequest(r) {
			w.Header().Set("Strict-Transport-Security", hstsValue)
		}
		next.ServeHTTP(w, r)
	})
}

// secureRequest reports whether the request is (or must be treated as)
// HTTPS: TLS here, a trusted proxy's X-Forwarded-Proto: https, secure_cookies
// on, or a request for the panel's own domain when secure_cookies was left
// unset. Session cookies are marked Secure on such requests.
func (s *Server) secureRequest(r *http.Request) bool {
	if s.SecureCookies || r.TLS != nil {
		return true
	}
	if host := s.panelHost(); s.SecurePanel && host != "" && requestHost(r) == host {
		return true
	}
	v, _ := r.Context().Value(ctxHTTPS).(bool)
	return v
}

// panelHost is the panel's own domain now, "" without one.
func (s *Server) panelHost() string {
	if s.PanelHost == nil {
		return ""
	}
	return s.PanelHost()
}

// requestHost is the request's host name, lower case, without port or
// trailing dot.
func requestHost(r *http.Request) string {
	h := r.Host
	if host, _, err := net.SplitHostPort(h); err == nil {
		h = host
	}
	return strings.TrimSuffix(strings.ToLower(h), ".")
}
