package migrations

import (
	"context"
	"strings"
	"testing"
)

// What a server may hold besides the usual keeps what it was: the row that
// is in use wins over one left behind, an address too long to keep leads
// nowhere, and a part of a shared name stays with who took it.
func TestContainersKeepWhatIsInUse(t *testing.T) {
	ctx := context.Background()
	long := strings.Repeat("a", 60) + "." + strings.Repeat("b", 60) + ".long.example.net"
	db := before(t,
		&services{ID: "s1", WorkspaceID: "w1", Name: "api", Spec: map[string]any{"image": "a"}, CreatedAt: day, UpdatedAt: day},
		&services{ID: "s2", WorkspaceID: "w1", Name: "db", Spec: map[string]any{"image": "b", "kind": "pod"}, CreatedAt: day, UpdatedAt: day},
		aResource("r1", "w1", "pod", "api", "{}"),
		aResource("r2", "w1", "deployment", "api", "{}", managed("wf", "Api"), func(r *infraResources) { r.Labels = `{"team":"web"}` }),
		aResource("r3", "w1", "deployment", "db", "{}"),
		aResource("r4", "w1", "pod", "db", "{}", managed("wf", "Db")),
		aResource("r5", "w1", "domain", "team.shared.example.com", "{}"),
		aResource("r6", "w1", "firewall", "office", `{"routes":["long"],"allow":["192.0.2.0/24"]}`),
		aRoute("t1", "w1", "long", long, "/", map[string]any{"service": "api", "port": 80}),
		aRoute("t2", "w1", "site", "x.team.shared.example.com", "/", map[string]any{"service": "api", "port": 80}),
	)
	if err := migrateWith(ctx, db, Migrations); err != nil {
		t.Fatal(err)
	}
	var rows []infraResources
	if err := db.NewSelect().Model(&rows).Order("kind", "name").Scan(ctx); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range rows {
		got = append(got, r.Kind+"/"+r.Name+"="+r.ManagedNode)
		if r.Kind == "firewall" {
			sameJSON(t, "firewall", r.Spec, `{"domains":["long.invalid"],"allow":["192.0.2.0/24"]}`)
		}
	}
	if s := strings.Join(got, " "); s != "container/api=Api container/db=Db domain/team.shared.example.com= domain/x.team.shared.example.com= firewall/office=" {
		t.Errorf("kept: %s", s)
	}
}

// A ready step whose address another step of the workflow has a part of
// says it there: an address is declared once.
func TestReadyStepSharesItsAddress(t *testing.T) {
	ctx := context.Background()
	graph := map[string]any{"nodes": []any{
		step("API", "run.api", map[string]any{"name": "api", "image": "example.com/api:1", "domain": "S.example.com"}),
		declares("Docs", "route", "name: docs\nhost: s.example.com\npath: /docs\nlabels: {team: web}\nto: {service: manual, port: 80}\n"),
		step("Site", "run.site", map[string]any{"name": "site", "image": "nginx:1", "domain": "new.example.com"}),
		step("Other", "run.site", map[string]any{"name": "other", "image": "nginx:1", "domain": "new.example.com"}),
	}}
	db := before(t,
		&services{ID: "s1", WorkspaceID: "w1", Name: "api", Spec: map[string]any{"image": "a"}, CreatedAt: day, UpdatedAt: day},
		aResource("r1", "w1", "route", "api", "{}", managed("wf", "API")),
		aResource("r2", "w1", "route", "docs", "{}", managed("wf", "Docs")),
		aRoute("t1", "w1", "api", "s.example.com", "/", map[string]any{"service": "api", "port": 8080}),
		aRoute("t2", "w1", "docs", "s.example.com", "/docs", map[string]any{"service": "manual", "port": 80}),
		&workflows{ID: "wf", WorkspaceID: "w1", Name: "Shop", Graph: graph, CreatedAt: day, UpdatedAt: day},
	)
	if err := migrateWith(ctx, db, Migrations); err != nil {
		t.Fatal(err)
	}
	var wf workflows
	if err := db.NewSelect().Model(&wf).Where("id = 'wf'").Scan(ctx); err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, n := range wf.Graph["nodes"].([]any) {
		node := n.(map[string]any)
		if node["type"] == "infra.domain" {
			got[node["name"].(string)], _ = node["params"].(map[string]any)["resource"].(string)
		}
	}
	want := map[string]string{
		"Docs":         "name: s.example.com\nlabels:\n  team: web\nto:\n  /: container/api:8080\n  /docs: container/manual:80\n",
		"Site address": "name: new.example.com\nto: container/site\n",
	}
	if len(got) != len(want) {
		t.Errorf("steps: %v", got)
	}
	for name, text := range want {
		if got[name] != text {
			t.Errorf("%s:\n%s\nwant:\n%s", name, got[name], text)
		}
	}
	var row infraResources
	if err := db.NewSelect().Model(&row).Where("kind = 'domain' AND name = 's.example.com'").Scan(ctx); err != nil || row.ManagedNode != "Docs" {
		t.Errorf("declared by %q: %v", row.ManagedNode, err)
	}
}
