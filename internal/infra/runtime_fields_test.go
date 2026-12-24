package infra

import (
	"context"
	"strings"
	"testing"

	"capivaraflow/internal/infra/resource"
)

// How a copy and a job run comes back as it was written.
func TestRuntimeFieldsRoundTrip(t *testing.T) {
	m := offlineManager(t)
	ctx := context.Background()
	text := `kind: container
name: api
image: nginx:1
entrypoint: [/bin/sh, -c]
command: [exec nginx]
user: "101"
workDir: /srv
readOnly: true
tmpfs:
  - target: /tmp
    sizeMb: 32
dns: [1.1.1.1]
hosts:
  db.local: 10.0.0.5
---
kind: job
name: nightly
image: alpine:3
readOnly: true
tmpfs: [{target: /work}]
`
	objs, err := resource.Decode([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Apply(ctx, "ws", objs, Opts{}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		kind, name string
		wants      []string
	}{
		{"container", "api", []string{"entrypoint:", "- /bin/sh", `user: "101"`, "workDir: /srv", "readOnly: true", "target: /tmp", "sizeMb: 32", "- 1.1.1.1", "db.local: 10.0.0.5"}},
		{"job", "nightly", []string{"readOnly: true", "target: /work"}},
	} {
		o, err := m.Get(ctx, "ws", c.kind, c.name)
		if err != nil {
			t.Fatal(err)
		}
		y, _ := resource.EncodeYAML(o.Clean())
		for _, w := range c.wants {
			if !strings.Contains(string(y), w) {
				t.Fatalf("%s/%s lacks %q:\n%s", c.kind, c.name, w, y)
			}
		}
	}
	// Applying the same file again changes nothing.
	out, err := m.Apply(ctx, "ws", objs, Opts{DryRun: true})
	if err != nil || out[0].Action != ActUnchanged || out[1].Action != ActUnchanged {
		t.Fatalf("again: %+v %v", out, err)
	}
	bad, _ := resource.Decode([]byte("kind: container\nname: p\nimage: nginx:1\ndns: [nope]\n"))
	if _, err := m.Apply(ctx, "ws", bad, Opts{DryRun: true}); err == nil || !strings.Contains(err.Error(), "dns") {
		t.Fatalf("bad dns: %v", err)
	}
}
