package domain

import (
	"fmt"
	"net/netip"
	"path"
	"regexp"
	"strings"
)

// Runtime is how a pod's container runs, past image and command: the
// entrypoint, user and folder it starts with, whether its own files can be
// written, folders in memory, name servers and more hosts. Every field is
// optional; empty keeps what the image says.
type Runtime struct {
	// Entrypoint replaces the image's; Command then gives its arguments.
	Entrypoint []string `json:"entrypoint,omitempty"`
	// User runs the process as this user ("1000", "1000:1000" or a name of
	// the image).
	User string `json:"user,omitempty"`
	// WorkDir is the folder it starts in.
	WorkDir string `json:"workDir,omitempty"`
	// ReadOnly: the container's own files cannot be written (volumes and
	// tmpfs still can).
	ReadOnly bool `json:"readOnly,omitempty"`
	// Tmpfs are folders in memory, empty at every start.
	Tmpfs []TmpfsMount `json:"tmpfs,omitempty"`
	// DNS replaces the name servers (addresses): the workspace's names are
	// then not answered.
	DNS []string `json:"dns,omitempty"`
	// Hosts are more names in /etc/hosts: name → address.
	Hosts map[string]string `json:"hosts,omitempty"`
}

// TmpfsMount is a folder in memory, counted in the pod's memory.
type TmpfsMount struct {
	Target string `json:"target"`
	SizeMB int64  `json:"sizeMb,omitempty"`
}

// Limits of a runtime.
const (
	MaxTmpfs   = 8
	MaxTmpfsMB = 4096
	MaxDNS     = 3
	MaxHosts   = 64
)

var (
	userRe     = regexp.MustCompile(`^[a-z_][a-z0-9_.-]{0,31}(:[a-z_][a-z0-9_.-]{0,31}|:[0-9]{1,10})?$|^[0-9]{1,10}(:[0-9]{1,10})?$`)
	hostNameRe = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9.-]{0,251}[a-zA-Z0-9])?$`)
)

// IsZero says that nothing is set.
func (r Runtime) IsZero() bool {
	return len(r.Entrypoint) == 0 && r.User == "" && r.WorkDir == "" && !r.ReadOnly && len(r.Tmpfs) == 0 && len(r.DNS) == 0 && len(r.Hosts) == 0
}

func (r *Runtime) normalize() error {
	if len(r.Entrypoint) == 0 {
		r.Entrypoint = nil
	}
	if r.User = strings.TrimSpace(r.User); r.User != "" && !userRe.MatchString(r.User) {
		return Invalid("user", "a user id (1000), id:group (1000:1000) or a name of the image (nobody)")
	}
	if r.WorkDir = strings.TrimSpace(r.WorkDir); r.WorkDir != "" {
		if !path.IsAbs(r.WorkDir) {
			return Invalid("workDir", "an absolute folder, like /app")
		}
		r.WorkDir = path.Clean(r.WorkDir)
	}
	if len(r.Tmpfs) > MaxTmpfs {
		return Invalid("tmpfs", fmt.Sprintf("at most %d", MaxTmpfs))
	}
	seen := map[string]bool{}
	for i := range r.Tmpfs {
		t := &r.Tmpfs[i]
		t.Target = strings.TrimSpace(t.Target)
		if !path.IsAbs(t.Target) || path.Clean(t.Target) == "/" {
			return Invalid("tmpfs", fmt.Sprintf("%q: an absolute folder that is not /, like /tmp", t.Target))
		}
		t.Target = path.Clean(t.Target)
		if seen[t.Target] {
			return Invalid("tmpfs", t.Target+" is there twice")
		}
		seen[t.Target] = true
		for _, p := range []string{"/proc", "/dev", "/sys", "/etc/hosts", "/etc/resolv.conf", "/etc/hostname"} {
			if t.Target == p || strings.HasPrefix(t.Target, p+"/") {
				return Invalid("tmpfs", t.Target+" is the system's")
			}
		}
		if t.SizeMB < 0 || t.SizeMB > MaxTmpfsMB {
			return Invalid("tmpfs", fmt.Sprintf("%s: size from 1 to %d MB (0: 64)", t.Target, MaxTmpfsMB))
		}
	}
	if len(r.Tmpfs) == 0 {
		r.Tmpfs = nil
	}
	if len(r.DNS) > MaxDNS {
		return Invalid("dns", fmt.Sprintf("at most %d name servers", MaxDNS))
	}
	for i, d := range r.DNS {
		a, err := netip.ParseAddr(strings.TrimSpace(d))
		if err != nil {
			return Invalid("dns", fmt.Sprintf("%q is not an address, like 1.1.1.1", d))
		}
		r.DNS[i] = a.String()
	}
	if len(r.DNS) == 0 {
		r.DNS = nil
	}
	if len(r.Hosts) > MaxHosts {
		return Invalid("hosts", fmt.Sprintf("at most %d", MaxHosts))
	}
	for name, addr := range r.Hosts {
		if !hostNameRe.MatchString(name) {
			return Invalid("hosts", fmt.Sprintf("%q is not a host name", name))
		}
		a, err := netip.ParseAddr(strings.TrimSpace(addr))
		if err != nil {
			return Invalid("hosts", fmt.Sprintf("%s: %q is not an address", name, addr))
		}
		r.Hosts[name] = a.String()
	}
	if len(r.Hosts) == 0 {
		r.Hosts = nil
	}
	return nil
}

func runtimeOrNil(r Runtime) *Runtime {
	if r.IsZero() {
		return nil
	}
	return &r
}
