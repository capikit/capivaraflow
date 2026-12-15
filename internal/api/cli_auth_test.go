package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"capivaraflow/internal/auth"
)

func TestTerminalSignIn(t *testing.T) {
	f := ctlServer(t)
	ctx := context.Background()
	cookie, _, _ := auth.NewToken("s_")
	if err := f.st.CreateSession(ctx, auth.HashToken(cookie), f.admin.ID, "test", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	call := func(method, path string, body any, signedIn bool, out any) int {
		t.Helper()
		b, _ := json.Marshal(body)
		req, _ := http.NewRequest(method, f.server+"/api/v1"+path, bytes.NewReader(b))
		req.Header.Set("Content-Type", "application/json")
		if signedIn {
			req.AddCookie(&http.Cookie{Name: sessionCookie, Value: cookie})
			req.Header.Set("X-Requested-With", "capivaraflow")
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if out != nil {
			_ = json.NewDecoder(res.Body).Decode(out)
		}
		return res.StatusCode
	}
	var start struct{ Code, Secret, Path string }
	if c := call("POST", "/cli-auth", map[string]any{"name": "laptop\x07"}, false, &start); c != 201 || len(start.Code) != 9 || start.Secret == "" {
		t.Fatalf("start %d %+v", c, start)
	}
	var poll struct{ Status, Token, Workspace string }
	if call("POST", "/cli-auth/poll", map[string]any{"code": start.Code, "secret": start.Secret}, false, &poll); poll.Status != "pending" {
		t.Fatalf("pending: %+v", poll)
	}
	// A wrong secret learns nothing.
	if c := call("POST", "/cli-auth/poll", map[string]any{"code": start.Code, "secret": "x"}, false, nil); c != 410 {
		t.Fatalf("wrong secret: %d", c)
	}
	// Only a person signed in to the panel can see or answer it.
	if c := call("GET", "/cli-auth/"+start.Code, nil, false, nil); c != 401 {
		t.Fatalf("anonymous view: %d", c)
	}
	var view struct{ Name string }
	if c := call("GET", "/cli-auth/"+strings.ToLower(start.Code), nil, true, &view); c != 200 || view.Name != "laptop" {
		t.Fatalf("view %d %+v", c, view)
	}
	if c := call("POST", "/cli-auth/"+start.Code, map[string]any{"approve": true, "workspace": "not-mine"}, true, nil); c != 400 && c != 422 {
		t.Fatalf("other workspace: %d", c)
	}
	if c := call("POST", "/cli-auth/"+start.Code, map[string]any{"approve": true, "workspace": f.ws}, true, nil); c != 200 {
		t.Fatalf("approve: %d", c)
	}
	if call("POST", "/cli-auth/poll", map[string]any{"code": start.Code, "secret": start.Secret}, false, &poll); poll.Status != "approved" || !strings.HasPrefix(poll.Token, "lf_") || poll.Workspace != f.ws {
		t.Fatalf("approved: %+v", poll)
	}
	// Handed out once.
	if c := call("POST", "/cli-auth/poll", map[string]any{"code": start.Code, "secret": start.Secret}, false, nil); c != 410 {
		t.Fatalf("second collect: %d", c)
	}
	// The key works.
	req, _ := http.NewRequest("GET", f.server+"/api/v1/auth/me", nil)
	req.Header.Set("Authorization", "Bearer "+poll.Token)
	res, err := http.DefaultClient.Do(req)
	if err != nil || res.StatusCode != 200 {
		t.Fatalf("key: %v %v", res.StatusCode, err)
	}
	res.Body.Close()

	// Refused requests say so.
	call("POST", "/cli-auth", map[string]any{"name": "other"}, false, &start)
	call("POST", "/cli-auth/"+start.Code, map[string]any{"approve": false}, true, nil)
	if call("POST", "/cli-auth/poll", map[string]any{"code": start.Code, "secret": start.Secret}, false, &poll); poll.Status != "denied" {
		t.Fatalf("denied: %+v", poll)
	}
}
