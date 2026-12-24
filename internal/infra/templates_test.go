package infra

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra/resource"
)

// withTemplates gives a manager the repository's templates.
func withTemplates(t *testing.T) *Manager {
	t.Helper()
	m := managedManager(t)
	files := map[string]string{"broken": "template: [", "newer": "template: newer\ntitle: N\nhelp: h\nrobots: 3"}
	names, _ := filepath.Glob("../../templates/*.yaml")
	for _, f := range names {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		files[filepath.Base(f)] = string(b)
	}
	m.Templates = func() map[string]string { return files }
	return m
}

// A database takes one line: the image, the folder to keep and a password
// come from the template, and are the container's own from then on.
func TestContainerFromATemplate(t *testing.T) {
	m := withTemplates(t)
	ctx, ws := context.Background(), "ws"
	db := objOf("container", "shop-db", map[string]any{"template": "postgres", "diskMb": 2048})

	plan, err := m.Create(ctx, ws, db, Opts{DryRun: true})
	if err != nil || !strings.Contains(plan.Message, "would be created from the template postgres: image postgres:17, port 5432, keeps /var/lib/postgresql, password in the secret shop-db (password)") {
		t.Fatalf("plan: %q %v", plan.Message, err)
	}
	for _, kind := range []string{"container", "secret"} {
		if _, err := m.Get(ctx, ws, kind, "shop-db"); !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("a dry run made the %s: %v", kind, err)
		}
	}
	// An editor may make one: the password is new, and nobody else's.
	if _, err := m.Create(ctx, ws, db, Opts{}); err != nil {
		t.Fatal(err)
	}
	o, err := m.Get(ctx, ws, "container", "shop-db")
	if err != nil {
		t.Fatal(err)
	}
	var cs resource.ContainerSpec
	if err := resource.DecodeSpec(o, &cs); err != nil {
		t.Fatal(err)
	}
	if cs.Image != "postgres:17" || cs.Template != "postgres" || cs.DiskMB != 2048 || cs.Login == nil || cs.Volumes[0].Volume != "shop-db-postgresql" || cs.Strategy != "recreate" {
		t.Fatalf("made: %+v", cs)
	}
	src, err := m.Workloads().Source(ctx, ws, "secret", "shop-db")
	if err != nil || len(src.Data["password"]) != 32 {
		t.Fatalf("password: %v", err)
	}

	// The same file again changes nothing, whatever the template says now.
	m.Templates = nil
	if out, err := m.Apply(ctx, ws, []resource.Object{db}, Opts{}); err != nil || out[0].Action != ActUnchanged {
		t.Fatalf("again: %+v %v", out, err)
	}
	// More room is a field of the container.
	if _, err := m.Edit(ctx, ws, "container", "shop-db", objOf("", "", map[string]any{"diskMb": 4096}), Opts{}); err != nil {
		t.Fatal(err)
	}
	if v, _ := m.Get(ctx, ws, "volume", "shop-db-postgresql"); v.Spec["sizeMb"] != float64(4096) {
		t.Fatalf("volume: %+v", v.Spec)
	}

	// A step opens it by its name.
	typ, data, err := m.Login(ctx, ws, "shop-db")
	if err != nil || typ != "postgres" || data["host"] != "shop-db" || data["user"] != "postgres" || data["database"] != "shop_db" || data["password"] != src.Data["password"] {
		t.Fatalf("login: %s %v", typ, err)
	}
}

// A container that uses another one is told where it is, whatever the order
// in the file.
func TestTemplateWithAnotherContainer(t *testing.T) {
	m := withTemplates(t)
	ctx, ws := AllowSecrets(context.Background()), "ws"
	blog := objOf("container", "blog", map[string]any{"template": "wordpress", "with": map[string]any{"database": "container/db"}})
	db := objOf("container", "db", map[string]any{"template": "mariadb"})
	for _, opt := range []Opts{{DryRun: true}, {}} {
		if _, err := m.Apply(ctx, ws, []resource.Object{blog, db}, opt); err != nil {
			t.Fatalf("%+v: %v", opt, err)
		}
	}
	env := func() map[string]resource.EnvVar {
		o, err := m.Get(ctx, ws, "container", "blog")
		if err != nil {
			t.Fatal(err)
		}
		var cs resource.ContainerSpec
		if err := resource.DecodeSpec(o, &cs); err != nil {
			t.Fatal(err)
		}
		return cs.Env
	}
	if e := env(); e["WORDPRESS_DB_HOST"].Value != "db:3306" || e["WORDPRESS_DB_PASSWORD"].Secret != "db" {
		t.Fatalf("env: %+v", e)
	}
	// Given another database, only what depends on it changes.
	if _, err := m.Create(ctx, ws, objOf("container", "db-new", map[string]any{"template": "mariadb"}), Opts{}); err != nil {
		t.Fatal(err)
	}
	change := objOf("", "", map[string]any{"env": map[string]any{"WP_DEBUG": "1"}, "with": map[string]any{"database": "db-new"}})
	if _, err := m.Edit(ctx, ws, "container", "blog", change, Opts{}); err != nil {
		t.Fatal(err)
	}
	if e := env(); e["WORDPRESS_DB_HOST"].Value != "db-new:3306" || e["WORDPRESS_DB_PASSWORD"].Secret != "db-new" || e["WP_DEBUG"].Value != "1" {
		t.Fatalf("env: %+v", e)
	}
}

func TestTemplateRefusals(t *testing.T) {
	m := withTemplates(t)
	ctx, ws := context.Background(), "ws"
	must := func(o resource.Object, ctx context.Context) {
		t.Helper()
		if _, err := m.Create(ctx, ws, o, Opts{}); err != nil {
			t.Fatal(err)
		}
	}
	must(objOf("container", "db", map[string]any{"template": "mariadb"}), ctx)
	must(objOf("container", "plain", map[string]any{"image": "nginx:1"}), ctx)
	must(objOf("secret", "mine", map[string]any{"data": map[string]any{"token": "x"}}), ctx)
	must(objOf("secret", "kept", map[string]any{"data": map[string]any{"password": "x"}}), ctx)
	wp := func(name string, with any) resource.Object {
		return objOf("container", name, map[string]any{"template": "wordpress", "with": with})
	}
	for what, o := range map[string]resource.Object{
		"no template \"fax\"":              objOf("container", "a", map[string]any{"template": "fax"}),
		"write the template too":           objOf("container", "a", map[string]any{"image": "x", "with": map[string]any{"database": "db"}}),
		"asks for database":                wp("a", nil),
		"no container \"ghost\"":           wp("a", map[string]any{"database": "ghost"}),
		"does not say how to open it":      wp("a", map[string]any{"database": "plain"}),
		"write the name of a container":    wp("a", map[string]any{"database": 3}),
		"write {what it asks for":          wp("a", "db"),
		"keeps its password in the secret": objOf("container", "mine", map[string]any{"template": "postgres"}),
		// The passwords of others need the permission, as always.
		"reading the secret db":   wp("a", map[string]any{"database": "db"}),
		"reading the secret kept": objOf("container", "kept", map[string]any{"template": "postgres"}),
		"secret mine needs": objOf("container", "a", map[string]any{"image": "x", "port": 80,
			"login": map[string]any{"type": "redis", "secret": "mine", "key": "token"}}),
	} {
		if _, err := m.Create(ctx, ws, o, Opts{}); err == nil || !strings.Contains(err.Error(), what) {
			t.Errorf("%s: %v", what, err)
		}
	}
	// What was refused left nothing behind.
	if _, err := m.Create(ctx, ws, objOf("container", "bad", map[string]any{"template": "postgres", "network": "nowhere"}), Opts{}); err == nil {
		t.Error("a network that is not there was taken")
	}
	if _, err := m.Get(ctx, ws, "secret", "bad"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("a refused container left its secret: %v", err)
	}
	if _, err := m.Edit(ctx, ws, "container", "plain", objOf("", "", map[string]any{"template": "postgres"}), Opts{}); err == nil || !strings.Contains(err.Error(), "fills in the fields of a new one") {
		t.Errorf("a template over a container: %v", err)
	}
	for name, what := range map[string]string{"plain": "does not say how", "ghost": "no container"} {
		if _, _, err := m.Login(ctx, ws, name); err == nil || !strings.Contains(err.Error(), what) {
			t.Errorf("login of %s: %v", name, err)
		}
	}
	list, err := m.Act(ctx, ws, "container", "", "templates", nil, Opts{})
	if err != nil || len(list.([]resource.Template)) < 5 {
		t.Errorf("templates: %v %v", list, err)
	}
	m.Templates = nil
	if _, err := m.Create(ctx, ws, objOf("container", "z", map[string]any{"template": "postgres"}), Opts{}); err == nil || !strings.Contains(err.Error(), "this server has no templates") {
		t.Errorf("no list: %v", err)
	}
}
