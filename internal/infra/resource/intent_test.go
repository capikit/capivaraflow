package resource

import (
	"reflect"
	"strings"
	"testing"
)

func expand(t *testing.T, step string, params map[string]any) []Object {
	t.Helper()
	in, ok := IntentOf(step)
	if !ok {
		t.Fatalf("no intent %s", step)
	}
	objs, err := in.Expand(params)
	if err != nil {
		t.Fatalf("%s %v: %v", step, params, err)
	}
	return objs
}

func refs(objs []Object) string {
	var s []string
	for _, o := range objs {
		s = append(s, o.Kind+"/"+o.Name)
	}
	return strings.Join(s, " ")
}

// Every resource an intent makes is one the catalog accepts: its kind may
// be declared by a workflow and each field is a field of that kind.
func TestIntentsMakeResourcesOfTheCatalog(t *testing.T) {
	samples := map[string]map[string]any{
		"api":      {"name": "shop", "image": "ghcr.io/me/shop:1", "domain": "shop.example.com", "health": "/ready", "env": map[string]any{"A": "1"}},
		"site":     {"name": "www", "image": "local/site", "domain": "www.example.com"},
		"database": {"name": "db", "engine": "mysql"},
		"task":     {"name": "backup", "image": "alpine:3", "command": "tar czf /b.tgz /data", "schedule": "0 3 * * *", "env": []any{map[string]any{"name": "A", "value": "1"}}},
	}
	if len(Intents()) != len(samples) {
		t.Fatalf("an intent has no sample here: %d intents", len(Intents()))
	}
	for _, in := range Intents() {
		objs, err := in.Expand(samples[in.Name])
		if err != nil {
			t.Fatalf("%s: %v", in.Name, err)
		}
		if objs[0].Kind != in.Main || objs[0].Name != samples[in.Name]["name"] {
			t.Errorf("%s: the first resource is %s/%s, not its main %s", in.Name, objs[0].Kind, objs[0].Name, in.Main)
		}
		for _, o := range objs {
			k := KindOf(o.Kind)
			if k == nil || !k.Declarable {
				t.Fatalf("%s makes a %s, which a workflow cannot declare", in.Name, o.Kind)
			}
			fields := map[string]bool{}
			for _, f := range k.FieldNames() {
				fields[f] = true
			}
			for f := range o.Spec {
				if !fields[f] {
					t.Errorf("%s: %s has no field %q", in.Name, o.Kind, f)
				}
			}
		}
		if in.Title == "" || in.Help == "" || in.Makes == "" || in.Icon == "" {
			t.Errorf("%s lacks a text", in.Name)
		}
	}
}

func TestAPIAndSiteIntents(t *testing.T) {
	// Only what is required: the defaults, and no route without a domain.
	objs := expand(t, "run.api", map[string]any{"name": "api", "image": "local/api"})
	want := map[string]any{"image": "local/api", "replicas": 1, "ports": []any{8080}, "memoryMb": 256}
	if refs(objs) != "deployment/api" || !reflect.DeepEqual(objs[0].Spec, want) {
		t.Fatalf("%s %v", refs(objs), objs[0].Spec)
	}
	// Values as a form sends them (strings, a list of pairs) and as YAML does.
	objs = expand(t, "run.api", map[string]any{"name": "api", "image": "local/api", "port": "3000", "copies": float64(2), "domain": " api.example.com ",
		"health": "/health", "env": []any{map[string]any{"name": "LOG", "value": "info"}, map[string]any{"name": "", "value": "x"}}})
	d, r := objs[0].Spec, objs[1].Spec
	if refs(objs) != "deployment/api route/api" || d["replicas"] != 2 || !reflect.DeepEqual(d["ports"], []any{3000}) ||
		!reflect.DeepEqual(d["env"], map[string]any{"LOG": "info"}) ||
		!reflect.DeepEqual(d["health"], map[string]any{"readiness": map[string]any{"path": "/health", "port": 3000}}) ||
		!reflect.DeepEqual(r, map[string]any{"host": "api.example.com", "to": map[string]any{"service": "api", "port": 3000}}) {
		t.Fatalf("%v\n%v", d, r)
	}
	// A site has its domain, port 80 and a health check by default.
	objs = expand(t, "run.site", map[string]any{"name": "www", "image": "local/site", "domain": "www.example.com"})
	if refs(objs) != "deployment/www route/www" || !reflect.DeepEqual(objs[0].Spec["health"], map[string]any{"readiness": map[string]any{"path": "/", "port": 80}}) {
		t.Fatalf("%s %v", refs(objs), objs[0].Spec)
	}
}

func TestDatabaseIntent(t *testing.T) {
	objs := expand(t, "run.database", map[string]any{"name": "shop-db"})
	d := objs[0].Spec
	if refs(objs) != "deployment/shop-db volume/shop-db-data secret/shop-db" || d["image"] != "postgres:17" || d["strategy"] != "recreate" || d["replicas"] != 1 ||
		!reflect.DeepEqual(d["volumes"], []any{"shop-db-data:/var/lib/postgresql/data"}) ||
		!reflect.DeepEqual(d["env"], map[string]any{"POSTGRES_PASSWORD": map[string]any{"secret": "shop-db", "key": "password"}, "POSTGRES_DB": "shop_db"}) ||
		!reflect.DeepEqual(objs[2].Spec, map[string]any{"generate": []any{"password"}}) || objs[1].Spec["sizeMb"] != 2048 {
		t.Fatalf("%s\n%v\n%v", refs(objs), d, objs[2].Spec)
	}
	// The password is never among what the step declares.
	if _, has := objs[2].Spec["data"]; has {
		t.Fatal("the secret carries a value")
	}
	// postgres keeps its files elsewhere from 18 on; a tag with no number is a current one.
	for tag, dir := range map[string]string{"16-alpine": "/var/lib/postgresql/data", "17.2": "/var/lib/postgresql/data",
		"18": "/var/lib/postgresql", "18.1-alpine": "/var/lib/postgresql", "latest": "/var/lib/postgresql"} {
		got := expand(t, "run.database", map[string]any{"name": "db", "version": tag})[0].Spec["volumes"]
		if !reflect.DeepEqual(got, []any{"db-data:" + dir}) {
			t.Errorf("postgres:%s keeps its files in %v, want %s", tag, got, dir)
		}
	}
	objs = expand(t, "run.database", map[string]any{"name": "cache", "engine": "redis", "version": "7-alpine", "sizeMb": "256"})
	if refs(objs) != "deployment/cache volume/cache-data" || objs[0].Spec["image"] != "redis:7-alpine" || objs[0].Spec["env"] != nil || DatabasePort("redis") != 6379 {
		t.Fatalf("%s %v", refs(objs), objs[0].Spec)
	}
}

func TestTaskIntent(t *testing.T) {
	objs := expand(t, "run.task", map[string]any{"name": "report", "image": "alpine:3"})
	if refs(objs) != "job/report" || !reflect.DeepEqual(objs[0].Spec, map[string]any{"image": "alpine:3", "timeoutSec": 1800}) {
		t.Fatalf("%v", objs[0].Spec)
	}
	objs = expand(t, "run.task", map[string]any{"name": "report", "image": "alpine:3", "command": "echo hi", "schedule": "0 3 * * *", "timeoutMin": 5})
	if !reflect.DeepEqual(objs[0].Spec, map[string]any{"image": "alpine:3", "timeoutSec": 300, "command": []any{"sh", "-c", "echo hi"}, "schedule": "0 3 * * *"}) {
		t.Fatalf("%v", objs[0].Spec)
	}
}

func TestIntentSettingsAreChecked(t *testing.T) {
	for name, c := range map[string]struct {
		step   string
		params map[string]any
	}{
		"no name":        {"run.api", map[string]any{"image": "x"}},
		"no image":       {"run.api", map[string]any{"name": "a", "image": "  "}},
		"bad name":       {"run.api", map[string]any{"name": "My API", "image": "x"}},
		"port text":      {"run.api", map[string]any{"name": "a", "image": "x", "port": "eighty"}},
		"port fraction":  {"run.api", map[string]any{"name": "a", "image": "x", "port": 80.5}},
		"port bool":      {"run.api", map[string]any{"name": "a", "image": "x", "port": true}},
		"no copies":      {"run.api", map[string]any{"name": "a", "image": "x", "copies": -1}},
		"no memory":      {"run.api", map[string]any{"name": "a", "image": "x", "memoryMb": "0"}},
		"health word":    {"run.api", map[string]any{"name": "a", "image": "x", "health": "ready"}},
		"env text":       {"run.api", map[string]any{"name": "a", "image": "x", "env": "A=1"}},
		"env rows":       {"run.api", map[string]any{"name": "a", "image": "x", "env": []any{"A=1"}}},
		"site no domain": {"run.site", map[string]any{"name": "a", "image": "x"}},
		"unknown engine": {"run.database", map[string]any{"name": "a", "engine": "oracle"}},
		"version path":   {"run.database", map[string]any{"name": "a", "version": "evil/image:1"}},
		"no disk":        {"run.database", map[string]any{"name": "a", "sizeMb": 0}},
		"db no memory":   {"run.database", map[string]any{"name": "a", "memoryMb": -5}},
		"task no limit":  {"run.task", map[string]any{"name": "a", "image": "x", "timeoutMin": -1}},
		"task env":       {"run.task", map[string]any{"name": "a", "image": "x", "env": 3}},
	} {
		in, _ := IntentOf(c.step)
		if _, err := in.Expand(c.params); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	for _, step := range []string{"run.nothing", "infra.deployment", "core.set"} {
		if _, ok := IntentOf(step); ok {
			t.Errorf("%s is no intent", step)
		}
	}
	if n, err := (intentValues{"n": int64(7)}).num("n"); n != 7 || err != nil {
		t.Fatal(n, err)
	}
}
