package api

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

// While the server restarts, /health says what it waits for and until when,
// and an administrator can stop that wait.
func TestRestartNow(t *testing.T) {
	f := ctlServer(t)
	call := func(method, path, token string) *http.Response {
		t.Helper()
		req, _ := http.NewRequest(method, f.server+"/api/v1"+path, strings.NewReader("{}"))
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { res.Body.Close() })
		return res
	}
	admin := os.Getenv("CAPIVARAFLOW_TOKEN")
	if res := call("POST", "/restart/now", admin); res.StatusCode != http.StatusConflict {
		t.Fatalf("not restarting: %d, want 409", res.StatusCode)
	}

	until := time.Now().Add(10 * time.Minute)
	f.api.Engine.Drain()
	f.api.Engine.WaitUntil(until)
	var h struct {
		Status    string    `json:"status"`
		Running   *int      `json:"running"`
		Answering *int      `json:"answering"`
		Until     time.Time `json:"until"`
	}
	if err := json.NewDecoder(call("GET", "/health", admin).Body).Decode(&h); err != nil {
		t.Fatal(err)
	}
	if h.Status != "draining" || h.Running == nil || h.Answering == nil || h.Until.Sub(until).Abs() > time.Second {
		t.Fatalf("health while draining: %+v", h)
	}

	// Only an instance administrator stops the wait.
	u := f.admin
	u.ID, u.Email, u.IsAdmin = "", "member@example.com", false
	if err := f.st.CreateUser(t.Context(), &u); err != nil {
		t.Fatal(err)
	}
	if res := call("POST", "/restart/now", f.key(t, u.ID, "member")); res.StatusCode != http.StatusForbidden {
		t.Fatalf("a member: %d, want 403", res.StatusCode)
	}
	res := call("POST", "/restart/now", admin)
	var cut map[string]int
	if res.StatusCode != http.StatusAccepted || json.NewDecoder(res.Body).Decode(&cut) != nil {
		t.Fatalf("restart now: %d", res.StatusCode)
	}
	select {
	case <-f.api.Engine.WaitStopped():
	default:
		t.Fatal("the wait goes on")
	}
	if _, ok := cut["answersCut"]; !ok {
		t.Errorf("answer: %v", cut)
	}
}
