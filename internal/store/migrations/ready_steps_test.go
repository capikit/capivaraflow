package migrations

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

const readyMigration = "20261224000002"

// The ready steps become the steps they stood for, and what they made is
// the same to the server.
func TestReadySteps(t *testing.T) {
	ctx := context.Background()
	at := map[string]any{"x": 10.0, "y": 20.0}
	ready := func(name, kind string, params map[string]any) map[string]any {
		s := step(name, "run."+kind, params)
		s["position"] = at
		return s
	}
	graph := func() map[string]any {
		return map[string]any{"nodes": []any{
			ready("DB", "database", map[string]any{"name": "shop-db", "engine": "mysql", "sizeMb": "1024"}),
			ready("API", "api", map[string]any{"name": "api", "image": "example.com/api:1", "domain": "API.example.com", "copies": 2.0,
				"env": []any{map[string]any{"name": "HOST", "value": "shop-db"}, map[string]any{"name": ""}}}),
			ready("Site", "site", map[string]any{"name": "site", "image": "nginx:1", "domain": "new.example.com"}),
			ready("Night", "task", map[string]any{"name": "night", "image": "alpine:3", "command": "echo hi", "schedule": "0 3 * * *", "env": map[string]any{"A": "1"}}),
			ready("New", "database", map[string]any{"name": "new-db", "sizeMb": "1024"}),
			step("Other", "core.set", nil),
		}, "edges": []any{map[string]any{"id": "e", "source": "DB", "target": "API"}}}
	}
	db := open(t)
	if err := migrateWith(ctx, db, only(func(n string) bool { return n < readyMigration })); err != nil {
		t.Fatal(err)
	}
	for _, r := range []any{
		&workflows{ID: "wf", WorkspaceID: "ws", Name: "Shop", Graph: graph(), CreatedAt: day, UpdatedAt: day},
		&services{ID: "s1", WorkspaceID: "ws", Name: "shop-db", Spec: map[string]any{"image": "mysql:8"}, CreatedAt: day, UpdatedAt: day},
		aResource("1", "ws", "container", "shop-db", "{}", managed("wf", "DB")),
		aResource("2", "ws", "volume", "shop-db-data", "{}", managed("wf", "DB")),
		aResource("3", "ws", "secret", "shop-db", "{}", managed("wf", "DB")),
		aResource("4", "ws", "domain", "api.example.com", `{"to":{"/":"container/api","/old":"container/old"},"tls":"off"}`, managed("wf", "API")),
		aResource("5", "ws", "volume", "elsewhere", "{}", managed("other", "DB")),
	} {
		if _, err := db.NewInsert().Model(r).Exec(ctx); err != nil {
			t.Fatal(err)
		}
	}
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
		p, _ := node["params"].(map[string]any)
		text, _ := p["resource"].(string)
		got[node["name"].(string)] = node["type"].(string) + "\n" + text
	}
	for name, want := range map[string]string{
		"DB":           "infra.container\nname: shop-db\ntemplate: mysql\nimage: mysql:8\nmemoryMb: 512\n",
		"API":          "infra.container\nname: api\nimage: example.com/api:1\nport: 8080\ncopies: 2\nmemoryMb: 256\nenv:\n  HOST: shop-db\n",
		"API address":  "infra.domain\nname: api.example.com\nto:\n  /: container/api\n  /old: container/old\ntls: \"off\"\n",
		"Site":         "infra.container\nname: site\nimage: nginx:1\nport: 80\ncopies: 1\nmemoryMb: 128\nhealth: /\n",
		"Site address": "infra.domain\nname: new.example.com\nto: container/site\n",
		"Night":        "infra.job\nname: night\nimage: alpine:3\ncommand:\n  - sh\n  - -c\n  - echo hi\nschedule: 0 3 * * *\ntimeoutSec: 1800\nenv:\n  A: \"1\"\n",
		"New":          "infra.container\nname: new-db\ntemplate: postgres\nimage: postgres:17\ndiskMb: 1024\nmemoryMb: 512\n",
		"Other":        "core.set\n",
	} {
		if got[name] != want {
			t.Errorf("%s:\n%s\nwant:\n%s", name, got[name], want)
		}
	}
	if edges := wf.Graph["edges"].([]any); len(edges) != 3 {
		t.Errorf("edges: %v", edges)
	}

	var svc services
	if err := db.NewSelect().Model(&svc).Where("id = 's1'").Scan(ctx); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(svc.Spec)
	sameJSON(t, "container", string(b), `{"image":"mysql:8","template":"mysql","login":{"type":"mysql","user":"root","database":"shop_db","secret":"shop-db","key":"password"}}`)
	var rows []infraResources
	if err := db.NewSelect().Model(&rows).Order("id ASC").Scan(ctx); err != nil {
		t.Fatal(err)
	}
	var held []string
	for _, r := range rows {
		held = append(held, r.Kind+"/"+r.Name+"="+r.ManagedNode)
	}
	if got := strings.Join(held, " "); got != "container/shop-db=DB volume/shop-db-data= secret/shop-db= domain/api.example.com=API address volume/elsewhere=DB" {
		t.Errorf("held: %s", got)
	}
}
