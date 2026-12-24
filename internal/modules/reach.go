package modules

import (
	"context"
	"crypto/tls"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"capivaraflow/internal/netguard"
	"capivaraflow/internal/script"
)

// server is the person's own server a connection points to (CredentialSpec.HostFrom).
type server struct {
	scheme, host string
	skipTLS      bool
}

type reachKey struct{}

// reaching lets the requests made with ctx call the server written in the
// connection, exactly as written: that scheme, name and port.
func reaching(ctx context.Context, spec CredentialSpec, cred map[string]any) context.Context {
	if spec.HostFrom == "" {
		return ctx
	}
	u, err := url.Parse(strings.TrimSpace(credString(cred, spec.HostFrom)))
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return ctx
	}
	skip, _ := strconv.ParseBool(script.Stringify(cred[spec.SkipTLSFrom]))
	return context.WithValue(ctx, reachKey{}, &server{scheme: u.Scheme, host: hostPort(u), skipTLS: skip})
}

func ownServer(ctx context.Context) *server {
	s, _ := ctx.Value(reachKey{}).(*server)
	return s
}

func (s *server) is(u *url.URL) bool { return u.Scheme == s.scheme && hostPort(u) == s.host }

func hostPort(u *url.URL) string {
	port := u.Port()
	if port == "" {
		port = map[string]string{"http": "80", "https": "443"}[u.Scheme]
	}
	return strings.ToLower(u.Hostname()) + ":" + port
}

// skipTLSTransport still passes the outbound guard.
func skipTLSTransport() http.RoundTripper {
	tr := netguard.Transport()
	tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec // the person's choice, for their own server
	return tr
}
