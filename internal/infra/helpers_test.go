package infra

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"capivaraflow/internal/container/containertest"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra/resource"
)

// A copy's helpers come back as written, run beside it, keep their volume
// in use, and are checked.
func TestHelpersInCatalog(t *testing.T) {
	m := workloadManager(t)
	ctx := context.Background()
	ws := domain.SystemWorkspaceID
	if _, err := m.Create(ctx, ws, resource.Object{Kind: "volume", Name: "shared"}, Opts{}); err != nil {
		t.Fatal(err)
	}
	text := `kind: container
name: shop
image: ` + containertest.Image + `
command: [/bin/app, serve, "8080"]
port: [8080]
volumes: ["shared:/data"]
helpers:
  - name: fill
    image: ` + containertest.Image + `
    command: [/bin/app, write, /data/x, filled]
    volumes: ["shared:/data"]
    once: true
  - name: side
    image: ` + containertest.Image + `
    command: [/bin/app, serve, "9090"]
    env: {MODE: side}
`
	objs, err := resource.Decode([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Apply(ctx, ws, objs, Opts{}); err != nil {
		t.Fatal(err)
	}
	waitState(t, m, ws, "container", "shop", resource.StateReady)
	o, _ := m.Get(ctx, ws, "container", "shop")
	y, _ := resource.EncodeYAML(o.Clean())
	for _, w := range []string{"name: fill", "once: true", "- shared:/data", "MODE: side"} {
		if !strings.Contains(string(y), w) {
			t.Fatalf("lacks %q:\n%s", w, y)
		}
	}
	if out, err := m.Apply(ctx, ws, objs, Opts{DryRun: true}); err != nil || out[0].Action != ActUnchanged {
		t.Fatalf("again: %+v %v", out, err)
	}
	res, err := m.Act(ctx, ws, "container", "shop", "exec", map[string]any{"command": []any{"/bin/app", "get", "127.0.0.1:9090"}}, Opts{})
	if err != nil || !strings.Contains(fmtAny(res), "hello from") {
		t.Fatalf("the helper beside it: %v %v", res, err)
	}
	res, err = m.Act(ctx, ws, "container", "shop", "exec", map[string]any{"command": []any{"/bin/app", "cat", "/data/x"}}, Opts{})
	if err != nil || !strings.Contains(fmtAny(res), "filled") {
		t.Fatalf("the once helper's file: %v %v", res, err)
	}
	if _, err := m.Delete(ctx, ws, "volume", "shared", Opts{DryRun: true}); err == nil {
		t.Fatal("a volume in use was deleted")
	}
	// One only a helper mounts is in use too, named once per copy.
	if _, err := m.Create(ctx, ws, resource.Object{Kind: "volume", Name: "side-only"}, Opts{}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Create(ctx, ws, resource.Object{Kind: "container", Name: "lone", Spec: map[string]any{"image": containertest.Image, "stopped": true,
		"helpers": []any{map[string]any{"name": "h", "image": containertest.Image, "volumes": []any{"side-only:/a", "side-only:/b"}}}}}, Opts{}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Delete(ctx, ws, "volume", "side-only", Opts{DryRun: true}); err == nil || !strings.Contains(err.Error(), "container/lone") || strings.Count(err.Error(), "container/lone") != 1 {
		t.Fatalf("a volume only a helper mounts: %v", err)
	}

	for name, spec := range map[string]string{
		"no volume":  "helpers: [{name: a, image: x:1, volumes: [\"nope:/x\"]}]",
		"bad name":   "helpers: [{name: A_b, image: x:1}]",
		"no image":   "helpers: [{name: a}]",
		"twice":      "helpers: [{name: a, image: x:1}, {name: a, image: x:1}]",
		"bad env":    "helpers: [{name: a, image: x:1, env: {\"1x\": y}}]",
		"too many":   "helpers: [{name: a, image: x:1}, {name: b, image: x:1}, {name: c, image: x:1}, {name: d, image: x:1}, {name: e, image: x:1}]",
		"host mount": "helpers: [{name: a, image: x:1, volumes: [\"rel:x\"]}]",
	} {
		bad, err := resource.Decode([]byte("kind: copy\nname: p\nimage: x:1\n" + spec + "\n"))
		if err == nil {
			_, err = m.Apply(ctx, "ws2", bad, Opts{DryRun: true})
		}
		if err == nil {
			t.Fatalf("%s accepted", name)
		}
	}
}

func fmtAny(v any) string { return fmt.Sprintf("%+v", v) }
