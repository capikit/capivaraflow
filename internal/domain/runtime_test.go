package domain

import (
	"strings"
	"testing"
)

func TestRuntimeNormalize(t *testing.T) {
	r := Runtime{Entrypoint: []string{}, User: " 1000:1000 ", WorkDir: "/app/../srv/", Tmpfs: []TmpfsMount{{Target: "/tmp/", SizeMB: 16}},
		DNS: []string{" 1.1.1.1"}, Hosts: map[string]string{"db.local": "10.0.0.5"}}
	if err := r.normalize(); err != nil {
		t.Fatal(err)
	}
	if r.Entrypoint != nil || r.User != "1000:1000" || r.WorkDir != "/srv" || r.Tmpfs[0].Target != "/tmp" || r.DNS[0] != "1.1.1.1" || r.IsZero() {
		t.Fatalf("normalized: %+v", r)
	}
	empty := Runtime{Tmpfs: []TmpfsMount{}, DNS: []string{}, Hosts: map[string]string{}}
	if err := empty.normalize(); err != nil || !empty.IsZero() || runtimeOrNil(empty) != nil {
		t.Fatalf("empty: %+v %v", empty, err)
	}
	many := func(n int) []TmpfsMount {
		var out []TmpfsMount
		for i := 0; i < n; i++ {
			out = append(out, TmpfsMount{Target: "/t" + strings.Repeat("x", i+1)})
		}
		return out
	}
	hosts := map[string]string{}
	for i := 0; i <= MaxHosts; i++ {
		hosts["h"+strings.Repeat("x", i)] = "10.0.0.1"
	}
	for _, c := range []struct {
		r    Runtime
		want string
	}{
		{Runtime{User: "root; rm"}, "user"},
		{Runtime{WorkDir: "app"}, "absolute"},
		{Runtime{Tmpfs: many(MaxTmpfs + 1)}, "at most"},
		{Runtime{Tmpfs: []TmpfsMount{{Target: "tmp"}}}, "absolute"},
		{Runtime{Tmpfs: []TmpfsMount{{Target: "/"}}}, "absolute"},
		{Runtime{Tmpfs: []TmpfsMount{{Target: "/a"}, {Target: "/a/"}}}, "twice"},
		{Runtime{Tmpfs: []TmpfsMount{{Target: "/proc/x"}}}, "system"},
		{Runtime{Tmpfs: []TmpfsMount{{Target: "/a", SizeMB: MaxTmpfsMB + 1}}}, "size"},
		{Runtime{DNS: []string{"1.1.1.1", "1.0.0.1", "8.8.8.8", "8.8.4.4"}}, "at most"},
		{Runtime{DNS: []string{"dns.example.com"}}, "not an address"},
		{Runtime{Hosts: hosts}, "at most"},
		{Runtime{Hosts: map[string]string{"-bad": "10.0.0.1"}}, "host name"},
		{Runtime{Hosts: map[string]string{"ok": "x"}}, "not an address"},
	} {
		if err := c.r.normalize(); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%+v: %v, want %q", c.r, err, c.want)
		}
	}
	// Set, it changes what the copies run; empty, the hash of existing ones stays.
	a := Service{Name: "web", Image: "nginx:1"}
	b := a
	b.Runtime = Runtime{ReadOnly: true}
	if a.SpecHash() == b.SpecHash() || len(ChangedFields(a, b)) != 1 || ChangedFields(a, b)[0] != "runtime" {
		t.Fatalf("hash: %v", ChangedFields(a, b))
	}
	if err := (&Service{Name: "web", Image: "nginx:1", Replicas: 1, Runtime: Runtime{WorkDir: "x"}}).Normalize(); err == nil {
		t.Fatal("service runtime not checked")
	}
	if err := (&Job{Name: "j", Image: "nginx:1", Runtime: Runtime{WorkDir: "x"}}).Normalize(); err == nil {
		t.Fatal("job runtime not checked")
	}
}
