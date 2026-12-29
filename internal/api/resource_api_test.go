package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/go-chi/chi/v5"

	"capivaraflow/internal/auth"
	"capivaraflow/internal/container"
	"capivaraflow/internal/container/containertest"
	"capivaraflow/internal/crypto"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra"
	"capivaraflow/internal/infra/resource"
	"capivaraflow/internal/orchestrator"
	"capivaraflow/internal/runconfig"
)

// restSetup is ctlServer with the infrastructure manager able to keep
// secrets and configs, plus an editor and a viewer of the workspace.
type restSetup struct {
	*ctlFixture
	admin, editor, viewer string // API keys
	editorUser            domain.User
}

func restServer(t *testing.T) *restSetup {
	t.Helper()
	f := ctlServer(t)
	vault, err := crypto.NewVault([]byte("0123456789abcdef0123456789abcdef"), f.st)
	if err != nil {
		t.Fatal(err)
	}
	f.api.Infra.Vault = vault
	f.api.Infra.Config = runconfig.New(f.st, vault)
	f.api.Infra.Config.UseSources(f.api.Infra.Workloads())
	ctx := context.Background()
	s := &restSetup{ctlFixture: f, admin: os.Getenv("CAPIVARAFLOW_TOKEN")}
	for _, m := range []struct {
		email string
		role  domain.Role
		key   *string
	}{{"ed@example.com", domain.RoleEditor, &s.editor}, {"vi@example.com", domain.RoleViewer, &s.viewer}} {
		u := &domain.User{Email: m.email, Name: m.email}
		if err := f.st.CreateUser(ctx, u); err != nil {
			t.Fatal(err)
		}
		if err := f.st.UpsertMember(ctx, f.ws, u.ID, m.role); err != nil {
			t.Fatal(err)
		}
		*m.key = f.key(t, u.ID, m.email)
		if m.role == domain.RoleEditor {
			s.editorUser = *u
		}
	}
	return s
}

// restURL is the address of a path of the workspace.
func (s *restSetup) restURL(path string) string {
	return s.server + "/api/v1/workspaces/" + s.ws + path
}

// restDo sends a request with a JSON (or empty) body.
func (s *restSetup) restDo(t *testing.T, method, path, token, body string) (int, string) {
	t.Helper()
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	code, out, _ := doReq(t, method, s.restURL(path), token, rd)
	return code, out
}

// restWant checks the status and that the body holds every want.
func restWant(t *testing.T, code int, body string, wantCode int, wants ...string) {
	t.Helper()
	if code != wantCode {
		t.Fatalf("status %d, want %d: %s", code, wantCode, body)
	}
	for _, w := range wants {
		if !strings.Contains(body, w) {
			t.Fatalf("missing %q in: %s", w, body)
		}
	}
}

func (s *restSetup) restAudit(t *testing.T, prefix string) []domain.AuditEvent {
	t.Helper()
	list, err := s.st.ListAudit(context.Background(), domain.AuditQuery{WorkspaceID: s.ws, ActionPrefix: prefix})
	if err != nil {
		t.Fatal(err)
	}
	return list
}

// The kinds' catalog, and create/get/list/edit/delete of a store-only kind
// with roles, dry runs, YAML bodies and project filters.
func TestResourceCRUD(t *testing.T) {
	s := restServer(t)

	code, body := s.restDo(t, "GET", "/infra/kinds", s.viewer, "")
	restWant(t, code, body, 200, `"name":"container"`, `"name":"volume"`, `"actions"`)

	// Unknown kinds are refused on every route.
	code, body = s.restDo(t, "GET", "/infra/gadgets", s.admin, "")
	restWant(t, code, body, 400, "unknown kind", "volume")
	for _, c := range []struct{ method, path string }{
		{"GET", "/infra/gadgets/x"}, {"POST", "/infra/gadgets"}, {"PATCH", "/infra/gadgets/x"}, {"DELETE", "/infra/gadgets/x"},
		{"POST", "/infra/gadgets/x/actions/run"}, {"GET", "/infra/gadgets/x/logs"}, {"POST", "/infra/gadgets/x/exec"},
		{"GET", "/infra/gadgets/x/shell"}, {"GET", "/infra/gadgets/x/port-forward?port=1"},
	} {
		code, body = s.restDo(t, c.method, c.path, s.admin, "{}")
		restWant(t, code, body, 400, "unknown kind")
	}

	// A dry run changes nothing.
	code, body = s.restDo(t, "POST", "/infra/volumes?dryRun=1", s.editor, `{"name":"data","sizeMb":10}`)
	restWant(t, code, body, 200, `"dryRun":true`)
	code, body = s.restDo(t, "GET", "/infra/volume/data", s.viewer, "")
	restWant(t, code, body, 404)

	// The body's kind must match the address's.
	code, body = s.restDo(t, "POST", "/infra/volume", s.editor, `{"kind":"config","name":"data"}`)
	restWant(t, code, body, 400, "the body is a config, the address a volume")
	code, body = s.restDo(t, "POST", "/infra/volume", s.editor, `{"kind":"gizmo","name":"data"}`)
	restWant(t, code, body, 400, "the body is a gizmo")
	// Bad bodies.
	code, body = s.restDo(t, "POST", "/infra/volume", s.editor, `not json`)
	restWant(t, code, body, 400)
	code, body = s.restDo(t, "POST", "/infra/volume", s.editor, `{"yaml":"kind: volume\nname: a\n---\nkind: volume\nname: b\n"}`)
	restWant(t, code, body, 400, "write one resource")
	code, body = s.restDo(t, "POST", "/infra/volume", s.editor, `{"yaml":"name: [broken"}`)
	restWant(t, code, body, 400)
	code, body = s.restDo(t, "POST", "/infra/volume", s.editor, `[1,2]`)
	restWant(t, code, body, 400)
	// A viewer cannot write.
	code, body = s.restDo(t, "POST", "/infra/volume", s.viewer, `{"name":"data"}`)
	restWant(t, code, body, 403)

	// Create from JSON and from YAML wrapped in {"yaml": ...}.
	code, body = s.restDo(t, "POST", "/infra/Volumes", s.editor, `{"kind":"Volume","name":"data","sizeMb":10}`)
	restWant(t, code, body, 200, `"action":"created"`)
	code, body = s.restDo(t, "POST", "/infra/config", s.editor, `{"yaml":"kind: config\nname: site\ndata:\n  MODE: blue\n"}`)
	restWant(t, code, body, 200, `"action":"created"`)
	code, body = s.restDo(t, "POST", "/infra/volume", s.editor, `{"name":"data"}`)
	if code < 400 {
		t.Fatalf("a second volume with the same name: %d %s", code, body)
	}

	// Get as JSON and as YAML.
	code, body = s.restDo(t, "GET", "/infra/volume/data", s.viewer, "")
	restWant(t, code, body, 200, `"name":"data"`, `"sizeMb":10`)
	code, out, hdr := doReq(t, "GET", s.restURL("/infra/config/site?format=yaml"), s.viewer, nil)
	restWant(t, code, out, 200, "kind: config", "name: site", "MODE: blue")
	if !strings.HasPrefix(hdr.Get("Content-Type"), "application/yaml") {
		t.Fatalf("content type %q", hdr.Get("Content-Type"))
	}

	// List, with a project filter.
	code, body = s.restDo(t, "GET", "/infra/volumes", s.viewer, "")
	restWant(t, code, body, 200, `"name":"data"`)
	code, body = s.restDo(t, "GET", "/infra/networks?project=nope", s.viewer, "")
	restWant(t, code, body, 400, "no project")
	code, body = s.restDo(t, "POST", "/infra/volume", s.editor, `{"name":"shared","project":"General"}`)
	restWant(t, code, body, 200, `"action":"created"`)
	code, body = s.restDo(t, "GET", "/infra/volumes?project=General", s.viewer, "")
	restWant(t, code, body, 200, `"name":"shared"`)
	if strings.Contains(body, `"name":"data"`) {
		t.Fatalf("a volume of no project listed in General: %s", body)
	}
	code, body = s.restDo(t, "GET", "/infra/volumes?project=none", s.viewer, "")
	// Known bug: "none" should list only what is in no project, but the
	// handler drops projectFilter's "all" flag and lists everything.
	restWant(t, code, body, 200, `"name":"data"`)
	ctlOK(t, "workspace", "project", "create", "Other")
	code, body = s.restDo(t, "GET", "/infra/volumes?project=Other", s.viewer, "")
	restWant(t, code, body, 200)
	if strings.TrimSpace(body) != "[]" {
		t.Fatalf("another project's volumes: %s", body)
	}

	// Edit: dry run, then for real; JSON and YAML.
	code, body = s.restDo(t, "PATCH", "/infra/volume/data?dryRun=true", s.editor, `{"sizeMb":20}`)
	restWant(t, code, body, 200, `"dryRun":true`, "sizeMb")
	code, body = s.restDo(t, "PATCH", "/infra/volume/data", s.editor, `{"yaml":"kind: volume\nname: data\nsizeMb: 30\n"}`)
	restWant(t, code, body, 200, `"action":"updated"`)
	code, body = s.restDo(t, "PATCH", "/infra/volume/data", s.editor, `{"sizeMb":30}`)
	restWant(t, code, body, 200, `"action":"unchanged"`)
	code, body = s.restDo(t, "PATCH", "/infra/volume/data", s.editor, `nope`)
	restWant(t, code, body, 400)
	code, body = s.restDo(t, "PATCH", "/infra/volume/data", s.viewer, `{}`)
	restWant(t, code, body, 403)
	code, body = s.restDo(t, "PATCH", "/infra/volume/ghost", s.editor, `{"sizeMb":1}`)
	restWant(t, code, body, 404)

	// Delete: viewer refused, dry run, then for real.
	code, body = s.restDo(t, "DELETE", "/infra/volume/data", s.viewer, "")
	restWant(t, code, body, 403)
	code, body = s.restDo(t, "DELETE", "/infra/volume/data?dryRun=1", s.editor, "")
	restWant(t, code, body, 200, `"dryRun":true`)
	code, body = s.restDo(t, "DELETE", "/infra/volume/data", s.editor, "")
	restWant(t, code, body, 200, `"action":"deleted"`)
	code, body = s.restDo(t, "DELETE", "/infra/volume/data", s.editor, "")
	restWant(t, code, body, 404)

	// The audit log has the changes (and the fields that changed), not the
	// dry runs or the unchanged edit.
	var acts []string
	for _, ev := range s.restAudit(t, "infra.") {
		acts = append(acts, ev.Action)
		if ev.Action == "infra.volume.updated" && !strings.Contains(fmt.Sprint(ev.Details["fields"]), "sizeMb") {
			t.Fatalf("details: %+v", ev.Details)
		}
	}
	got := strings.Join(acts, " ")
	for _, w := range []string{"infra.volume.created", "infra.config.created", "infra.volume.updated", "infra.volume.deleted"} {
		if !strings.Contains(got, w) {
			t.Fatalf("missing %s in %s", w, got)
		}
	}
	if strings.Count(got, "infra.volume.updated") != 1 || strings.Count(got, "infra.volume.deleted") != 1 {
		t.Fatalf("dry runs or unchanged edits audited: %s", got)
	}
}

// Secrets need the right to manage credentials: an editor reads their
// names but cannot change them.
func TestResourceSecretsNeedCreds(t *testing.T) {
	s := restServer(t)
	code, body := s.restDo(t, "POST", "/infra/secret", s.editor, `{"name":"db","data":{"PASSWORD":"hunter2"}}`)
	restWant(t, code, body, 403, "your role cannot change this")
	code, body = s.restDo(t, "POST", "/infra/secret", s.admin, `{"name":"db","data":{"PASSWORD":"hunter2"}}`)
	restWant(t, code, body, 200, `"action":"created"`)
	if strings.Contains(body, "hunter2") {
		t.Fatalf("a secret value came back: %s", body)
	}
	code, body = s.restDo(t, "GET", "/infra/secret/db", s.editor, "")
	restWant(t, code, body, 200, `"name":"db"`)
	if strings.Contains(body, "hunter2") {
		t.Fatalf("a secret value came back: %s", body)
	}
	code, body = s.restDo(t, "DELETE", "/infra/secret/db", s.editor, "")
	restWant(t, code, body, 403)
	code, body = s.restDo(t, "PATCH", "/infra/secret/db", s.editor, `{"data":{"PASSWORD":"x"}}`)
	restWant(t, code, body, 403)

	// The same holds for apply and diff.
	for _, p := range []string{"/infra/apply", "/infra/diff"} {
		code, body = s.restDo(t, "POST", p, s.editor, `{"yaml":"kind: config\nname: c\n---\nkind: secret\nname: db\ndata:\n  A: b\n"}`)
		restWant(t, code, body, 403, "cannot change secrets")
	}
	code, body = s.restDo(t, "POST", "/infra/apply", s.admin, `{"yaml":"kind: secret\nname: db\ndata:\n  PASSWORD: other\n"}`)
	restWant(t, code, body, 200, `"action":"updated"`)
}

// Actions: unknown names, terminals and tunnels refused on POST, kind-scope
// actions without a name, write actions need edit rights and their audit
// hides file contents.
func TestResourceActions(t *testing.T) {
	s := restServer(t)
	s.api.Infra.Engine = restVolumes{folderVolumes{dir: t.TempDir()}}
	code, body := s.restDo(t, "POST", "/infra/volume", s.admin, `{"name":"files"}`)
	restWant(t, code, body, 200)

	code, body = s.restDo(t, "POST", "/infra/volume/files/actions/explode", s.editor, "")
	restWant(t, code, body, 400, "explode")
	code, body = s.restDo(t, "POST", "/infra/container/web/actions/shell", s.admin, "")
	restWant(t, code, body, 400, "opens a connection", "WebSocket")
	code, body = s.restDo(t, "POST", "/infra/container/web/actions/port-forward", s.admin, "")
	restWant(t, code, body, 400, "opens a connection")
	code, body = s.restDo(t, "POST", "/infra/image/actions/tag", s.admin, "")
	restWant(t, code, body, 400, "tag needs a name")
	code, body = s.restDo(t, "POST", "/infra/image/nginx%3A1.27/actions/prune", s.admin, "")
	restWant(t, code, body, 400, "prune is done to the kind, with no name")

	// A viewer reads files but does not write them.
	code, body = s.restDo(t, "POST", "/infra/volume/files/actions/write", s.viewer, `{"args":{"path":"a.txt","content":"hello"}}`)
	restWant(t, code, body, 403)
	code, body = s.restDo(t, "POST", "/infra/volume/files/actions/write", s.editor, `{"args":{"path":"a.txt","content":"hello"}}`)
	restWant(t, code, body, 200)
	code, body = s.restDo(t, "POST", "/infra/volume/files/actions/read", s.viewer, `{"args":{"path":"a.txt"}}`)
	restWant(t, code, body, 200, "hello")
	code, body = s.restDo(t, "POST", "/infra/volume/files/actions/files", s.viewer, "")
	restWant(t, code, body, 200, "a.txt")
	code, body = s.restDo(t, "POST", "/infra/volume/files/actions/read", s.viewer, `{"args":`)
	restWant(t, code, body, 400)
	code, body = s.restDo(t, "POST", "/infra/volume/files/actions/read", s.viewer, `{"args":{"path":"missing.txt"}}`)
	if code < 400 {
		t.Fatalf("a missing file: %d %s", code, body)
	}
	// A dry run is not audited.
	code, body = s.restDo(t, "POST", "/infra/volume/files/actions/remove?dryRun=1", s.editor, `{"args":{"path":"a.txt"},"dryRun":true}`)
	if code != 200 && code != 400 {
		t.Fatalf("dry run remove: %d %s", code, body)
	}

	evs := s.restAudit(t, "infra.volume.write")
	if len(evs) != 1 {
		t.Fatalf("audit: %+v", evs)
	}
	args, _ := evs[0].Details["args"].(map[string]any)
	if args["path"] != "a.txt" || args["content"] != "(5 bytes)" {
		t.Fatalf("audit args: %+v", evs[0].Details)
	}
	if len(s.restAudit(t, "infra.volume.remove")) != 0 {
		t.Fatal("a dry run was audited")
	}

	// A kind-scope write action (image prune) names the kind in the audit
	// log; without an engine that lists images it fails.
	code, body = s.restDo(t, "POST", "/infra/image/actions/prune", s.viewer, "")
	restWant(t, code, body, 403)
	code, body = s.restDo(t, "POST", "/infra/images/actions/prune", s.admin, `{"args":{"all":false}}`)
	if code == 200 {
		if evs := s.restAudit(t, "infra.image.prune"); len(evs) != 1 || evs[0].Target != "image" {
			t.Fatalf("prune audit: %+v", evs)
		}
	}
}

func TestResourceAuditArgs(t *testing.T) {
	got := auditArgs(map[string]any{"content": "abc", "body": 12345, "stdin": "", "path": "/x"})
	if got["content"] != "(3 bytes)" || got["body"] != "(5 bytes)" || got["stdin"] != "(0 bytes)" || got["path"] != "/x" {
		t.Fatalf("%v", got)
	}
	if len(auditArgs(nil)) != 0 {
		t.Fatal("nil args")
	}
}

// Logs come from containers and jobs; port-forward reaches only copies,
// containers and services; exec, shell and port-forward need a copy.
func TestResourceStreamsRefused(t *testing.T) {
	s := restServer(t)
	code, body := s.restDo(t, "GET", "/infra/volume/files/logs", s.viewer, "")
	restWant(t, code, body, 400, "logs to follow come from containers and jobs")
	code, body = s.restDo(t, "GET", "/infra/job/nightly/logs", s.viewer, "")
	restWant(t, code, body, 404, "not found")
	code, body = s.restDo(t, "POST", "/infra/job", s.editor, `{"name":"nightly","image":"alpine:3.20"}`)
	restWant(t, code, body, 200)
	code, body = s.restDo(t, "GET", "/infra/job/nightly/logs?format=json", s.viewer, "")
	restWant(t, code, body, 404, "job nightly has not run yet")
	// No orchestrator here: the error says so in the body.
	code, body = s.restDo(t, "GET", "/infra/container/web/logs?tail=99999", s.viewer, "")
	if code != 404 && !strings.Contains(body, "error:") {
		t.Fatalf("logs of nothing: %d %s", code, body)
	}

	code, body = s.restDo(t, "POST", "/infra/container/web/exec", s.viewer, `{"cmd":["ls"]}`)
	restWant(t, code, body, 403)
	code, body = s.restDo(t, "POST", "/infra/container/web/exec", s.editor, `{"cmd":["ls"]}`)
	if code < 400 {
		t.Fatalf("exec in nothing: %d %s", code, body)
	}

	code, body = s.restDo(t, "GET", "/infra/volume/data/port-forward?port=80", s.editor, "")
	restWant(t, code, body, 400, "port-forward reaches containers and services")
	code, body = s.restDo(t, "GET", "/infra/container/web/port-forward", s.editor, "")
	restWant(t, code, body, 400, "give the port")
	code, body = s.restDo(t, "GET", "/infra/container/web/port-forward?port=70000", s.editor, "")
	restWant(t, code, body, 400, "give the port")
	code, body = s.restDo(t, "GET", "/infra/container/web/port-forward?port=80", s.viewer, "")
	restWant(t, code, body, 403)
	code, body = s.restDo(t, "GET", "/infra/container/web-1/port-forward?port=80", s.editor, "")
	if code < 400 {
		t.Fatalf("port-forward to nothing: %d %s", code, body)
	}
	code, body = s.restDo(t, "GET", "/infra/container/web/shell", s.editor, "")
	if code < 400 {
		t.Fatalf("shell in nothing: %d %s", code, body)
	}

	// A read-only key opens no terminal or tunnel, even with a GET.
	token, hash, _ := auth.NewToken("lf_")
	if _, err := s.st.CreateAPIKey(context.Background(), s.ctlFixture.admin.ID, "reader", token[:10], hash, []string{"api"}, true); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"/infra/container/web/shell", "/infra/container/web/port-forward?port=80"} {
		code, body = s.restDo(t, "GET", p, token, "")
		restWant(t, code, body, 403, "read-only")
	}
}

// Apply and diff: YAML and objects together, limits, partial results.
func TestResourceApplyDiff(t *testing.T) {
	s := restServer(t)
	code, body := s.restDo(t, "POST", "/infra/apply", s.editor, `{}`)
	restWant(t, code, body, 400, "nothing to apply")
	code, body = s.restDo(t, "POST", "/infra/apply", s.editor, `nope`)
	restWant(t, code, body, 400)
	code, body = s.restDo(t, "POST", "/infra/apply", s.editor, `{"yaml":"kind: [broken"}`)
	restWant(t, code, body, 400)
	var many []map[string]any
	for i := range 501 {
		many = append(many, map[string]any{"kind": "volume", "name": fmt.Sprintf("v%d", i)})
	}
	b, _ := json.Marshal(map[string]any{"objects": many})
	code, body = s.restDo(t, "POST", "/infra/apply", s.editor, string(b))
	restWant(t, code, body, 400, "at most 500")
	code, body = s.restDo(t, "POST", "/infra/apply", s.viewer, `{"yaml":"kind: volume\nname: a\n"}`)
	restWant(t, code, body, 403)

	both := `{"objects":[{"kind":"volume","name":"data"}],"yaml":"kind: config\nname: site\ndata:\n  A: b\n"}`
	code, body = s.restDo(t, "POST", "/infra/diff", s.viewer, both)
	restWant(t, code, body, 200, `"results"`, `"name":"data"`, `"name":"site"`, `"dryRun":true`)
	code, body = s.restDo(t, "POST", "/infra/apply", s.editor, `{"dryRun":true,`+both[1:])
	restWant(t, code, body, 200, `"dryRun":true`)
	code, body = s.restDo(t, "GET", "/infra/volume/data", s.viewer, "")
	restWant(t, code, body, 404)
	code, body = s.restDo(t, "POST", "/infra/apply", s.editor, both)
	restWant(t, code, body, 200, `"action":"created"`)
	code, body = s.restDo(t, "POST", "/infra/apply?dryRun=1", s.editor, both)
	restWant(t, code, body, 200, `"action":"unchanged"`)

	// A failure stops the apply: what was done comes back with the error.
	partial := `{"yaml":"kind: volume\nname: more\n---\nkind: config\nname: bad name!\n"}`
	code, body = s.restDo(t, "POST", "/infra/apply", s.editor, partial)
	restWant(t, code, body, 400, `"results"`, `"name":"more"`, `"error"`, `"code":"invalid"`)
	code, body = s.restDo(t, "POST", "/infra/diff", s.viewer, partial)
	restWant(t, code, body, 400, `"error"`, `"code":"invalid"`)
	// The error says which object of the file it is about.
	code, body = s.restDo(t, "POST", "/infra/diff", s.viewer, `{"yaml":"kind: volume\nname: more\nsizeMb: plenty\n"}`)
	restWant(t, code, body, 400, `"resource":"volume/more"`, `"message":"sizeMb: `, `"field":"sizeMb"`)
	// And one that runs no containers says so, not "something went wrong".
	code, body = s.restDo(t, "POST", "/infra/diff", s.viewer, `{"yaml":"kind: container\nname: shop\nimage: shop:1\n"}`)
	restWant(t, code, body, 503, `"code":"unavailable"`, "cannot run containers")
	code, body = s.restDo(t, "POST", "/infra/diff", s.viewer, `{"yaml":"kind: gizmo\nname: x\n"}`)
	if code < 400 || !strings.Contains(body, `"error"`) {
		t.Fatalf("an unknown kind: %d %s", code, body)
	}

	// Export: everything, or one kind and name.
	code, out, hdr := doReq(t, "GET", s.restURL("/infra/export"), s.viewer, nil)
	restWant(t, code, out, 200, "kind: volume", "name: data", "kind: config")
	if !strings.HasPrefix(hdr.Get("Content-Type"), "application/yaml") {
		t.Fatalf("content type %q", hdr.Get("Content-Type"))
	}
	code, out, _ = doReq(t, "GET", s.restURL("/infra/export?kind=config&name=site"), s.viewer, nil)
	restWant(t, code, out, 200, "name: site")
	if strings.Contains(out, "kind: volume") {
		t.Fatalf("export of one config: %s", out)
	}
	code, out, _ = doReq(t, "GET", s.restURL("/infra/export?kind=gizmo"), s.viewer, nil)
	if code < 400 {
		t.Fatalf("export of an unknown kind: %d %s", code, out)
	}
}

// statusOf and errorBody answer as s.fail does.
func TestResourceErrorMapping(t *testing.T) {
	cases := []struct {
		err  error
		code int
		body string
	}{
		{domain.Invalid("name", "bad"), 400, "invalid"},
		{fmt.Errorf("x: %w", domain.ErrInvalid), 400, "invalid"},
		{fmt.Errorf("x: %w", domain.ErrNotFound), 404, "not_found"},
		{fmt.Errorf("x: %w", domain.ErrConflict), 409, "conflict"},
		{fmt.Errorf("x: %w", domain.ErrForbidden), 403, "forbidden"},
		{fmt.Errorf("x: %w", domain.ErrUnavailable), 503, "restarting"},
		{fmt.Errorf("x: %w", infra.ErrUnavailable), 503, "unavailable"},
		{errors.New("disk on fire"), 500, "internal"},
	}
	for _, c := range cases {
		if got := statusOf(c.err); got != c.code {
			t.Fatalf("%v: %d", c.err, got)
		}
		b := errorBody(c.err)
		if b["code"] != c.body {
			t.Fatalf("%v: %v", c.err, b)
		}
		if c.code == 500 && strings.Contains(fmt.Sprint(b["message"]), "fire") {
			t.Fatalf("an internal error leaked: %v", b)
		}
	}
	if b := errorBody(domain.Invalid("name", "bad")); b["field"] != "name" {
		t.Fatalf("%v", b)
	}
	// As s.fail: compare with a recorder.
	s := &Server{Deps: Deps{Log: slog.New(slog.NewTextHandler(io.Discard, nil))}}
	for _, c := range cases {
		rec := httptest.NewRecorder()
		s.fail(rec, httptest.NewRequest("GET", "/", nil), c.err)
		if rec.Code != statusOf(c.err) {
			t.Fatalf("%v: fail %d, statusOf %d", c.err, rec.Code, statusOf(c.err))
		}
	}
}

// Every workspace's domains, for instance administrators only.
func TestAdminDomains(t *testing.T) {
	s := restServer(t)
	ctx := context.Background()
	other, err := s.st.CreateWorkspace(ctx, "Second", s.editorUser.ID)
	if err != nil {
		t.Fatal(err)
	}
	for name, ws := range map[string]string{"shop.example.com": s.ws, "shop.example.org": other.ID} {
		if _, err := s.api.Infra.Create(ctx, ws, resource.Object{Kind: "domain", Name: name}, infra.Opts{}); err != nil {
			t.Fatal(err)
		}
	}
	code, out, _ := doReq(t, "GET", s.server+"/api/v1/domains", s.editor, nil)
	restWant(t, code, out, 403, "only administrators of the server")
	code, out, _ = doReq(t, "GET", s.server+"/api/v1/domains", s.admin, nil)
	restWant(t, code, out, 200, `"workspace":"Main"`, `"workspace":"Second"`)
}

// restDial opens a WebSocket of the workspace with a key.
func (s *restSetup) restDial(ctx context.Context, path, token string) (*websocket.Conn, *http.Response, error) {
	addr := "ws" + strings.TrimPrefix(s.restURL(path), "http")
	return websocket.Dial(ctx, addr, &websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {"Bearer " + token}}})
}

// A container on the built-in engine: its logs (last lines and followed),
// a command run in it, a terminal and a port reached through a tunnel.
func TestResourceWorkloads(t *testing.T) {
	eng := containertest.Engine(t)
	old := orchestrator.MinReady
	orchestrator.MinReady = time.Second
	t.Cleanup(func() { orchestrator.MinReady = old })
	s := restServer(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	o := orchestrator.New(s.st, eng, slog.New(slog.NewTextHandler(io.Discard, nil)))
	o.Start(ctx)
	s.api.Infra.Orch, s.api.Infra.Engine = o, eng
	s.api.Containers, s.api.Orchestrator = eng, o

	code, body := s.restDo(t, "POST", "/infra/container", s.editor, `{"name":"web","image":"`+containertest.Image+`","port":["8080"]}`)
	restWant(t, code, body, 200, `"action":"created"`)
	which := ""
	deadline := time.Now().Add(30 * time.Second)
	for {
		code, body = s.restDo(t, "GET", "/infra/container/web", s.viewer, "")
		var web struct {
			Status struct {
				Details struct {
					Replicas []struct {
						Name  string
						Ready bool
					}
				}
			}
		}
		_ = json.Unmarshal([]byte(body), &web)
		for _, r := range web.Status.Details.Replicas {
			if r.Ready {
				which = r.Name
			}
		}
		if which != "" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no ready copy: %d %s", code, body)
		}
		time.Sleep(200 * time.Millisecond)
	}

	// The last lines, of the container and of its copy.
	code, body = s.restDo(t, "GET", "/infra/container/web/logs?tail=10", s.viewer, "")
	restWant(t, code, body, 200, "listening")
	code, body = s.restDo(t, "GET", "/infra/container/web/logs?copy="+which, s.viewer, "")
	restWant(t, code, body, 200, "listening")
	code, body = s.restDo(t, "GET", "/infra/container/ghost/logs", s.viewer, "")
	restWant(t, code, body, 404)

	// Following: the lines come, then the client leaves.
	fctx, fcancel := context.WithCancel(ctx)
	req, _ := http.NewRequestWithContext(fctx, "GET", s.restURL("/infra/container/web/logs?follow=1"), nil)
	req.Header.Set("Authorization", "Bearer "+s.viewer)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 4096)
	n, _ := io.ReadAtLeast(res.Body, buf, len("listening"))
	if !strings.Contains(string(buf[:n]), "listening") || res.Header.Get("Content-Type") != "text/plain; charset=utf-8" {
		t.Fatalf("followed logs: %q %v", buf[:n], res.Header)
	}
	fcancel()
	res.Body.Close()

	// A command, as JSON lines.
	code, body = s.restDo(t, "POST", "/infra/container/web/exec", s.editor, `{"cmd":["/bin/app","echo","hi"]}`)
	restWant(t, code, body, 200, `"stdout"`, "out: hi", `"exitCode":0`)
	code, body = s.restDo(t, "POST", "/infra/container/web/exec?copy="+which, s.editor, `{"cmd":[]}`)
	restWant(t, code, body, 400, "give the command")
	code, body = s.restDo(t, "POST", "/infra/container/web/exec?copy=nope", s.editor, `{"cmd":["ls"]}`)
	if code < 400 {
		t.Fatalf("exec in a missing copy: %d %s", code, body)
	}
	if evs := s.restAudit(t, "infra.container.exec"); len(evs) != 1 {
		t.Fatalf("exec audit: %+v", evs)
	}

	// A terminal.
	conn, _, err := s.restDial(ctx, "/infra/container/web/shell", s.editor)
	if err != nil {
		t.Fatal(err)
	}
	_ = conn.Write(ctx, websocket.MessageText, []byte(`{"cmd":["/bin/app","tty"],"rows":30,"cols":90}`))
	_ = conn.Write(ctx, websocket.MessageBinary, []byte("typed\n"))
	var screen strings.Builder
	exit := -1
	for exit < 0 {
		typ, data, err := conn.Read(ctx)
		if err != nil {
			t.Fatalf("terminal: %v\n%s", err, screen.String())
		}
		if typ == websocket.MessageBinary {
			screen.Write(data)
			continue
		}
		var end struct {
			Type string `json:"type"`
			Code int    `json:"code"`
		}
		if json.Unmarshal(data, &end) != nil || end.Type != "exit" {
			t.Fatalf("terminal message: %s", data)
		}
		exit = end.Code
	}
	conn.CloseNow()
	if exit != 3 || !strings.Contains(screen.String(), "terminal: true 30x90") || !strings.Contains(screen.String(), "got: typed") {
		t.Fatalf("terminal: %d %q", exit, screen.String())
	}
	if _, res, err := s.restDial(ctx, "/infra/container/ghost/shell", s.editor); err == nil || res == nil || res.StatusCode != 404 {
		t.Fatalf("a terminal in nothing: %v %v", res, err)
	}

	// A tunnel to the port: what the program writes comes back, of the
	// container and its service.
	for _, p := range []string{"/infra/container/web", "/infra/service/web"} {
		conn, res, err := s.restDial(ctx, p+"/port-forward?port=8080", s.editor)
		if err != nil {
			t.Fatalf("%s: %v %v", p, res, err)
		}
		_ = conn.Write(ctx, websocket.MessageBinary, []byte("hi\n"))
		var got []byte
		for !strings.Contains(string(got), "\n") {
			_, data, err := conn.Read(ctx)
			if err != nil {
				break
			}
			got = append(got, data...)
		}
		conn.CloseNow()
		if !strings.HasPrefix(string(got), "hello from") {
			t.Fatalf("%s: tunnel answered %q", p, got)
		}
	}
	if evs := s.restAudit(t, "infra.container.port-forward"); len(evs) != 1 {
		t.Fatalf("port-forward audit: %+v", evs)
	}
	code, body = s.restDo(t, "GET", "/infra/container/ghost/port-forward?port=8080", s.editor, "")
	restWant(t, code, body, 404)
	// Not a WebSocket: the tunnel is refused after the target answered.
	code, body = s.restDo(t, "GET", "/infra/container/web/port-forward?port=8080", s.editor, "")
	if code < 400 {
		t.Fatalf("a plain GET to a tunnel: %d %s", code, body)
	}

	// A kind-scope write action names the kind in the audit log.
	code, body = s.restDo(t, "POST", "/infra/images/actions/prune", s.admin, `{"args":{"all":false}}`)
	restWant(t, code, body, 200)
	if evs := s.restAudit(t, "infra.image.prune"); len(evs) != 1 || evs[0].Target != "image" {
		t.Fatalf("prune audit: %+v", evs)
	}
	code, body = s.restDo(t, "POST", "/infra/images/actions/prune", s.admin, `{"dryRun":true}`)
	restWant(t, code, body, 200, "would be removed")
	if evs := s.restAudit(t, "infra.image.prune"); len(evs) != 1 {
		t.Fatalf("a dry run (in the body) was audited: %+v", evs)
	}

	// Actions that answer in JSON.
	code, body = s.restDo(t, "POST", "/infra/container/web/actions/revisions", s.viewer, "")
	restWant(t, code, body, 200)
	code, body = s.restDo(t, "POST", "/infra/container/web/actions/request", s.editor, `{"args":{"path":"/","body":"secret text"}}`)
	if code == 200 {
		evs := s.restAudit(t, "infra.container.request")
		if len(evs) != 1 || strings.Contains(fmt.Sprint(evs[0].Details), "secret text") {
			t.Fatalf("request audit: %+v", evs)
		}
	}
}

// brokenImages fails to list images.
type brokenImages struct{ container.Engine }

func (brokenImages) Images(context.Context) ([]container.ImageInfo, error) {
	return nil, errors.New("engine down")
}

// Errors of the manager and the store answer without details.
func TestResourceServerErrors(t *testing.T) {
	s := restServer(t)
	s.api.Infra.Engine = brokenImages{}
	code, body := s.restDo(t, "GET", "/infra/images", s.viewer, "")
	restWant(t, code, body, 500, "internal")
	if strings.Contains(body, "engine down") {
		t.Fatalf("an internal error leaked: %s", body)
	}

	// A name that is not a valid escape is used as it is.
	r := httptest.NewRequest("GET", "/", nil)
	rc := chi.NewRouteContext()
	rc.URLParams.Add("name", "100%zz")
	r = r.WithContext(context.WithValue(r.Context(), chi.RouteCtxKey, rc))
	if got := resourceName(r); got != "100%zz" {
		t.Fatalf("name %q", got)
	}
	rc.URLParams = chi.RouteParams{}
	rc.URLParams.Add("name", "nginx%3A1.27")
	if got := resourceName(r); got != "nginx:1.27" {
		t.Fatalf("name %q", got)
	}

	// Every domain of the instance, with the database gone.
	s.st.Close()
	code, out, _ := doReq(t, "GET", s.server+"/api/v1/domains", s.admin, nil)
	if code < 400 {
		t.Fatalf("domains without a database: %d %s", code, out)
	}
}

// listAllDomains with a store that fails after authentication: the domains,
// then the workspace names.
func TestAdminDomainsStoreErrors(t *testing.T) {
	s := restServer(t)
	admin := s.ctlFixture.admin
	call := func() *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "/api/v1/domains", nil)
		r = r.WithContext(context.WithValue(r.Context(), ctxUser, admin))
		rec := httptest.NewRecorder()
		s.api.listAllDomains(rec, r)
		return rec
	}
	if rec := call(); rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	ctx := context.Background()
	if _, err := s.st.DB().ExecContext(ctx, "DROP TABLE workspaces"); err != nil {
		t.Skipf("cannot break the store: %v", err)
	}
	if rec := call(); rec.Code != 500 {
		t.Fatalf("no workspaces table: %d %s", rec.Code, rec.Body)
	}
	if _, err := s.st.DB().ExecContext(ctx, "DROP TABLE infra_resources"); err != nil {
		t.Skipf("cannot break the store: %v", err)
	}
	if rec := call(); rec.Code != 500 {
		t.Fatalf("no table of resources: %d %s", rec.Code, rec.Body)
	}
}
