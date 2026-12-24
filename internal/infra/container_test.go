package infra

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra/resource"
)

// A folder written alone is a volume of the container's own: made with it,
// kept when the container goes and found again by the next of that name.
func TestContainerOwnVolumes(t *testing.T) {
	m := offlineManager(t)
	ctx := context.Background()
	objs, err := resource.Decode([]byte(`kind: container
name: db
image: postgres:17
port: 5432
health: /up
volumes:
  - /var/lib/data
  - {path: /etc/extra, sizeMb: 64}
`))
	if err != nil {
		t.Fatal(err)
	}
	// A dry run says what would be made and makes nothing.
	if _, err := m.Apply(ctx, "ws", objs, Opts{DryRun: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Get(ctx, "ws", "volume", "db-data"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("a dry run made the volume: %v", err)
	}
	if _, err := m.Apply(ctx, "ws", objs, Opts{}); err != nil {
		t.Fatal(err)
	}
	v, err := m.Get(ctx, "ws", "volume", "db-extra")
	if err != nil || !strings.HasPrefix(fmtAny(v.Spec["sizeMb"]), "64") {
		t.Fatalf("db-extra: %+v %v", v.Spec, err)
	}
	c, err := m.Get(ctx, "ws", "container", "db")
	if err != nil || !reflect.DeepEqual(c.Spec["volumes"], []any{"db-data:/var/lib/data", "db-extra:/etc/extra"}) || fmtAny(c.Spec["port"]) != "5432" {
		t.Fatalf("container: %v %v", c.Spec, err)
	}
	h, _ := c.Spec["health"].(map[string]any)
	if r, _ := h["readiness"].(map[string]any); r["path"] != "/up" {
		t.Fatalf("health: %v", c.Spec["health"])
	}
	// The same file changes nothing, though it is stored in its long form.
	if out, err := m.Apply(ctx, "ws", objs, Opts{DryRun: true}); err != nil || out[0].Action != ActUnchanged {
		t.Fatalf("again: %+v %v", out, err)
	}
	if _, err := m.Delete(ctx, "ws", "container", "db", Opts{}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Get(ctx, "ws", "volume", "db-data"); err != nil {
		t.Fatalf("the volume went with its container: %v", err)
	}
	if _, err := m.Apply(ctx, "ws", objs, Opts{}); err != nil {
		t.Fatalf("the container again, over its volumes: %v", err)
	}

	for want, list := range map[string][]any{
		"would be one volume": {"/a/data", "/b/data"},
		"too long":            {"/" + strings.Repeat("x", 70)},
	} {
		o := objOf("container", "two", map[string]any{"image": "x:1", "volumes": list})
		if _, err := m.Create(ctx, "ws", o, Opts{}); !errors.Is(err, domain.ErrInvalid) || !strings.Contains(err.Error(), want) {
			t.Errorf("%v: %v, want %q", list, err, want)
		}
	}
}

// A file with a kind of before says how to write it now.
func TestKindsOfBefore(t *testing.T) {
	m := offlineManager(t)
	for _, kind := range []string{"pod", "deployment", "Deployments"} {
		_, err := m.Apply(context.Background(), "ws", []resource.Object{objOf(kind, "a", map[string]any{"image": "x:1"})}, Opts{})
		if !errors.Is(err, domain.ErrInvalid) || !strings.Contains(err.Error(), "kind: container") {
			t.Errorf("%s: %v", kind, err)
		}
	}
	if _, err := m.List(context.Background(), "ws", "pod", ""); err == nil || !strings.Contains(err.Error(), "kind: container") {
		t.Errorf("list: %v", err)
	}
}

