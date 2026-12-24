package app

import (
	"slices"
	"testing"

	"capivaraflow/internal/config"
	"capivaraflow/internal/netguard"
)

func TestServedPorts(t *testing.T) {
	got := servedPorts(&config.Config{Address: "0.0.0.0", Port: "7731", HTTPAddr: ":80", HTTPSAddr: ":443", TCPPorts: "30000-30999"})
	want := []netguard.Ports{{From: 7731, To: 7731}, {From: 80, To: 80}, {From: 443, To: 443}, {From: 30000, To: 30999}}
	if !slices.Equal(got, want) {
		t.Errorf("got %v", got)
	}
	if got := servedPorts(&config.Config{Address: "127.0.0.1", Port: "7731", HTTPAddr: "[::1]:80"}); len(got) != 0 {
		t.Errorf("ports of loopback are not served to anyone: %v", got)
	}
}
