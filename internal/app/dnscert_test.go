package app

import (
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

// The same port answers plain HTTP and TLS.
func TestDualListener(t *testing.T) {
	ts := httptest.NewUnstartedServer(nil) // only for its throwaway certificate
	ts.StartTLS()
	cert := ts.TLS.Certificates[0]
	ts.Close()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	cfg := &tls.Config{Certificates: []tls.Certificate{cert}, NextProtos: []string{"h2", "http/1.1"}}
	srv := &http.Server{TLSConfig: cfg, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS != nil {
			io.WriteString(w, "tls "+r.Proto)
			return
		}
		io.WriteString(w, "plain")
	})}
	go srv.Serve(newDualListener(ln, cfg))
	defer srv.Close()
	get := func(c *http.Client, url string) string {
		res, err := c.Get(url)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return string(b)
	}
	addr := ln.Addr().String()
	if got := get(http.DefaultClient, "http://"+addr); got != "plain" {
		t.Fatalf("plain: %q", got)
	}
	secure := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, ForceAttemptHTTP2: true}}
	if got := get(secure, "https://"+addr); got != "tls HTTP/2.0" {
		t.Fatalf("tls: %q", got)
	}
}
