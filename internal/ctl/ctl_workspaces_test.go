package ctl

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"capivaraflow/internal/domain"
)

const (
	wsMain      = "01a20000-0000-7000-8000-00000000000a"
	wsMarketing = "01a20000-0000-7000-8000-00000000000b"
)

// officeServer has three workspaces, containers in one of them, and keeps
// the paths it was asked for.
type officeServer struct {
	*httptest.Server
	mu    sync.Mutex
	asked []string
	only  func(ids ...string) // leaves the login these workspaces
}

func (s *officeServer) take() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.asked
	s.asked = nil
	return out
}

func newOffice(t *testing.T, names ...string) *officeServer {
	t.Helper()
	list := []workspace{{wsMain, "Main", "owner"}, {wsMarketing, "Marketing", "editor"}, {"system", "System", "owner"}}
	for i, n := range names {
		list[i].Name = n
	}
	s := &officeServer{}
	s.only = func(ids ...string) {
		list = slices.DeleteFunc(list, func(w workspace) bool { return !slices.Contains(ids, w.ID) })
	}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.asked = append(s.asked, r.Method+" "+strings.TrimPrefix(r.URL.Path, "/api/v1"))
		s.mu.Unlock()
		if r.Header.Get("Authorization") != "Bearer lf_ok" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		send := func(v any) { json.NewEncoder(w).Encode(v) }
		switch path := strings.TrimPrefix(r.URL.Path, "/api/v1"); {
		case path == "/auth/me":
			send(map[string]any{"user": map[string]any{"name": "Ana", "email": "ana@example.com"}, "workspaces": list})
		case path == "/workspaces" && r.Method == "GET":
			send(list)
		case path == "/workspaces/"+wsMarketing+"/infra/container":
			send([]map[string]any{{"kind": "container", "name": "api"}, {"kind": "container", "name": "site"}})
		case r.Method == "GET" && (strings.HasSuffix(path, "/infra/container") || strings.HasSuffix(path, "/credentials") || strings.HasSuffix(path, "/projects")):
			send([]any{})
		case r.Method == "POST" || r.Method == "PUT" || r.Method == "PATCH":
			send(map[string]any{"id": "x", "name": "x"})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(s.Close)
	return s
}

// One login covers every workspace of the account: switching asks the server
// which one is meant and never signs in again.
func TestSwitchWorkspaceWithoutLogin(t *testing.T) {
	scratch(t)
	srv := newOffice(t)
	out, _, err := run(t, "login", srv.URL, "--name", "prod", "--token", "lf_ok")
	if err != nil || !strings.Contains(out, `workspace "Main"`) || !strings.Contains(out, "covers all your workspaces (Main, Marketing, System): switch with capi use NAME") {
		t.Fatalf("login: %q %v", out, err)
	}
	for _, c := range []struct {
		args     []string
		want, id string
	}{
		{[]string{"use", "marketing"}, "Now in the workspace Marketing of prod (" + srv.URL + ").", wsMarketing},
		{[]string{"use", "System"}, "Now in the workspace System of prod", "system"},
		{[]string{"use", wsMain}, "Now in the workspace Main of prod", wsMain},
		{[]string{"use", "prod/Marketing"}, "Now in the workspace Marketing of prod", wsMarketing},
		{[]string{"workspace", "use", "Main"}, "Now in the workspace Main of prod", wsMain},
		{[]string{"use", "prod"}, "Switched to prod (" + srv.URL + "), in the workspace Main.", wsMain},
	} {
		out, _, err := run(t, c.args...)
		if err != nil || !strings.Contains(out, c.want) {
			t.Errorf("%v: %q %v", c.args, out, err)
		}
		if s, err := Load(); err != nil || s.Workspace != c.id || s.Token != "lf_ok" || s.Context != "prod" {
			t.Errorf("%v left %+v %v", c.args, s, err)
		}
	}
	if slices.Contains(srv.take(), "POST /cli-auth") {
		t.Error("it signed in again")
	}
	// A name that is neither: what there is, and nothing changes.
	if _, _, err := run(t, "use", "Sales"); err == nil || !strings.Contains(err.Error(), `no workspace named "Sales" in prod (yours: Main, Marketing, System)`) {
		t.Errorf("an unknown name: %v", err)
	}
	// Signing in again keeps the workspace in use; --workspace says another.
	run(t, "use", "Marketing")
	if out, _, err := run(t, "login", srv.URL, "--token", "lf_ok"); err != nil || !strings.Contains(out, `workspace "Marketing"`) || !strings.Contains(out, `context "prod"`) {
		t.Errorf("a second login: %q %v", out, err)
	}
	if out, _, err := run(t, "login", srv.URL, "--token", "lf_ok", "--workspace", "system"); err != nil || !strings.Contains(out, `workspace "System"`) {
		t.Errorf("a login that names one: %q %v", out, err)
	}
	if _, _, err := run(t, "login", srv.URL, "--token", "lf_ok", "--workspace", "Sales"); err == nil || !strings.Contains(err.Error(), "yours: Main, Marketing, System") {
		t.Errorf("a login that names none of them: %v", err)
	}
}

// A workspace of another server is not found here, but it is named.
func TestWorkspaceOfAnotherServer(t *testing.T) {
	scratch(t)
	a, b := newOffice(t), newOffice(t, "Kitchen")
	Save(Settings{Server: a.URL, Token: "lf_ok", Workspace: wsMain, Context: "a"})
	Save(Settings{Server: b.URL, Token: "lf_ok", Workspace: wsMain, Context: "b"})
	run(t, "use", "a")
	if _, _, err := run(t, "use", "Kitchen"); err == nil || !strings.Contains(err.Error(), "there is one in another server: capi use b/Kitchen") {
		t.Errorf("a workspace of b: %v", err)
	}
	if _, _, err := run(t, "use", "Garden"); err == nil || !strings.Contains(err.Error(), "servers you are signed in to: a, b") {
		t.Errorf("nowhere: %v", err)
	}
	if _, _, err := run(t, "use", "b/Kitchen"); err != nil {
		t.Fatal(err)
	}
	if s, _ := Load(); s.Context != "b" || s.Workspace != wsMain {
		t.Errorf("both at once: %+v", s)
	}
	// Each server remembers its own.
	run(t, "use", "a/Marketing")
	run(t, "use", "b")
	out, _, _ := run(t, "use", "a")
	if !strings.Contains(out, "in the workspace Marketing") {
		t.Errorf("a forgot its workspace: %q", out)
	}
	out, _, err := run(t, "status")
	if err != nil || !regexpLine(out, "* ", "a  ") || !strings.Contains(out, "WORKSPACE") || !strings.Contains(out, "capi use SERVER/WORKSPACE") {
		t.Fatalf("status:\n%s %v", out, err)
	}
	stars := 0
	for _, l := range strings.Split(out, "\n") {
		if strings.HasPrefix(l, "* ") {
			stars++
		}
	}
	if stars != 2 || !regexpLine(out, "* ", "Marketing") || !regexpLine(out, "Kitchen", "b") {
		t.Errorf("one server and one workspace are in use:\n%s", out)
	}
	// Alone, capi use shows the same.
	if out, _, err := run(t, "use"); err != nil || !strings.Contains(out, "Kitchen") {
		t.Errorf("use alone: %q %v", out, err)
	}
}

// --workspace and CAPIVARAFLOW_WORKSPACE take a name or an id, for one
// command or one terminal, and switch nothing.
func TestWorkspaceForOneCommand(t *testing.T) {
	scratch(t)
	srv := newOffice(t)
	Save(Settings{Server: srv.URL, Token: "lf_ok", Workspace: wsMain, WorkspaceName: "Main", Context: "prod"})
	for _, name := range []string{"Marketing", "marketing", wsMarketing} {
		workspaceFlag = ""
		srv.take()
		out, _, err := run(t, "container", "list", "--workspace", name)
		if err != nil || !strings.Contains(out, "site") {
			t.Errorf("--workspace %s: %q %v", name, out, err)
		}
		if asked := slices.Contains(srv.take(), "GET /workspaces"); asked != (name != wsMarketing) {
			t.Errorf("--workspace %s asked for the list: %v", name, asked)
		}
	}
	workspaceFlag = ""
	t.Setenv("CAPIVARAFLOW_WORKSPACE", "Marketing")
	if out, _, err := run(t, "container", "list"); err != nil || !strings.Contains(out, "site") {
		t.Errorf("from the environment: %q %v", out, err)
	}
	// What capi use chooses is kept, and the environment is named as the one that wins.
	if out, errOut, err := run(t, "use", "System"); err != nil || !strings.Contains(out, "System") || !strings.Contains(errOut, "CAPIVARAFLOW_WORKSPACE is set") {
		t.Errorf("use with the environment set: %q %q %v", out, errOut, err)
	}
	t.Setenv("CAPIVARAFLOW_WORKSPACE", "Sales")
	if _, _, err := run(t, "container", "list"); err == nil || !strings.Contains(err.Error(), `no workspace named "Sales" in prod`) {
		t.Errorf("an unknown one: %v", err)
	}
	os.Unsetenv("CAPIVARAFLOW_WORKSPACE")
	if s, _ := Load(); s.Workspace != "system" || s.WorkspaceName != "System" {
		t.Errorf("what is saved: %+v", s)
	}
	// A login that is only in the environment has nothing to save a choice in.
	scratch(t)
	t.Setenv("CAPIVARAFLOW_SERVER", srv.URL)
	t.Setenv("CAPIVARAFLOW_TOKEN", "lf_ok")
	if _, _, err := run(t, "use", "Marketing"); err == nil || !strings.Contains(err.Error(), `set CAPIVARAFLOW_WORKSPACE="Marketing"`) {
		t.Errorf("without a saved login: %v", err)
	}
}

// A login that is only in the environment works at once when it reaches one
// workspace. With several, the command says which and how to choose, and
// takes nothing from a login saved for another server.
func TestLoginOfTheEnvironment(t *testing.T) {
	scratch(t)
	srv := newOffice(t)
	other := newOffice(t)
	Save(Settings{Server: other.URL, Token: "lf_ok", Workspace: "ws-of-another-server", WorkspaceName: "Elsewhere", Context: "other"})
	t.Setenv("CAPIVARAFLOW_SERVER", srv.URL)
	t.Setenv("CAPIVARAFLOW_TOKEN", "lf_ok")

	_, _, err := run(t, "container", "list")
	if err == nil {
		t.Fatal("several workspaces: the command chose one by itself")
	}
	for _, want := range []string{"no workspace chosen", "Main, Marketing, System", "--workspace NAME", "CAPIVARAFLOW_WORKSPACE"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("several workspaces: %q is not in: %v", want, err)
		}
	}
	if out, _, err := run(t, "container", "list", "--workspace", "Marketing"); err != nil || !strings.Contains(out, "site") {
		t.Errorf("chosen by the flag: %q %v", out, err)
	}
	if _, errOut, err := run(t, "container", "list", "--workspace", "Main"); err != nil || !strings.Contains(errOut, "Look there with: --workspace Marketing") {
		t.Errorf("an empty list: %q %v", errOut, err)
	}
	workspaceFlag = ""

	// status shows that server as the one in use, and the saved one after it.
	name := strings.TrimPrefix(srv.URL, "http://")
	out, _, err := run(t, "status")
	if err != nil || !strings.Contains(out, "*  "+name) || strings.Contains(out, "*  other") || !strings.Contains(out, "CAPIVARAFLOW_WORKSPACE=NAME") {
		t.Errorf("status:\n%s%v", out, err)
	}
	t.Setenv("CAPIVARAFLOW_WORKSPACE", "Marketing")
	if out, _, _ := run(t, "status"); !regexp.MustCompile(`(?m)^\*\s+Marketing\s+` + regexp.QuoteMeta(name)).MatchString(out) {
		t.Errorf("status with the workspace in the environment:\n%s", out)
	}
	os.Unsetenv("CAPIVARAFLOW_WORKSPACE")

	// One workspace: nothing to choose.
	srv.only(wsMarketing)
	if out, _, err := run(t, "container", "list"); err != nil || !strings.Contains(out, "site") {
		t.Errorf("one workspace: %q %v", out, err)
	}
	if out, _, _ := run(t, "status"); !regexp.MustCompile(`(?m)^\*\s+Marketing\s+` + regexp.QuoteMeta(name)).MatchString(out) {
		t.Errorf("status with one workspace:\n%s", out)
	}
	srv.only()
	if _, _, err := run(t, "container", "list"); err == nil || !strings.Contains(err.Error(), "no workspace in") {
		t.Errorf("no workspace at all: %v", err)
	}
	// The same server, with another key: the saved login stays one entry.
	scratch(t)
	Save(Settings{Server: srv.URL, Token: "lf_old", Workspace: wsMain, Context: "prod"})
	t.Setenv("CAPIVARAFLOW_SERVER", "")
	t.Setenv("CAPIVARAFLOW_TOKEN", "lf_ok")
	list, err := listContexts()
	if err != nil || len(list) != 1 || !list[0].Current || list[0].Token != "lf_ok" || list[0].Workspace != wsMain {
		t.Errorf("only the key from the environment: %+v %v", list, err)
	}
}

// A login goes to its own server only: with just the address in the
// environment, the login is the one saved for that address, or none.
func TestLoginStaysWithItsServer(t *testing.T) {
	scratch(t)
	main, other := newOffice(t), newOffice(t)
	Save(Settings{Server: other.URL, Token: "lf_other", Workspace: wsMarketing, Context: "other"})
	Save(Settings{Server: main.URL, Token: "lf_ok", Workspace: wsMain, Context: "prod"})

	t.Setenv("CAPIVARAFLOW_SERVER", other.URL+"/")
	if s, err := Load(); err != nil || s.Token != "lf_other" || s.Workspace != wsMarketing || s.Context != "other" {
		t.Errorf("a server with a login saved: %+v %v", s, err)
	}
	t.Setenv("CAPIVARAFLOW_SERVER", main.URL)
	if s, err := Load(); err != nil || s.Token != "lf_ok" || s.Context != "prod" {
		t.Errorf("the server in use: %+v %v", s, err)
	}
	t.Setenv("CAPIVARAFLOW_SERVER", "https://new.example.com")
	s, err := Load()
	if err == nil || s.Token != "" || !strings.Contains(err.Error(), "capi login https://new.example.com") {
		t.Errorf("a server without a login: %+v %v", s, err)
	}
	t.Setenv("CAPIVARAFLOW_TOKEN", "lf_new")
	if s, err := Load(); err != nil || s.Token != "lf_new" || s.Workspace != "" || s.Context != "new.example.com" {
		t.Errorf("a server and its key: %+v %v", s, err)
	}
}

// A list with nothing in it says where it looked and where there is some,
// away from the data.
func TestEmptyListSaysWhere(t *testing.T) {
	scratch(t)
	srv := newOffice(t)
	Save(Settings{Server: srv.URL, Token: "lf_ok", Workspace: wsMain, Context: "prod"})
	out, errOut, err := run(t, "container", "list")
	if err != nil || strings.Contains(out, "Nothing here") || !strings.Contains(out, "NAME") {
		t.Fatalf("out: %q %v", out, err)
	}
	if !strings.Contains(errOut, "Nothing here: this is the workspace Main.\n") || !strings.Contains(errOut, "There is something in: Marketing (2). Switch with: capi use Marketing\n") {
		t.Errorf("the hint: %q", errOut)
	}
	if _, errOut, _ := run(t, "container", "list", "-o", "json"); errOut != "" {
		t.Errorf("with -o json: %q", errOut)
	}
	if _, errOut, _ := run(t, "workspace", "connection", "list"); !strings.Contains(errOut, "workspace Main") || strings.Contains(errOut, "There is something") {
		t.Errorf("empty everywhere: %q", errOut)
	}
	if _, errOut, _ := run(t, "container", "list", "--workspace", "Marketing"); errOut != "" {
		t.Errorf("a list with something in it: %q", errOut)
	}
}

// The line before a change names the workspace it goes to, and only the
// server when the change is the whole server's.
func TestTargetNamesTheWorkspace(t *testing.T) {
	scratch(t)
	srv := newOffice(t)
	Save(Settings{Server: srv.URL, Token: "lf_ok", Workspace: wsMarketing, Context: "prod"})
	_, errOut, err := run(t, "workspace", "project", "create", "Billing")
	if err != nil || errOut != "→ prod ("+srv.URL+"), workspace Marketing\n" {
		t.Errorf("a project: %q %v", errOut, err)
	}
	if _, errOut, _ := run(t, "workspace", "create", "Sales"); errOut != "→ prod ("+srv.URL+")\n" {
		t.Errorf("a workspace: %q", errOut)
	}
	Begin(newTestCommand("capi", "admin", "backup"))
	c, err := connect()
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	stderr = &b
	defer func() { stderr = os.Stderr }()
	c.announceTarget(true)
	if b.String() != "→ prod ("+srv.URL+")\n" {
		t.Errorf("the whole server: %q", b.String())
	}
}

// This machine's own server has no saved login: the workspace chosen for it
// is kept apart, in the user's file.
func TestWorkspaceOfTheLocalServer(t *testing.T) {
	file := scratch(t)
	srv := newOffice(t)
	local := serverFiles()[0]
	os.MkdirAll(filepath.Dir(local), 0o700)
	os.WriteFile(local, []byte("server: "+srv.URL+"\ntoken: lf_ok\nworkspace: "+wsMain+"\n"), 0o600)
	if out, _, err := run(t, "use", "local/Marketing"); err != nil || !strings.Contains(out, "Marketing of local") {
		t.Fatalf("use local/Marketing: %q %v", out, err)
	}
	if s, _ := Load(); s.Context != LocalContext || s.Workspace != wsMarketing || s.Token != "lf_ok" {
		t.Errorf("chosen: %+v", s)
	}
	if b, _ := os.ReadFile(file); strings.Contains(string(b), "lf_ok") {
		t.Errorf("the server's key was copied: %s", b)
	}
	if out, _, err := run(t, "status"); err != nil || !regexpLine(out, "* ", "Marketing") {
		t.Errorf("status:\n%s %v", out, err)
	}
	os.Remove(local)
	if _, _, err := run(t, "use", "local"); err == nil || !strings.Contains(err.Error(), "no capivaraflow server on this machine") {
		t.Errorf("without a server: %v", err)
	}
}

// The shell completes the names of servers and workspaces.
func TestCompleteNames(t *testing.T) {
	scratch(t)
	srv := newOffice(t)
	Save(Settings{Server: srv.URL, Token: "lf_ok", Workspace: wsMain, Context: "prod"})
	for want, args := range map[string][]string{
		"prod\nMain\nMarketing\nSystem\n": {"__complete", "use", ""},
		"Main\nMarketing\nSystem\n":       {"__complete", "container", "list", "--workspace", ""},
		"prod\n":                          {"__complete", "container", "list", "--context", ""},
	} {
		if out, _, err := run(t, args...); err != nil || !strings.HasPrefix(out, want) {
			t.Errorf("%v: %q %v", args, out, err)
		}
	}
	if out, _, _ := run(t, "__complete", "workspace", "use", ""); !strings.HasPrefix(out, "Main\n") {
		t.Errorf("workspace use: %q", out)
	}
	for _, args := range [][]string{{"use", "x", ""}, {"workspace", "use", "x", ""}} {
		if out, _, _ := run(t, append([]string{"__complete"}, args...)...); strings.Contains(out, "Main") {
			t.Errorf("%v offers a second name: %q", args, out)
		}
	}
	os.Remove(os.Getenv("CAPIVARAFLOW_CTL_CONFIG"))
	if n := workspaceNames(nil); n != nil {
		t.Errorf("not signed in: %v", n)
	}
}

func TestQuotedNames(t *testing.T) {
	for name, want := range map[string]string{"Main": "Main", "My team": `"My team"`, `a"b $c`: `"a\"b \$c"`, "b/Ana & Bia": `"b/Ana & Bia"`} {
		if got := quoted(name); got != want {
			t.Errorf("%s: %s, want %s", name, got, want)
		}
	}
	for body, want := range map[string]int{"[]": 0, " null\n": 0, `[1,2]`: 2, `{"items":[]}`: -1, "": -1, "[1,": -1} {
		if got := itemsIn([]byte(body)); got != want {
			t.Errorf("%q has %d items, want %d", body, got, want)
		}
	}
}

// Every kind lists its resources when its command is called alone, as the
// other groups do, with the flags of its list.
func TestKindAloneLists(t *testing.T) {
	scratch(t)
	srv := newOffice(t)
	Save(Settings{Server: srv.URL, Token: "lf_ok", Workspace: wsMarketing, Context: "prod"})
	for _, args := range [][]string{{"container"}, {"container", "-o", "json"}} {
		alone, _, err := run(t, args...)
		if err != nil {
			t.Fatalf("capi %v: %v", args, err)
		}
		listed, _, err := run(t, append([]string{"container", "list"}, args[1:]...)...)
		if err != nil || alone != listed || !strings.Contains(alone, "site") {
			t.Errorf("capi %v:\n%s\nlist:\n%s%v", args, alone, listed, err)
		}
	}
	for _, k := range KindCommands() {
		if k.RunE == nil || k.Flags().Lookup("project") == nil || k.Flags().Lookup("output") == nil {
			t.Errorf("capi %s alone does not list", k.Name())
		}
		if k.HasSubCommands() && strings.Contains(k.Flags().FlagUsages(), "ss of this project") {
			t.Errorf("capi %s: %s", k.Name(), k.Flags().FlagUsages())
		}
	}
	if _, _, err := run(t, "container", "restar"); err == nil || !strings.Contains(err.Error(), `unknown command "restar"`) {
		t.Errorf("a word that is not a command: %v", err)
	}
}

// Asking what would change names no target: the line announces a change.
func TestAskingWhatWouldChangeIsQuiet(t *testing.T) {
	file := filepath.Join(t.TempDir(), "site.yaml")
	if err := os.WriteFile(file, []byte("kind: container\nname: site\nspec:\n  image: nginx\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		args      []string
		announces bool
	}{
		{[]string{"diff", "-f", file}, false},
		{[]string{"apply", "-f", file, "--dry-run"}, false},
		{[]string{"container", "edit", "site", "--set", "image=nginx", "--dry-run"}, false},
		{[]string{"apply", "-f", file}, true},
	} {
		scratch(t)
		srv := newOffice(t)
		Save(Settings{Server: srv.URL, Token: "lf_ok", Workspace: wsMarketing, WorkspaceName: "Marketing", Context: "prod"})
		announced = false
		_, errOut, err := run(t, c.args...)
		if err != nil {
			t.Errorf("capi %v: %v", c.args, err)
		}
		if got := strings.Contains(errOut, "→ prod"); got != c.announces {
			t.Errorf("capi %v says where it goes: %v\n%s", c.args, got, errOut)
		}
	}
}

// Before a workspace is deleted the command says what goes with it, and with
// something still running it does not get as far as asking.
func TestDeleteWorkspaceSaysWhatGoes(t *testing.T) {
	scratch(t)
	holding := domain.WorkspaceContents{Projects: 1, Workflows: 2, Active: 1, Tables: 1, Rows: 40, Apps: 1, Connections: 3, Providers: 1, Rooms: 1, Pictures: 5, Members: 2}
	var deleted []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch path := strings.TrimPrefix(r.URL.Path, "/api/v1/workspaces"); {
		case r.Method == "DELETE":
			deleted = append(deleted, r.URL.Query().Get("name"))
			w.WriteHeader(http.StatusNoContent)
		case path == "":
			json.NewEncoder(w).Encode([]workspace{{wsMain, "Main", "owner"}, {wsMarketing, "Marketing", "owner"}})
		default:
			json.NewEncoder(w).Encode(map[string]any{"id": wsMarketing, "name": "Marketing", "role": "owner", "contents": holding})
		}
	}))
	t.Cleanup(srv.Close)
	if err := useSaved(srv.URL); err != nil {
		t.Fatal(err)
	}
	_, errOut, err := run(t, "workspace", "delete", "Marketing", "--yes")
	want := "The workspace Marketing holds: 2 workflows (1 on), 1 table (40 rows), 1 app, 3 connections, 1 AI provider, 1 room, 5 pictures. Members: 2."
	if err != nil || !strings.Contains(errOut, want) || !strings.Contains(errOut, ", workspace Marketing") {
		t.Errorf("it said %q (%v)", errOut, err)
	}
	if !slices.Equal(deleted, []string{"Marketing"}) {
		t.Errorf("it sent the names %q", deleted)
	}
	holding.Infra = map[string]int{"container": 2, "domain": 1}
	if _, _, err := run(t, "workspace", "delete", "Marketing", "--yes"); err == nil || !strings.Contains(err.Error(), "delete its infrastructure (2 containers, 1 domain)") || len(deleted) > 1 {
		t.Errorf("with containers: %v, deleted %q", err, deleted)
	}
	if out, _, err := run(t, "workspace", "show", "Marketing"); err != nil || !strings.Contains(out, "2 containers, 1 domain") {
		t.Errorf("show: %q %v", out, err)
	}
	if holds(domain.WorkspaceContents{Projects: 1}) != "nothing yet" {
		t.Error("an empty workspace holds nothing yet")
	}
}

// useSaved saves a login to a server, in its workspace Main.
func useSaved(server string) error {
	_, err := writeCtlFile(ctlFile{Current: "prod", Contexts: []savedContext{{Name: "prod", Server: server, Token: "lf_ok", Workspace: wsMain, WorkspaceName: "Main"}}})
	return err
}

// A field that has a usual value needs no answer: the form on the screen comes
// with it filled in, and a script has no terminal to be asked on.
func TestConnectionTakesTheUsualValue(t *testing.T) {
	scratch(t)
	var sent map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			sent = nil
			json.NewDecoder(r.Body).Decode(&sent)
			json.NewEncoder(w).Encode(map[string]any{"id": "x", "name": "Office", "type": "office"})
			return
		}
		json.NewEncoder(w).Encode([]map[string]any{{"name": "office", "displayName": "Office", "fields": []map[string]any{
			{"name": "url", "label": "Address", "type": "string", "required": true, "default": "https://office.example.com"},
			{"name": "port", "label": "Port", "type": "number", "default": 22},
			{"name": "key", "label": "Key", "type": "string", "required": true, "secret": true, "default": "never taken"},
		}}})
	}))
	defer server.Close()
	t.Setenv("CAPIVARAFLOW_SERVER", server.URL)
	t.Setenv("CAPIVARAFLOW_TOKEN", "lf_ok")
	t.Setenv("CAPIVARAFLOW_WORKSPACE", wsMain)

	_, told, err := run(t, "workspace", "connection", "create", "office", "--name", "Office", "--set", "key=k")
	want := map[string]any{"url": "https://office.example.com", "key": "k"}
	if err != nil || !reflect.DeepEqual(sent["data"], want) || !strings.Contains(told, "Address (url): https://office.example.com (the default; another with --set url=...)") {
		t.Fatalf("%v: %v\n%s", err, sent, told)
	}
	_, told, err = run(t, "workspace", "connection", "create", "office", "--name", "Office", "--set", "key=k", "--set", "url=https://other.example.com")
	if data, _ := sent["data"].(map[string]any); err != nil || data["url"] != "https://other.example.com" || strings.Contains(told, "the default") {
		t.Fatalf("a value of one's own: %v: %v\n%s", err, sent, told)
	}
	// What a type has as a secret's default is no secret: it is asked for.
	if _, _, err = run(t, "workspace", "connection", "create", "office", "--name", "Office"); err == nil || !strings.Contains(err.Error(), `missing required field "key"`) {
		t.Fatalf("a secret nobody gave: %v", err)
	}
	if out, _, err := run(t, "workspace", "connection", "types", "office"); err != nil || !strings.Contains(out, "DEFAULT") || !strings.Contains(out, "https://office.example.com") || strings.Contains(out, "never taken") {
		t.Fatalf("the fields of the type: %v\n%s", err, out)
	}
}
