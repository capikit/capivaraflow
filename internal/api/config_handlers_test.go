package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"capivaraflow/internal/crypto"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra"
	"capivaraflow/internal/orchestrator"
	"capivaraflow/internal/runconfig"
	"capivaraflow/internal/store"
)

// Applications and jobs that read connections: values never come back
// from the API, the export or the audit log; only owners and admins can add
// a reference; a connection in use cannot be deleted.
func TestConfigSecretsNeverInClear(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	vault := crypto.TestVault()
	const value = "pa55-in-the-vault"
	enc, _ := vault.EncryptJSON(ctx, "ws", map[string]any{"password": value})
	cred := &domain.Credential{WorkspaceID: "ws", Name: "main-db", Type: "postgres", Data: enc}
	if err := st.CreateCredential(ctx, cred); err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	orch := orchestrator.New(st, nil, log) // not started: only stores
	cfg := runconfig.New(st, vault)
	s := New(Deps{Store: st, Vault: vault, Log: log, Orchestrator: orch,
		Infra: &infra.Manager{Store: st, Orch: orch, Config: cfg}})
	r := chi.NewRouter()
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			c := context.WithValue(r.Context(), ctxUser, domain.User{ID: "u1"})
			c = context.WithValue(c, ctxRole, domain.Role(r.Header.Get("X-Test-Role")))
			next.ServeHTTP(w, r.WithContext(c))
		})
	})
	r.Route("/ws/{ws}", func(r chi.Router) {
		r.Post("/services", s.saveService)
		r.Post("/jobs", s.saveJob)
		r.Get("/jobs", s.listJobs)
		r.Post("/infra/apply", s.applyInfra)
		r.Get("/infra/export", s.exportInfra)
		r.Delete("/credentials/{id}", s.deleteCredential)
	})
	srv := httptest.NewServer(r)
	defer srv.Close()
	call := func(role, method, path string, body any) (int, string) {
		t.Helper()
		var rd io.Reader
		if body != nil {
			raw, _ := json.Marshal(body)
			rd = bytes.NewReader(raw)
		}
		req, _ := http.NewRequest(method, srv.URL+"/ws/ws"+path, rd)
		req.Header.Set("X-Test-Role", role)
		req.Header.Set("Content-Type", "application/json")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}
	noValue := func(what, body string) {
		t.Helper()
		if strings.Contains(body, value) {
			t.Fatalf("%s reveals the value: %s", what, body)
		}
	}

	app := map[string]any{"name": "web", "image": "nginx", "replicas": 1,
		"secretEnv": map[string]any{"DB_PASSWORD": map[string]string{"secret": "main-db", "key": "password"}},
		"files":     []any{map[string]string{"path": "db", "secret": "main-db", "key": "password"}}}

	// An editor cannot make an application read a connection.
	if code, body := call("editor", "POST", "/services", app); code != http.StatusBadRequest || !strings.Contains(body, "manage connections") {
		t.Fatalf("editor: %d %s", code, body)
	}
	// An admin can; the answer names the connection, never its value.
	code, body := call("admin", "POST", "/services", app)
	if code != http.StatusOK || !strings.Contains(body, `"secret":"main-db"`) || !strings.Contains(body, "/run/secrets/db") {
		t.Fatalf("admin: %d %s", code, body)
	}
	noValue("saving", body)
	// A typo is caught when saving.
	bad := map[string]any{"name": "bad", "image": "nginx", "secretEnv": map[string]any{"X": map[string]string{"secret": "main-db", "key": "pasword"}}}
	if code, body := call("admin", "POST", "/services", bad); code != http.StatusBadRequest || !strings.Contains(body, "no field") {
		t.Fatalf("typo: %d %s", code, body)
	}
	// An editor may still change an application that keeps its references.
	app["replicas"] = 2
	if code, body := call("editor", "POST", "/services", app); code != http.StatusOK {
		t.Fatalf("editor keeping references: %d %s", code, body)
	}

	// Jobs through a YAML file.
	job := "job: backup\nimage: alpine\nenv:\n  PGPASSWORD: { secret: main-db, key: password }\n"
	if code, body := call("editor", "POST", "/infra/apply", map[string]any{"yaml": job, "dryRun": true}); code != http.StatusBadRequest {
		t.Fatalf("editor dry run: %d %s", code, body)
	}
	if code, body := call("owner", "POST", "/infra/apply", map[string]any{"yaml": job}); code != http.StatusOK || !strings.Contains(body, "created") {
		t.Fatalf("owner apply: %d %s", code, body)
	}
	_, body = call("viewer", "GET", "/jobs", nil)
	noValue("job list", body)
	for _, q := range []string{"?kind=application&name=web", "?kind=job&name=backup"} {
		_, body := call("viewer", "GET", "/infra/export"+q, nil)
		if !strings.Contains(body, "secret: main-db") {
			t.Fatalf("export lacks the reference: %s", body)
		}
		noValue("export", body)
	}

	// The audit log names the connection, not the value.
	evs, _ := st.ListAudit(ctx, domain.AuditQuery{WorkspaceID: "ws", ActionPrefix: "infra.", Limit: 50})
	raw, _ := json.Marshal(evs)
	noValue("audit", string(raw))
	if !strings.Contains(string(raw), `"secrets":["main-db"]`) {
		t.Fatalf("audit lacks the connection names: %s", raw)
	}

	// The stored rows hold no value either.
	svc, _ := st.Service(ctx, "ws", "web")
	rawSvc, _ := json.Marshal(svc)
	noValue("stored application", string(rawSvc))

	// In use, the connection cannot be deleted.
	if code, body := call("owner", "DELETE", "/credentials/"+cred.ID, nil); code != http.StatusConflict || !strings.Contains(body, "application web") {
		t.Fatalf("delete in use: %d %s", code, body)
	}
}
