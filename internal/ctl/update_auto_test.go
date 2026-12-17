package ctl

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestUpdateAutoSetsTheServer(t *testing.T) {
	saved := map[string]string{"mode": "notify", "at": "04:00"}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/update/auto" {
			http.NotFound(w, r)
			return
		}
		if r.Method == http.MethodPut {
			b, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(b, &saved)
		}
		_ = json.NewEncoder(w).Encode(saved)
	}))
	defer srv.Close()
	c, err := NewClient(Settings{Server: srv.URL, Token: "t"})
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	_, w, _ := os.Pipe()
	os.Stdout = w
	defer func() { os.Stdout = old }()
	if err := autoUpdate(context.Background(), c, "05:30"); err != nil {
		t.Fatal(err)
	}
	if saved["mode"] != "auto" || saved["at"] != "05:30" {
		t.Fatalf("auto at 05:30 not sent: %v", saved)
	}
	if err := autoUpdate(context.Background(), c, " OFF "); err != nil {
		t.Fatal(err)
	}
	if saved["mode"] != "notify" || !strings.HasPrefix(saved["at"], "05:30") {
		t.Fatalf("off must keep the time and only notify: %v", saved)
	}
}
