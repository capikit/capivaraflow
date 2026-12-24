package ctl

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// capi infra status (and capi infra alone) shows the overview; capi
// workflows plan shows what publishing would change.
func TestInfraStatusAndPlan(t *testing.T) {
	failed := true
	covServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/infra/summary"):
			sum := map[string]any{"kinds": map[string]any{"container": map[string]int{"total": 2, "ok": 1, "bad": 1}},
				"containers": map[string]int{"total": 3, "ok": 2, "off": 1}, "failed": []any{}}
			if failed {
				sum["failed"] = []any{map[string]string{"kind": "container", "name": "broken", "reason": "ImageError", "message": "no image nope:1"},
					map[string]string{"kind": "job", "name": "nightly", "reason": "LastRunFailed"}}
			}
			json.NewEncoder(w).Encode(sum)
		case strings.HasSuffix(r.URL.Path, "/workflows"):
			json.NewEncoder(w).Encode([]map[string]any{{"id": "wf1", "name": "Shop"}, {"id": "wf2", "name": "Empty"}, {"id": "wf3", "name": "Broken"}})
		case strings.HasSuffix(r.URL.Path, "/wf1/infra/plan"):
			json.NewEncoder(w).Encode(map[string]any{"results": []map[string]any{{"kind": "config", "name": "cfg-shop", "action": "created", "dryRun": true}}})
		case strings.HasSuffix(r.URL.Path, "/wf3/infra/plan"):
			http.Error(w, `{"error":{"message":"broken draft"}}`, 400)
		case strings.HasSuffix(r.URL.Path, "/wf2/infra/plan"):
			json.NewEncoder(w).Encode(map[string]any{"results": []any{}})
		default:
			http.Error(w, `{"error":{"message":"no"}}`, 404)
		}
	})
	out, _, err := run(t, "infra", "status")
	if err != nil || !strings.Contains(out, "KIND") || !strings.Contains(out, "containers") ||
		!strings.Contains(out, "Not working (2):") || !strings.Contains(out, "container/broken: no image nope:1") || !strings.Contains(out, "job/nightly: LastRunFailed") {
		t.Fatalf("status: %q %v", out, err)
	}
	failed = false
	out, _, err = run(t, "infra")
	if err != nil || !strings.Contains(out, "Everything works.") {
		t.Fatalf("infra alone: %q %v", out, err)
	}
	out, _, err = run(t, "infra", "status", "-o", "json")
	if err != nil || !strings.Contains(out, `"kinds"`) || strings.Contains(out, "Everything works") {
		t.Fatalf("json: %q %v", out, err)
	}
	if _, _, err := run(t, "infra", "bogus"); err == nil {
		t.Fatal("capi infra takes no argument")
	}

	out, _, err = run(t, "workflow", "plan", "Shop")
	if err != nil || !strings.Contains(out, "cfg-shop") {
		t.Fatalf("plan: %q %v", out, err)
	}
	out, _, err = run(t, "workflow", "plan", "Empty")
	if err != nil || !strings.Contains(out, "Publishing changes no infrastructure.") {
		t.Fatalf("empty plan: %q %v", out, err)
	}
	if _, _, err := run(t, "workflow", "plan", "Broken"); err == nil {
		t.Fatal("a plan error is returned")
	}
	if _, _, err := run(t, "workflow", "plan", "Nope"); err == nil {
		t.Fatal("plan of a missing workflow")
	}
	out, _, err = run(t, "workflow", "plan", "Shop", "-o", "json")
	if err != nil || !strings.Contains(out, `"cfg-shop"`) {
		t.Fatalf("plan json: %q %v", out, err)
	}
}
