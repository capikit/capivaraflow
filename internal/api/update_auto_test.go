package api

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"capivaraflow/internal/auth"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/update"
)

// Only administrators read or change the automatic update setting, never
// with a read-only key; the time must be HH:MM.
func TestAutoUpdateSetting(t *testing.T) {
	f := ctlServer(t)
	ctx := context.Background()
	k := &update.Checker{Client: &update.Client{API: "http://127.0.0.1:1"}, Current: "v0.1.0",
		RequestFile: filepath.Join(t.TempDir(), "request")}
	f.api.AutoUpdate = &update.Auto{Source: k, Get: f.st.Setting, Set: f.st.SetSetting,
		Apply: func(context.Context, string) (string, error) { return "", nil }}

	call := func(method, token, body string) (int, map[string]any) {
		t.Helper()
		req, _ := http.NewRequest(method, f.server+"/api/v1/update/auto", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(res.Body).Decode(&out)
		return res.StatusCode, out
	}
	admin := os.Getenv("CAPIVARAFLOW_TOKEN")

	code, out := call("GET", admin, "")
	if code != http.StatusOK || out["mode"] != "notify" || out["at"] != "04:00" || out["source"] != "config" || out["available"] != true {
		t.Fatalf("default: %d %v", code, out)
	}
	code, out = call("PUT", admin, `{"mode":"auto","at":"03:15"}`)
	if code != http.StatusOK || out["mode"] != "auto" || out["at"] != "03:15" || out["source"] != "panel" || out["next"] == nil {
		t.Fatalf("save: %d %v", code, out)
	}
	for _, bad := range []string{`{"mode":"auto","at":"3:15"}`, `{"mode":"auto","at":"24:00"}`, `{"mode":"auto","at":"12:60"}`, `{"mode":"sometimes","at":"03:00"}`} {
		if code, _ := call("PUT", admin, bad); code != http.StatusBadRequest {
			t.Fatalf("%s: %d", bad, code)
		}
	}
	if s, _ := f.api.AutoUpdate.Settings(ctx); s.At != "03:15" {
		t.Fatalf("a refused change was kept: %+v", s)
	}
	evs, _ := f.st.ListAudit(ctx, domain.AuditQuery{ActionPrefix: "instance.update.settings"})
	if len(evs) != 1 {
		t.Fatalf("audit: %d events", len(evs))
	}

	reader, hash, _ := auth.NewToken("lf_")
	if _, err := f.st.CreateAPIKey(ctx, f.admin.ID, "reader", reader[:10], hash, []string{"api"}, true); err != nil {
		t.Fatal(err)
	}
	if code, _ := call("PUT", reader, `{"mode":"notify","at":"04:00"}`); code != http.StatusForbidden {
		t.Fatalf("a read-only key: %d", code)
	}
	ana := &domain.User{Email: "ana@example.com", Name: "Ana"}
	if err := f.st.CreateUser(ctx, ana); err != nil {
		t.Fatal(err)
	}
	ak := f.key(t, ana.ID, "ana")
	if code, _ := call("GET", ak, ""); code != http.StatusForbidden {
		t.Fatalf("not an administrator reads: %d", code)
	}
	if code, _ := call("PUT", ak, `{"mode":"notify","at":"04:00"}`); code != http.StatusForbidden {
		t.Fatalf("not an administrator changes: %d", code)
	}

	// a server that is not a service cannot turn it on
	k.RequestFile = ""
	if code, _ := call("PUT", admin, `{"mode":"auto","at":"04:00"}`); code != http.StatusBadRequest {
		t.Fatalf("not a service: %d", code)
	}
	if code, out := call("GET", admin, ""); code != http.StatusOK || out["unavailable"] != "no-service" {
		t.Fatalf("not a service, status: %d %v", code, out)
	}
}
