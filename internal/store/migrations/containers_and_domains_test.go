package migrations

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/uptrace/bun"
	"go.yaml.in/yaml/v3"
)

const containersMigration = "20261224000001"

// before is a database as the version before containers left it.
func before(t *testing.T, rows ...any) *bun.DB {
	t.Helper()
	ctx := context.Background()
	db := open(t)
	if err := migrateWith(ctx, db, only(func(n string) bool { return n < containersMigration })); err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if _, err := db.NewInsert().Model(r).Exec(ctx); err != nil {
			t.Fatalf("%+v: %v", r, err)
		}
	}
	return db
}

var day = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

func aRoute(id, ws, name, host, path string, spec map[string]any) *routes {
	return &routes{ID: id, WorkspaceID: ws, ProjectID: "p-" + ws, Name: name, Host: host, Path: path, Spec: spec, CreatedAt: day, UpdatedAt: day}
}

func aResource(id, ws, kind, name, spec string, more ...func(*infraResources)) *infraResources {
	r := &infraResources{ID: id, WorkspaceID: ws, Kind: kind, Name: name, Spec: spec, Labels: "{}", Version: 1, CreatedAt: day, UpdatedAt: day}
	for _, f := range more {
		f(r)
	}
	return r
}

func managed(wf, node string) func(*infraResources) {
	return func(r *infraResources) { r.ManagedWorkflow, r.ManagedNode = wf, node }
}

func step(name, kind string, params map[string]any) map[string]any {
	return map[string]any{"id": name, "name": name, "type": kind, "params": params}
}

func declares(name, kind, text string) map[string]any {
	return step(name, "infra."+kind, map[string]any{"resource": text})
}

// Everything a server kept about pods, deployments and routes says the same
// thing as containers and domains.
func TestContainersAndDomains(t *testing.T) {
	ctx := context.Background()
	long := strings.Repeat("a", 60) + ".example.net"
	graph := map[string]any{"nodes": []any{
		declares("Api", "deployment", "# the API\nname: api\nimage: example.com/api:1 # pinned\nreplicas: 2\nports: [8080]\n"),
		declares("Db", "pod", "kind: pod\nmetadata:\n  name: db\nspec:\n  image: postgres:17\n  ports: [5432, 9187]\n"),
		declares("Address", "route", "# where people come\nname: api\nhost: Api.example.com\nto: {service: api, port: 8080}\nlabels: {team: web}\n"),
		declares("Docs", "route", "name: docs\nhost: api.example.com\npath: /docs\nstripPath: true\nto: {app: manual}\n"),
		declares("Port", "route", "name: db\nprotocol: tcp\nlistenPort: 30432\nto: {service: db, port: 5432}\n"),
		declares("Theirs", "route", "name: x\nhost: shared.example.com\npath: /two\nto: {service: api, port: 8080}\n"),
		declares("Off", "route", "name: off\nhost: off.example.com\nto: {split: [{service: api, port: 80, weight: 9}, {service: next, weight: 1}]}\n"),
		declares("Broken", "route", "name: [\n"),
		declares("Both", "service", "name: all\nselector: deployment/api\n"),
		step("Restart", "infra.action", map[string]any{"kind": "deployment", "name": "api", "action": "logs", "args": map[string]any{"pod": "api-1"}}),
		step("Check", "infra.action", map[string]any{"kind": "route", "name": "api", "action": "check"}),
		step("Who", "infra.action", map[string]any{"kind": "route", "name": "db", "action": "logs"}),
		step("Other", "http.request", map[string]any{"url": "https://example.com"}),
	}}
	graph["nodes"].([]any)[6].(map[string]any)["disabled"] = true
	still := map[string]any{"nodes": []any{step("Other", "http.request", nil)}}
	finished := day.Add(time.Hour)
	db := before(t,
		&services{ID: "s1", WorkspaceID: "w1", Name: "api", Spec: map[string]any{"image": "example.com/api:1"}, CreatedAt: day, UpdatedAt: day},
		&services{ID: "s2", WorkspaceID: "w1", Name: "db", Spec: map[string]any{"image": "postgres:17", "kind": "pod"}, CreatedAt: day, UpdatedAt: day},
		aResource("r01", "w1", "deployment", "api", "{}", managed("wf1", "Api")),
		aResource("r02", "w1", "pod", "db", "{}", managed("wf1", "Db")),
		aResource("r03", "w1", "pod", "api", "{}"), // left by a pod of before
		aResource("r04", "w1", "volume", "data", "{}", func(r *infraResources) { r.Owner = "deployment/api" }),
		aResource("r05", "w1", "service", "all", `{"match":{"app":"x"}}`),
		aResource("r06", "w1", "route", "api", "{}", managed("wf1", "Address"), func(r *infraResources) { r.Labels = `{"team":"web"}` }),
		aResource("r07", "w1", "route", "hooks", "{}", func(r *infraResources) { r.Labels = `{"team":"b","who":"me"}` }),
		aResource("r08", "w1", "domain", "example.com", "{}"),
		aResource("r09", "w1", "domain", "example.org", "{}"),
		aResource("r10", "w1", "domain", "later.example.edu", "{}"),
		aResource("r11", "w2", "domain", "two.example.org", "{}"),
		aResource("r12", "w1", "firewall", "office", `{"routes":["api","db","gone"],"allow":["192.0.2.0/24"]}`),
		aResource("r13", "w1", "firewall", "all", `{"deny":["203.0.113.9"]}`),
		aResource("r14", "w1", "firewall", "whole", `{"routes":["all"]}`),
		aResource("r15", "w1", "route", "shared", "{}", managed("wf2", "Shared")),
		aRoute("t1", "w1", "api", "api.example.com", "/", map[string]any{"service": "api", "port": 8080, "tls": "auto", "createdBy": "u1"}),
		aRoute("t2", "w1", "docs", "api.example.com", "/docs", map[string]any{"app": "manual", "stripPath": true, "tls": "off"}),
		aRoute("t3", "w1", "hooks", "api.example.com", "/hooks", map[string]any{"split": []any{map[string]any{"service": "api", "port": 8080, "weight": 90}, map[string]any{"service": "next", "weight": 10}}}),
		aRoute("t4", "w1", "db", "", "tcp:30432", map[string]any{"protocol": "tcp", "listenPort": 30432, "service": "db", "port": 5432}),
		aRoute("t5", "w1", "all", "*.example.org", "/", map[string]any{"service": "all", "port": 80, "tls": "manual"}),
		aRoute("t6", "w1", "here", "here.localhost", "/", map[string]any{"service": "api", "port": 8080, "tls": "off"}),
		aRoute("t7", "w1", "shared", "shared.example.com", "/", map[string]any{"service": "api", "port": 8080}),
		aRoute("t8", "w1", "long", long, "/", map[string]any{"app": "manual"}),
		aRoute("t9", "w1", "lost", "", "tcp:30433", map[string]any{"protocol": "tcp", "listenPort": 30433, "service": "nothing", "port": 1}),
		aRoute("ta", "sys", "panel", "panel.capi.example", "/", map[string]any{"panel": true}),
		&routeAccess{ID: "a1", WorkspaceID: "w1", Route: "docs", At: day},
		&routeAccess{ID: "a2", WorkspaceID: "w1", Route: "db", At: day},
		&routeAccess{ID: "a3", WorkspaceID: "w1", Route: "long", At: day},
		&infraEvents{ID: "e1", WorkspaceID: "w1", Kind: "route", ObjectID: "t2", ObjectName: "docs", FirstSeen: day, LastSeen: day},
		&infraEvents{ID: "e2", WorkspaceID: "w1", Kind: "route", ObjectID: "long-gone", FirstSeen: day, LastSeen: day},
		&workflows{ID: "wf1", WorkspaceID: "w1", Name: "Infra", Graph: graph, CreatedAt: day, UpdatedAt: day},
		&workflows{ID: "wf3", WorkspaceID: "w1", Name: "Plain", Graph: still, CreatedAt: day, UpdatedAt: day},
		&workflowVersions{ID: "v1", WorkflowID: "wf1", Number: 1, Graph: graph, CreatedAt: day},
		&executions{ID: "x1", WorkspaceID: "w1", WorkflowID: "wf1", Graph: graph, CreatedAt: day},
		&executions{ID: "x2", WorkspaceID: "w1", WorkflowID: "wf1", Graph: graph, CreatedAt: day, FinishedAt: &finished},
	)
	if err := migrateWith(ctx, db, Migrations); err != nil {
		t.Fatal(err)
	}

	var rows []infraResources
	if err := db.NewSelect().Model(&rows).Order("workspace_id", "kind", "name").Scan(ctx); err != nil {
		t.Fatal(err)
	}
	got := map[string]infraResources{}
	for _, r := range rows {
		got[r.WorkspaceID+"/"+r.Kind+"/"+r.Name] = r
	}
	for key, spec := range map[string]string{
		"w1/container/api":              `{}`,
		"w1/container/db":               `{}`,
		"w1/volume/data":                `{}`,
		"w1/service/all":                `{"match":{"app":"x"}}`,
		"w1/domain/api.example.com":     `{"to":{"/":"container/api:8080","/docs":{"to":"app/manual","stripPath":true},"/hooks":{"container/api:8080":90,"container/next":10}}}`,
		"w1/domain/*.example.org":       `{"to":"service/all:80","tls":"manual"}`,
		"w1/domain/here.localhost":      `{"to":"container/api:8080"}`,
		"w1/domain/shared.example.com":  `{"to":"container/api:8080"}`,
		"w1/domain/" + long:             `{"to":"app/manual"}`,
		"w1/domain/example.org":         `{}`, // another workspace has a part of it
		"w1/domain/later.example.edu":   `{}`, // nothing used it yet
		"w2/domain/two.example.org":     `{}`,
		"sys/domain/panel.capi.example": `{"to":"panel"}`,
		"w1/firewall/office":            `{"domains":["api.example.com/","gone.invalid"],"containers":["db"],"allow":["192.0.2.0/24"]}`,
		"w1/firewall/all":               `{"deny":["203.0.113.9"]}`,
		"w1/firewall/whole":             `{"domains":["*.example.org"]}`,
	} {
		r, ok := got[key]
		if !ok {
			t.Errorf("no %s", key)
			continue
		}
		sameJSON(t, key, r.Spec, spec)
		delete(got, key)
	}
	for key := range got {
		t.Errorf("%s should not be there", key)
	}
	find := func(kind, name string) infraResources {
		for _, r := range rows {
			if r.WorkspaceID == "w1" && r.Kind == kind && r.Name == name {
				return r
			}
		}
		return infraResources{}
	}
	if r := find("domain", "api.example.com"); r.ManagedWorkflow != "wf1" || r.ManagedNode != "Address" || r.ProjectID != "p-w1" || r.CreatedBy != "u1" || !r.CreatedAt.Equal(day) {
		t.Errorf("who has the domain: %+v", r)
	} else {
		sameJSON(t, "labels", r.Labels, `{"team":"web","who":"me"}`)
	}
	if o := find("volume", "data").Owner; o != "container/api" {
		t.Errorf("owner %q", o)
	}

	var svc services
	if err := db.NewSelect().Model(&svc).Where("id = 's2'").Scan(ctx); err != nil || !reflect.DeepEqual(svc.Spec["publish"], []any{map[string]any{"server": 30432.0, "port": 5432.0}}) {
		t.Errorf("published: %v %v", svc.Spec, err)
	}

	var seen []routeAccess
	if err := db.NewSelect().Model(&seen).Order("id").Scan(ctx); err != nil {
		t.Fatal(err)
	}
	if seen[0].Route != "api.example.com" || seen[1].Route != "container/db" || len(seen[2].Route) != 64 || !strings.HasPrefix(seen[2].Route, long[:47]+"~") {
		t.Errorf("visitors: %+v", seen)
	}
	var events []infraEvents
	if err := db.NewSelect().Model(&events).Scan(ctx); err != nil || len(events) != 1 || events[0].Kind != "domain" || events[0].ObjectID != "t1" || events[0].ObjectName != "api.example.com" {
		t.Errorf("events: %+v %v", events, err)
	}

	var wf workflows
	var v workflowVersions
	var x1, x2 executions
	for m, id := range map[any]string{&wf: "wf1", &v: "v1", &x1: "x1", &x2: "x2"} {
		if err := db.NewSelect().Model(m).Where("id = ?", id).Scan(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if !reflect.DeepEqual(wf.Graph, v.Graph) || !reflect.DeepEqual(wf.Graph, x1.Graph) {
		t.Error("the draft, the version and the run waiting are not written alike")
	}
	if fmt.Sprint(x2.Graph["nodes"].([]any)[0].(map[string]any)["type"]) != "infra.deployment" {
		t.Error("a finished run was rewritten")
	}
	nodes := map[string]map[string]any{}
	for _, n := range wf.Graph["nodes"].([]any) {
		nodes[n.(map[string]any)["name"].(string)] = n.(map[string]any)
	}
	yamlOf := func(name string) string {
		s, _ := nodes[name]["params"].(map[string]any)["resource"].(string)
		return s
	}
	for name, want := range map[string]struct {
		kind string
		off  bool
		yaml string
	}{
		"Api":     {"container", false, "name: api\nimage: example.com/api:1\ncopies: 2\nport: 8080"},
		"Db":      {"container", false, "kind: container\nmetadata: {name: db}\nspec: {image: \"postgres:17\", port: [5432, 9187], publish: [\"30432:5432\"]}"},
		"Address": {"domain", false, "name: api.example.com\nlabels: {team: web}\nto: {/: \"container/api:8080\", /docs: {to: app/manual, stripPath: true}, /hooks: {\"container/api:8080\": 90, container/next: 10}}"},
		"Docs":    {"domain", true, "name: api.example.com\nto: {/docs: {to: app/manual, stripPath: true}}"},
		"Port":    {"domain", true, ""},
		"Theirs":  {"domain", true, "name: shared.example.com\nto: \"container/api:8080\""},
		"Off":     {"domain", true, "name: off.example.com\nto: {\"container/api:80\": 9, container/next: 1}"},
		"Broken":  {"domain", false, ""},
		"Both":    {"service", false, "name: all\nselector: container/api"},
	} {
		n := nodes[name]
		if n["type"] != "infra."+want.kind || (n["disabled"] == true) != want.off {
			t.Errorf("%s: %v disabled %v", name, n["type"], n["disabled"])
		}
		if want.yaml == "" {
			if n["notes"] == nil {
				t.Errorf("%s: nothing says what became of it", name)
			}
			continue
		}
		var a, b any
		if yaml.Unmarshal([]byte(yamlOf(name)), &a) != nil || yaml.Unmarshal([]byte(want.yaml), &b) != nil || !reflect.DeepEqual(a, b) {
			t.Errorf("%s:\n%s\nwant\n%s", name, yamlOf(name), want.yaml)
		}
	}
	if !strings.Contains(yamlOf("Api"), "# the API") || !strings.Contains(yamlOf("Api"), "# pinned") || !strings.Contains(yamlOf("Address"), "# where people come") {
		t.Errorf("comments were lost:\n%s\n%s", yamlOf("Api"), yamlOf("Address"))
	}
	for name, want := range map[string]map[string]any{
		"Restart": {"kind": "container", "name": "api", "action": "logs", "args": map[string]any{"copy": "api-1"}},
		"Check":   {"kind": "domain", "name": "api.example.com", "action": "check"},
		"Who":     {"kind": "container", "name": "db", "action": "visits"},
	} {
		if p := nodes[name]["params"]; !reflect.DeepEqual(p, any(want)) {
			t.Errorf("%s: %v", name, p)
		}
	}
}

func sameJSON(t *testing.T, what, got, want string) {
	t.Helper()
	var a, b any
	if json.Unmarshal([]byte(got), &a) != nil || json.Unmarshal([]byte(want), &b) != nil || !reflect.DeepEqual(a, b) {
		t.Errorf("%s: %s, want %s", what, got, want)
	}
}

// A database that cannot be read or holds what nobody can is left as it was,
// and the server says which part.
func TestContainersAndDomainsFailures(t *testing.T) {
	ctx := context.Background()
	for want, spoil := range map[string]string{
		"read resources":  "DROP TABLE infra_resources",
		"read containers": "DROP TABLE services",
		"read routes":     "DROP TABLE routes",
		"read workflows":  "DROP TABLE workflows",
		"read runs":       "DROP TABLE executions",
		"firewall bad":    `INSERT INTO infra_resources (id, workspace_id, kind, name, spec, labels, created_at, updated_at) VALUES ('f', 'w', 'firewall', 'bad', '{', '{}', '2026-12-01', '2026-12-01')`,
		"route bad":       `INSERT INTO routes (id, workspace_id, name, path, spec, created_at, updated_at) VALUES ('r', 'w', 'bad', '/', '{"port":"x"}', '2026-12-01', '2026-12-01')`,
	} {
		db := before(t, aResource("r01", "w1", "pod", "db", "{}"))
		if _, err := db.ExecContext(ctx, spoil); err != nil {
			t.Fatal(err)
		}
		if err := migrateWith(ctx, db, Migrations); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
		if want == "read resources" {
			continue
		}
		if n, err := db.NewSelect().Model((*infraResources)(nil)).Where("kind = 'pod'").Count(ctx); err != nil || n != 1 {
			t.Errorf("%s: half of it was written (%d, %v)", want, n, err)
		}
	}
}
