package ctl

import (
	"strings"
	"testing"
)

// A name that nobody can open yet says so, with what opens it.
func TestHTTPSSaysWhatOpensTheName(t *testing.T) {
	st := httpsStatus{Enabled: true, Provider: "duckdns", Domain: "harbor-coffee.duckdns.org", IP: "192.168.1.20", AutoIP: true, State: "issued"}
	for closed, want := range map[string]string{
		"ports":   "sudo capi local install --public-ports",
		"address": "address: 0.0.0.0",
		"":        "",
	} {
		st.Closed = closed
		out := cliStdout(t, func() { printHTTPS(st) })
		if says := strings.Contains(out, "Nobody on the network can open this name yet"); says != (closed != "") {
			t.Errorf("closed %q: %s", closed, out)
		}
		if !strings.Contains(out, want) {
			t.Errorf("closed %q does not say %q: %s", closed, want, out)
		}
	}
}
