package api

import (
	"context"
	"io"
	"log/slog"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"capivaraflow/internal/agent"
	"capivaraflow/internal/auth"
	"capivaraflow/internal/crypto"
	"capivaraflow/internal/ctl"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/engine"
	"capivaraflow/internal/eventbus"
	"capivaraflow/internal/infra"
	"capivaraflow/internal/llm"
	"capivaraflow/internal/media"
	"capivaraflow/internal/nodes"
	"capivaraflow/internal/nodes/core"
	"capivaraflow/internal/nodes/native"
	"capivaraflow/internal/room"
	"capivaraflow/internal/scheduler"
	"capivaraflow/internal/script"
	"capivaraflow/internal/store"
	"capivaraflow/internal/userdata"
)

// ctlFixture is a server for `capi ctl` tests.
type ctlFixture struct {
	st     *store.Store
	ws     string
	server string
	api    *Server
	admin  domain.User
}

// ctlServer runs the whole API (authentication, roles, audit) on a fresh
// database, with an admin who owns a workspace, and points `capi ctl` at
// it with an API key of that admin.
func ctlServer(t *testing.T) *ctlFixture {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	st, err := store.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if _, err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	vault, err := crypto.NewVault([]byte("0123456789abcdef0123456789abcdef"), st)
	if err != nil {
		t.Fatal(err)
	}
	reg := nodes.NewRegistry()
	reg.Register(core.All()...)
	reg.Register(native.All()...)
	reg.RegisterCredential(native.Credentials()...)
	bus := eventbus.New()
	mgr := llm.NewManager(st, vault, llm.EnvConfig{})
	ud := userdata.New(t.TempDir())
	t.Cleanup(func() { ud.Close() })
	eng := engine.New(reg, script.New(2*time.Second), st, bus, vault, mgr, engine.Options{Workers: 1, Timeout: time.Minute, UserData: ud}, log)
	ag := agent.New(st, eng, mgr, bus, log)
	rooms := &room.Service{Store: st, Providers: mgr, Bus: bus, Log: log, Parallel: 2, Tasks: room.AgentTasks{Agent: ag, Store: st}}
	s := New(Deps{Store: st, Engine: eng, Agent: ag, Rooms: rooms, LLM: mgr, Scheduler: scheduler.New(st, eng, log), Bus: bus, Vault: vault,
		Log: log, Infra: &infra.Manager{Store: st}, UserData: ud, Media: &media.Library{Dir: t.TempDir(), Records: st}})
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)

	admin := &domain.User{Email: "admin@example.com", Name: "Admin", IsAdmin: true}
	if err := st.CreateUser(ctx, admin); err != nil {
		t.Fatal(err)
	}
	ws, err := st.CreateWorkspace(ctx, "Main", admin.ID)
	if err != nil {
		t.Fatal(err)
	}
	f := &ctlFixture{st: st, ws: ws.ID, server: srv.URL, api: s, admin: *admin}
	t.Setenv("CAPIVARAFLOW_CTL_CONFIG", filepath.Join(t.TempDir(), "none.yaml"))
	t.Setenv("CAPIVARAFLOW_SERVER", srv.URL)
	t.Setenv("CAPIVARAFLOW_WORKSPACE", ws.ID)
	t.Setenv("CAPIVARAFLOW_TOKEN", f.key(t, admin.ID, "laptop"))
	return f
}

// key mints an API key for a user, as the panel would.
func (f *ctlFixture) key(t *testing.T, userID, name string) string {
	t.Helper()
	token, hash, err := auth.NewToken("lf_")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.st.CreateAPIKey(context.Background(), userID, name, token[:10], hash, []string{"api"}, false); err != nil {
		t.Fatal(err)
	}
	return token
}

// ctlCLI runs `capi ctl ARGS...` with stdin as standard input and returns
// what it printed on standard output and standard error.
func ctlCLI(t *testing.T, stdin string, args ...string) (string, error) {
	t.Helper()
	rd, wr, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	erd, ewr, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	ird, iwr, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	go func() { io.WriteString(iwr, stdin); iwr.Close() }()
	oldOut, oldErr, oldIn := os.Stdout, os.Stderr, os.Stdin
	os.Stdout, os.Stderr, os.Stdin = wr, ewr, ird
	done := make(chan string, 2)
	go func() { b, _ := io.ReadAll(rd); done <- string(b) }()
	go func() { b, _ := io.ReadAll(erd); done <- string(b) }()
	cmd := ctl.Command(nil)
	cmd.SetArgs(args)
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	runErr := cmd.ExecuteContext(context.Background())
	wr.Close()
	ewr.Close()
	os.Stdout, os.Stderr, os.Stdin = oldOut, oldErr, oldIn
	ird.Close()
	out := <-done + <-done
	return out, runErr
}

func ctlOK(t *testing.T, args ...string) string {
	t.Helper()
	return ctlIn(t, "", args...)
}

func ctlIn(t *testing.T, stdin string, args ...string) string {
	t.Helper()
	out, err := ctlCLI(t, stdin, args...)
	if err != nil {
		t.Fatalf("capi ctl %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return out
}

func ctlFails(t *testing.T, want string, args ...string) {
	t.Helper()
	out, err := ctlCLI(t, "", args...)
	if err == nil || !strings.Contains(err.Error()+out, want) {
		t.Fatalf("capi ctl %s: want an error with %q, got %v\n%s", strings.Join(args, " "), want, err, out)
	}
}

func has(t *testing.T, out string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(out, w) {
			t.Fatalf("missing %q in:\n%s", w, out)
		}
	}
}

// What the panel does outside infrastructure can be done with `capi ctl`,
// through the same REST API, roles and audit log.
func TestCtlParity(t *testing.T) {
	f := ctlServer(t)
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}

	has(t, ctlOK(t, "whoami"), "admin@example.com", "Workspace:", "Main (owner)")
	has(t, ctlOK(t, "workspaces"), "*", "Main")

	// Projects and folders.
	ctlOK(t, "projects", "create", "Billing", "--description", "money")
	ctlOK(t, "projects", "rename", "Billing", "Finance")
	has(t, ctlOK(t, "projects"), "Finance", "General")
	ctlOK(t, "folders", "create", "Reports", "--project", "Finance")
	ctlOK(t, "folders", "create", "Daily", "--parent", "Reports", "--project", "Finance")
	has(t, ctlOK(t, "folders", "--project", "Finance"), "Reports/Daily")

	// Workflows: create in a folder, fill with apply, publish, activate.
	ctlOK(t, "workflows", "create", "Report", "--project", "Finance", "--folder", "Reports/Daily")
	has(t, ctlOK(t, "projects", "get", "Finance"), "Report", "Reports/Daily")
	ctlOK(t, "apply", "-f", write("wf.yaml", "workflow: Report\nproject: Finance\nsteps:\n  - name: Start\n    type: trigger.manual\n"))
	has(t, ctlOK(t, "workflows", "publish", "Report", "-m", "first", "--no-activate"), "version 1", "(published)")
	has(t, ctlOK(t, "workflows", "activate", "Report"), "is active")
	has(t, ctlOK(t, "workflows"), "Report", "active")
	has(t, ctlOK(t, "workflows", "deactivate", "Report"), "is inactive")
	has(t, ctlOK(t, "workflows", "versions", "Report"), "first", "*")
	has(t, ctlOK(t, "workflows", "restore", "Report", "1"), "version 1")
	ctlFails(t, "no version", "workflows", "restore", "Report", "9")
	ctlOK(t, "workflows", "edit", "Report", "--description", "the daily one")
	ctlOK(t, "workflows", "rename", "Report", "Daily report")
	ctlOK(t, "workflows", "move", "Daily report", "--root")
	ctlFails(t, "not empty", "folders", "rm", "Reports", "--project", "Finance")
	ctlOK(t, "folders", "rename", "Reports/Daily", "Everyday", "--project", "Finance")
	ctlOK(t, "folders", "move", "Everyday", "--root", "--project", "Finance")
	has(t, ctlOK(t, "folders", "--project", "Finance"), "Everyday", "Reports")
	ctlOK(t, "folders", "rm", "Everyday", "--project", "Finance")
	ctlOK(t, "workflows", "move", "Daily report", "--project", "General")

	// Executions and the assistant's questions.
	ctlFails(t, "not found", "executions", "stop", "nope")
	has(t, ctlOK(t, "interactions", "Daily report"), "ID", "KIND")
	ctlFails(t, "no request with this id", "interactions", "approve", "nope")
	ctlFails(t, "at least one --answer", "interactions", "answer", "nope")
	ctlOK(t, "assistant", "Daily report")
	// "-" is the workspace assistant, the one opened from any other screen.
	ctlOK(t, "assistant", "-")
	has(t, ctlOK(t, "interactions", "-"), "ID", "KIND")
	ctlOK(t, "assistant", "clear", "-")
	ctlFails(t, "no workflow named", "assistant", "no such workflow")
	ctlFails(t, "no workflow named", "assistant", "ask", "no such workflow", "hi")
	ctlFails(t, "no workflow named", "assistant", "compact", "no such workflow")
	ctlFails(t, "", "assistant", "ask", "-", "hi", "--provider", "no such provider")
	ctlFails(t, "", "assistant", "compact", "-", "--provider", "no such provider")
	ctlOK(t, "assistant", "compact", "-")
	has(t, ctlOK(t, "assistant", "ask", "-", "hello", "--no-wait"), "Sent.")

	// Data tables.
	csv := write("quotes.csv", "coin,price\nUSD,5.4\nEUR,6.1\n")
	has(t, ctlOK(t, "tables", "import", "quotes", csv, "--create"), "Imported 2")
	has(t, ctlOK(t, "tables", "rows", "insert", "quotes", "--set", "coin=GBP", "--set", "price=7"), "Inserted 1")
	has(t, ctlIn(t, `[{"coin":"JPY"},{"coin":"CHF"}]`, "tables", "rows", "insert", "quotes", "-f", "-"), "Inserted 2")
	has(t, ctlOK(t, "tables", "rows", "update", "quotes", "1", "--set", "price=5.5"), "Updated row 1")
	ctlOK(t, "tables", "rows", "rm", "quotes", "4", "5")
	rows := ctlOK(t, "tables", "rows", "ls", "quotes", "--sort", "id")
	has(t, rows, "USD", "5.5", "GBP")
	if strings.Contains(rows, "JPY") {
		t.Fatalf("deleted rows listed:\n%s", rows)
	}
	has(t, ctlOK(t, "tables", "rows", "ls", "quotes", "--where", `[{"column":"coin","op":"eq","value":"EUR"}]`, "-o", "json"), `"coin": "EUR"`)
	ctlOK(t, "tables", "alter", "quotes", "--rename", "price=bid", "--add", "note:text")
	has(t, ctlOK(t, "tables", "get", "quotes"), "bid", "note")
	has(t, ctlOK(t, "tables", "export", "quotes"), "id,coin", "USD")
	out := filepath.Join(dir, "out.csv")
	ctlOK(t, "tables", "export", "quotes", "-o", out)
	if b, _ := os.ReadFile(out); !strings.Contains(string(b), "GBP") {
		t.Fatalf("export file: %s", b)
	}
	ctlFails(t, "--yes", "tables", "rm", "quotes")
	ctlOK(t, "tables", "rm", "quotes", "--yes")
	if strings.Contains(ctlOK(t, "tables"), "quotes") {
		t.Fatal("dropped table still listed")
	}

	// Low-code apps.
	ctlOK(t, "apply", "-f", write("app.yaml", "app: Prices\nslug: prices\npages:\n  - title: Home\n    blocks: []\n"))
	has(t, ctlOK(t, "apps"), "Prices", "/apps/")
	has(t, ctlOK(t, "apps", "get", "prices"), "app: Prices")
	ctlOK(t, "apps", "rm", "prices", "--yes")
	ctlFails(t, "not found", "apps", "get", "prices")

	// Connections: secrets come from a file, standard input or a flag (with a
	// warning), and are never printed back.
	has(t, ctlOK(t, "connections", "types", "httpBasic"), "password", "yes")
	secret := write("jira.yaml", "password: s3cr3t-from-file\n")
	created := ctlOK(t, "connections", "create", "httpBasic", "--name", "Jira", "--set", "user=bot", "--from-file", secret)
	has(t, created, `Created connection "Jira"`)
	ctlFails(t, "no terminal", "connections", "create", "httpBasic", "--name", "Half", "--set", "user=x")
	got := ctlOK(t, "connections", "get", "Jira")
	has(t, got, "user:", "bot", "password:")
	if strings.Contains(got, "s3cr3t") {
		t.Fatalf("get printed a secret:\n%s", got)
	}
	edited := ctlIn(t, "s3cr3t-from-stdin\n", "connections", "edit", "Jira", "--stdin-field", "password", "--set", "user=bot2")
	if strings.Contains(edited, "s3cr3t") {
		t.Fatalf("edit printed a secret:\n%s", edited)
	}
	if warn := ctlOK(t, "connections", "edit", "Jira", "--set", "password=flag-secret"); !strings.Contains(warn, "shell history") || strings.Contains(warn, "flag-secret") {
		t.Fatalf("a secret flag should warn and not echo:\n%s", warn)
	}
	has(t, ctlOK(t, "connections", "get", "Jira", "-o", "json"), `"user": "bot2"`)
	ctlFails(t, "has no field", "connections", "edit", "Jira", "--set", "nope=1")
	has(t, ctlOK(t, "connections"), "Jira", "httpBasic")
	ctlOK(t, "connections", "rm", "Jira", "--yes")

	// AI providers: the key comes from a file or standard input.
	has(t, ctlOK(t, "providers", "kinds"), "ollama", "openai_compat")
	ctlOK(t, "providers", "create", "ollama", "--name", "Local", "--base-url", "http://127.0.0.1:9")
	ctlIn(t, "sk-test-key\n", "providers", "create", "openai_compat", "--name", "Compat", "--base-url", "http://127.0.0.1:9/v1", "--api-key-file", "-")
	ctlOK(t, "providers", "edit", "Local", "--model", "llama3.3")
	list := ctlOK(t, "providers")
	has(t, list, "Local", "llama3.3", "http://127.0.0.1:9", "Compat")
	if strings.Contains(list, "sk-test") {
		t.Fatalf("providers printed a key:\n%s", list)
	}
	ctlOK(t, "providers", "rm", "Compat", "--yes")
	ctlOK(t, "providers", "rm", "Local", "--yes")

	// Members, and roles enforced by the API for every key.
	viewer := &domain.User{Email: "ana@example.com", Name: "Ana"}
	if err := f.st.CreateUser(context.Background(), viewer); err != nil {
		t.Fatal(err)
	}
	ctlOK(t, "members", "add", "ana@example.com", "--role", "viewer")
	has(t, ctlOK(t, "members"), "ana@example.com", "viewer")
	admin := os.Getenv("CAPIVARAFLOW_TOKEN")
	t.Setenv("CAPIVARAFLOW_TOKEN", f.key(t, viewer.ID, "ana"))
	ctlFails(t, "not allowed", "projects", "create", "Nope")
	has(t, ctlOK(t, "projects"), "Finance")
	t.Setenv("CAPIVARAFLOW_TOKEN", admin)
	ctlOK(t, "members", "set-role", "ana@example.com", "editor")
	has(t, ctlOK(t, "members"), "editor")
	ctlOK(t, "members", "rm", "Ana", "--yes")

	// Keys, modules, users, audit; minting keys and installing modules stay
	// with a person signed in to the panel.
	has(t, ctlOK(t, "keys"), "laptop", "lf_")
	ctlOK(t, "modules")
	has(t, ctlOK(t, "users"), "admin@example.com", "ana@example.com")
	audit := ctlOK(t, "audit", "--limit", "200")
	has(t, audit, "project.create", "folder.delete", "workflow.publish", "workflow.activate", "table.import", "credential.create", "member.add", "api-key")
	has(t, ctlOK(t, "audit", "--action", "credential.", "-o", "csv"), "credential.delete")

	// Projects can be deleted, but not the last one.
	ctlOK(t, "workflows", "rm", "Daily report", "--yes")
	ctlOK(t, "projects", "rm", "Finance", "--yes")
	ctlFails(t, "at least one project", "projects", "rm", "General", "--yes")
}
