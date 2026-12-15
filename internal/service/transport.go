package service

import (
	"crypto/tls"
	"net/http"
)

// The health check talks to this machine's own server, whose certificate
// may be self-signed or for a public name only.
func insecureTransport() http.RoundTripper {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec // local health check only
	return t
}
