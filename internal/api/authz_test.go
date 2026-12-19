package api

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"capivaraflow/internal/auth"
	"capivaraflow/internal/container"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/jobs"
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

// heldEngine runs containers that keep running until they are stopped.
type heldEngine struct {
	container.Engine
	mu   sync.Mutex
	n    int
	ctrs map[string]chan int
}

func (e *heldEngine) EnsureImage(context.Context, string, container.Auth, bool, container.Progress) error {
	return nil
}

func (e *heldEngine) Run(context.Context, container.Spec) (container.Info, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.n++
	id := fmt.Sprintf("c%d", e.n)
	e.ctrs[id] = make(chan int, 1)
	return container.Info{ID: id}, nil
}

func (e *heldEngine) ctr(id string) chan int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.ctrs[id]
}

func (e *heldEngine) Wait(ctx context.Context, id string) (int, error) {
	select {
	case code := <-e.ctr(id):
		return code, nil
	case <-ctx.Done():
		return -1, ctx.Err()
	}
}

func (e *heldEngine) Stop(_ context.Context, id string, _ time.Duration) error {
	select {
	case e.ctr(id) <- 137:
	default:
	}
	return nil
}

func (e *heldEngine) Remove(context.Context, string, bool) error { return nil }

func (e *heldEngine) Logs(context.Context, string, int) ([]container.LogLine, error) { return nil, nil }

// A job's run is stopped only through its own job: naming another
// workspace's run under one's own job finds nothing.
func TestJobRunStopsOnlyThroughItsJob(t *testing.T) {
	f := twoTenants(t)
	ctx := context.Background()
	runner := jobs.New(f.st, &heldEngine{ctrs: map[string]chan int{}}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	f.api.Infra.Jobs = runner
	ja, err := f.st.SaveJob(ctx, domain.Job{WorkspaceID: f.ws, Name: "a-job", Image: "test/app:1"})
	if err != nil {
		t.Fatal(err)
	}
	jb, err := f.st.SaveJob(ctx, domain.Job{WorkspaceID: f.wsB, Name: "b-job", Image: "test/app:1"})
	if err != nil {
		t.Fatal(err)
	}
	run, err := runner.Launch(ctx, ja, "manual", nil)
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for runner.Running(ja.ID) != 1 {
		if time.Now().After(deadline) {
			t.Fatal("the run never started")
		}
		time.Sleep(10 * time.Millisecond)
	}
	stop := func() io.Reader { return strings.NewReader(`{"args":{"run":"` + run.ID + `"}}`) }
	code, body, _ := doReq(t, "POST", f.server+"/api/v1/workspaces/"+f.wsB+"/infra/job/"+jb.Name+"/actions/stop", f.keyB, stop())
	if code != http.StatusNotFound {
		t.Fatalf("B stopping A's run through B's job: %d %s, want 404", code, body)
	}
	if runner.Running(ja.ID) != 1 {
		t.Fatal("A's run was stopped from another workspace")
	}
	code, body, _ = doReq(t, "POST", f.server+"/api/v1/workspaces/"+f.ws+"/infra/job/"+ja.Name+"/actions/stop", f.keyA, stop())
	if code != http.StatusOK {
		t.Fatalf("A stopping own run: %d %s, want 200", code, body)
	}
	for runner.Running(ja.ID) != 0 {
		if time.Now().After(deadline) {
			t.Fatal("the run did not stop")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// "Sign out everywhere" ends the account's sessions and revokes its API
// keys; a password change ends the other sessions but keeps the keys.
func TestSignOutEverywhereRevokesKeys(t *testing.T) {
	f := twoTenants(t)
	me := f.server + "/api/v1/auth/me"
	if code, _, _ := doReq(t, "GET", me, f.keyB, nil); code != http.StatusOK {
		t.Fatalf("B's key before: %d", code)
	}
	bSession := f.session(t, f.userB.ID)
	admin := map[string]string{"Cookie": sessionCookie + "=" + f.session(t, f.admin.ID)}
	if code, body := send(t, "POST", f.server+"/api/v1/users/"+f.userB.ID+"/signout", "{}", admin); code != http.StatusNoContent {
		t.Fatalf("sign out everywhere: %d %s", code, body)
	}
	if code, _, _ := doReq(t, "GET", me, f.keyB, nil); code != http.StatusUnauthorized {
		t.Fatalf("B's key after sign out everywhere: %d, want 401", code)
	}
	if code, _ := send(t, "GET", me, "", map[string]string{"Cookie": sessionCookie + "=" + bSession}); code != http.StatusUnauthorized {
		t.Fatalf("B's session after sign out everywhere: %d, want 401", code)
	}
	if code, _, _ := doReq(t, "GET", me, f.keyA, nil); code != http.StatusOK {
		t.Fatalf("someone else's key: %d", code)
	}

	// A password change keeps the keys (the panel says so).
	hash, err := auth.HashPassword("old password 1")
	if err != nil {
		t.Fatal(err)
	}
	u := f.userB
	u.PasswordHash = hash
	if err := f.st.UpdateUser(context.Background(), u); err != nil {
		t.Fatal(err)
	}
	key := f.key(t, u.ID, "again")
	cookie := map[string]string{"Cookie": sessionCookie + "=" + f.session(t, u.ID)}
	if code, body := send(t, "PATCH", me, `{"currentPassword":"old password 1","newPassword":"new password 2"}`, cookie); code != http.StatusOK {
		t.Fatalf("password change: %d %s", code, body)
	}
	if code, _, _ := doReq(t, "GET", me, key, nil); code != http.StatusOK {
		t.Fatalf("key after a password change: %d, want 200", code)
	}
}

// Guessing the current password through PATCH /auth/me is limited like
// signing in, per account.
func TestPasswordChangeIsRateLimited(t *testing.T) {
	f := twoTenants(t)
	me := f.server + "/api/v1/auth/me"
	cookie := map[string]string{"Cookie": sessionCookie + "=" + f.session(t, f.userB.ID)}
	limited := false
	for i := 0; i < 12; i++ {
		code, body := send(t, "PATCH", me, `{"currentPassword":"guess`+fmt.Sprint(i)+`","newPassword":"new password 2"}`, cookie)
		if code == http.StatusTooManyRequests {
			if i < 10 {
				t.Fatalf("limited after %d attempts", i)
			}
			limited = true
			break
		}
		if code != http.StatusBadRequest {
			t.Fatalf("attempt %d: %d %s", i, code, body)
		}
	}
	if !limited {
		t.Fatal("12 wrong current passwords in a row were all checked")
	}
	// The limit is per account: another person changes theirs.
	other := map[string]string{"Cookie": sessionCookie + "=" + f.session(t, f.admin.ID)}
	if code, body := send(t, "PATCH", me, `{"currentPassword":"x","newPassword":"new password 2"}`, other); code != http.StatusBadRequest {
		t.Fatalf("another account: %d %s, want 400 (wrong password, not limited)", code, body)
	}
}
