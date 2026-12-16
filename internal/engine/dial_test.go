package engine

import "testing"

// Only a single-label name that is not this machine can be an application.
func TestAppName(t *testing.T) {
	for host, want := range map[string]bool{
		"clientes-postgres": true, "db": true,
		"localhost": false, "127.0.0.1": false, "::1": false, "db.example.com": false, "": false,
	} {
		if got := appName(host); got != want {
			t.Errorf("appName(%q) = %v, want %v", host, got, want)
		}
	}
}
