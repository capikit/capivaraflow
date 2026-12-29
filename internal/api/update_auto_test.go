package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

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
	if code != http.StatusOK || out["mode"] != "notify" || out["at"] != "04:00" || out["schedule"] != "0 4 * * *" || out["source"] != "config" || out["available"] != true {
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
	if out["schedule"] != "15 3 * * *" {
		t.Fatalf("schedule from at: %v", out)
	}
	if s, _ := f.api.AutoUpdate.Settings(ctx); s.At != "03:15" {
		t.Fatalf("a refused change was kept: %+v", s)
	}
	code, out = call("PUT", admin, `{"mode":"auto","schedule":"30 2 * * 1-5"}`)
	if code != http.StatusOK || out["schedule"] != "30 2 * * 1-5" || out["at"] != "02:30" || out["next"] == nil {
		t.Fatalf("save a schedule: %d %v", code, out)
	}
	for _, bad := range []string{`{"mode":"auto","schedule":"0 4 * *"}`, `{"mode":"auto","schedule":"0 25 * * *"}`, `{"mode":"auto","schedule":"@daily"}`} {
		if code, out := call("PUT", admin, bad); code != http.StatusBadRequest || !strings.Contains(fmt.Sprint(out), "cron") {
			t.Fatalf("%s: %d %v", bad, code, out)
		}
	}
	if s, _ := f.api.AutoUpdate.Settings(ctx); s.Cron() != "30 2 * * 1-5" {
		t.Fatalf("a refused schedule was kept: %+v", s)
	}
	evs, _ := f.st.ListAudit(ctx, domain.AuditQuery{ActionPrefix: "instance.update.settings"})
	if len(evs) != 2 {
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

// The preview of a cron line: the next times, or a 400 that says why.
func TestScheduleNext(t *testing.T) {
	f := ctlServer(t)
	get := func(q string) (int, map[string]any) {
		t.Helper()
		req, _ := http.NewRequest("GET", f.server+"/api/v1/schedule/next?"+q, nil)
		req.Header.Set("Authorization", "Bearer "+os.Getenv("CAPIVARAFLOW_TOKEN"))
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(res.Body).Decode(&out)
		return res.StatusCode, out
	}
	code, out := get("cron=" + url.QueryEscape("0 4 * * 1"))
	next, _ := out["next"].([]any)
	if code != http.StatusOK || len(next) != 3 {
		t.Fatalf("weekly: %d %v", code, out)
	}
	for _, v := range next {
		at, err := time.Parse(time.RFC3339, v.(string))
		if err != nil || at.Weekday() != time.Monday || at.Hour() != 4 || at.Minute() != 0 {
			t.Fatalf("not Monday 04:00: %v %v", v, err)
		}
	}
	// The same line in the clock of another place.
	code, out = get("n=1&timezone=Asia/Tokyo&cron=" + url.QueryEscape("30 8 * * *"))
	if next, _ = out["next"].([]any); code != http.StatusOK || len(next) != 1 || !strings.HasSuffix(next[0].(string), "T08:30:00+09:00") {
		t.Fatalf("in Tokyo: %d %v", code, out)
	}
	if code, out := get("timezone=Nowhere/Land&cron=" + url.QueryEscape("30 8 * * *")); code != http.StatusBadRequest || !strings.Contains(fmt.Sprint(out), "Nowhere/Land") {
		t.Fatalf("a place that does not exist: %d %v", code, out)
	}
	if code, out := get("cron=" + url.QueryEscape("0 4 * * *") + "&n=5"); code != http.StatusOK || len(out["next"].([]any)) != 5 {
		t.Fatalf("n=5: %d %v", code, out)
	}
	for _, bad := range []string{"", "cron=" + url.QueryEscape("0 4 * *"), "cron=" + url.QueryEscape("61 4 * * *"), "cron=" + url.QueryEscape("TZ=UTC")} {
		if code, _ := get(bad); code != http.StatusBadRequest {
			t.Fatalf("%q: %d", bad, code)
		}
	}
}
