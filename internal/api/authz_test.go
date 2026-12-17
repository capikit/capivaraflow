package api

import (
	"context"
	"io"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"capivaraflow/internal/auth"
	"capivaraflow/internal/domain"
)

// tenants is the fixture's admin with workspace A, and a second user who
// owns only workspace B.
type tenants struct {
	*ctlFixture
	keyA, keyB string
	wsB        string
	userB      domain.User
}

func twoTenants(t *testing.T) tenants {
	t.Helper()
	f := ctlServer(t)
	ctx := context.Background()
	b := &domain.User{Email: "b@example.com", Name: "B"}
	if err := f.st.CreateUser(ctx, b); err != nil {
		t.Fatal(err)
	}
	wsB, err := f.st.CreateWorkspace(ctx, "B", b.ID)
	if err != nil {
		t.Fatal(err)
	}
	return tenants{ctlFixture: f, keyA: os.Getenv("CAPIVARAFLOW_TOKEN"), keyB: f.key(t, b.ID, "b"), wsB: wsB.ID, userB: *b}
}

// A member of one workspace cannot list the versions of a workflow of
// another workspace by naming its id under their own workspace.
func TestVersionsStayInTheirWorkspace(t *testing.T) {
	f := twoTenants(t)
	ctx := context.Background()
	wf := &domain.Workflow{WorkspaceID: f.ws, Name: "secret", CreatedBy: f.admin.ID}
	if err := f.st.CreateWorkflow(ctx, wf); err != nil {
		t.Fatal(err)
	}
	if _, err := f.st.PublishWorkflow(ctx, *wf, "v1", f.admin.ID); err != nil {
		t.Fatal(err)
	}
	code, body, _ := doReq(t, "GET", f.server+"/api/v1/workspaces/"+f.wsB+"/workflows/"+wf.ID+"/versions", f.keyB, nil)
	if code != http.StatusNotFound {
		t.Fatalf("B listing A's versions: %d %s, want 404", code, body)
	}
	code, body, _ = doReq(t, "GET", f.server+"/api/v1/workspaces/"+f.ws+"/workflows/"+wf.ID+"/versions", f.keyA, nil)
	if code != http.StatusOK || !strings.Contains(body, `"number":1`) {
		t.Fatalf("A listing own versions: %d %s", code, body)
	}
}

// session signs a user in as the panel would and returns the cookie value.
func (f *ctlFixture) session(t *testing.T, userID string) string {
	t.Helper()
	token, hash, err := auth.NewToken("")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.st.CreateSession(context.Background(), hash, userID, "test", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	return token
}

// send makes a request with a JSON body and the given headers.
func send(t *testing.T, method, url, body string, headers map[string]string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Requested-With", "capivaraflow")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

// countHashes replaces the password hasher with one that counts its calls.
func countHashes(t *testing.T) *atomic.Int32 {
	t.Helper()
	var n atomic.Int32
	orig := hashPasswordFunc
	hashPasswordFunc = func(pw string) (string, error) { n.Add(1); return orig(pw) }
	t.Cleanup(func() { hashPasswordFunc = orig })
	return &n
}

// Once an account exists, /setup refuses at once, before any costly hash;
// a closed invite does too; an overlong password is refused.
func TestSetupRefusesBeforeHashing(t *testing.T) {
	f := ctlServer(t)
	hashes := countHashes(t)
	account := `{"name":"X","email":"x@example.com","password":"long enough password"}`
	if code, body := send(t, "POST", f.server+"/api/v1/setup", account, nil); code != http.StatusConflict {
		t.Fatalf("setup with a user present: %d %s, want 409", code, body)
	}
	if code, body := send(t, "POST", f.server+"/api/v1/invite/no-such-token", account, nil); code != http.StatusNotFound {
		t.Fatalf("closed invite: %d %s, want 404", code, body)
	}
	if n := hashes.Load(); n != 0 {
		t.Fatalf("%d passwords were hashed for requests that were refused", n)
	}
	long := `{"name":"Y","email":"y@example.com","password":"` + strings.Repeat("a", 257) + `"}`
	cookie := map[string]string{"Cookie": sessionCookie + "=" + f.session(t, f.admin.ID)}
	if code, body := send(t, "POST", f.server+"/api/v1/users", long, cookie); code != http.StatusBadRequest {
		t.Fatalf("overlong password: %d %s, want 400", code, body)
	}
	if code, body := send(t, "PATCH", f.server+"/api/v1/auth/me", `{"currentPassword":"x","newPassword":"`+strings.Repeat("a", 257)+`"}`, cookie); code != http.StatusBadRequest {
		t.Fatalf("overlong new password: %d %s, want 400", code, body)
	}
	if n := hashes.Load(); n != 0 {
		t.Fatalf("%d overlong passwords were hashed", n)
	}
	ok := `{"name":"Z","email":"z@example.com","password":"` + strings.Repeat("a", 256) + `"}`
	if code, body := send(t, "POST", f.server+"/api/v1/users", ok, cookie); code != http.StatusCreated || hashes.Load() != 1 {
		t.Fatalf("256-byte password: %d %s, hashes %d", code, body, hashes.Load())
	}
}
