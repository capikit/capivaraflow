package container

import "testing"

// Only the system workspace runs containers that reach the server itself.
func TestHostAccess(t *testing.T) {
	ws := func(id string) map[string]string { return map[string]string{LabelWorkspace: id} }
	vol := []Mount{{Source: "data", Target: "/data"}}
	dir := []Mount{{Source: "/home/someone", Target: "/data"}}
	for _, c := range []struct {
		name string
		spec Spec
		ok   bool
	}{
		{"a volume", Spec{Labels: ws("w1"), Mounts: vol}, true},
		{"a server folder", Spec{Labels: ws("w1"), Mounts: dir}, false},
		{"the server's network", Spec{Labels: ws("w1"), Network: NetworkHost}, false},
		{"system: a server folder", Spec{Labels: ws(SystemWorkspace), Mounts: dir, Network: NetworkHost}, true},
		{"capivaraflow's own container", Spec{Mounts: dir}, true},
	} {
		if err := c.spec.HostAccess(); (err == nil) != c.ok {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}
