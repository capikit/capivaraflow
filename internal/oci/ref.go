// Package oci pulls container images from OCI/Docker registries and keeps
// them as unpacked root filesystems for the built-in container runtime. It
// uses only the standard library, so capivaraflow needs no Docker to run images.
package oci

import (
	"fmt"
	"strings"
)

// Reference is a parsed image name such as "python:3.13-alpine" or
// "ghcr.io/org/app@sha256:…".
type Reference struct {
	Registry   string // e.g. registry-1.docker.io
	Repository string // e.g. library/python
	Tag        string
	Digest     string
}

const dockerHub = "registry-1.docker.io"

// ParseReference applies Docker's defaults: Docker Hub, the library/
// namespace for single names, and the "latest" tag.
func ParseReference(s string) (Reference, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return Reference{}, fmt.Errorf("empty image name")
	}
	var r Reference
	if i := strings.Index(s, "@"); i >= 0 {
		r.Digest = s[i+1:]
		s = s[:i]
		if !strings.HasPrefix(r.Digest, "sha256:") || len(r.Digest) != 71 {
			return Reference{}, fmt.Errorf("image %q: only sha256 digests are supported", s)
		}
	}
	if i := strings.LastIndex(s, ":"); i >= 0 && !strings.Contains(s[i:], "/") {
		r.Tag = s[i+1:]
		s = s[:i]
	}
	parts := strings.SplitN(s, "/", 2)
	if len(parts) == 2 && (strings.ContainsAny(parts[0], ".:") || parts[0] == "localhost") {
		r.Registry, r.Repository = parts[0], parts[1]
	} else {
		r.Registry, r.Repository = dockerHub, s
	}
	if r.Registry == "docker.io" || r.Registry == "index.docker.io" {
		r.Registry = dockerHub
	}
	if r.Registry == dockerHub && !strings.Contains(r.Repository, "/") {
		r.Repository = "library/" + r.Repository
	}
	if r.Repository == "" || strings.ToLower(r.Repository) != r.Repository {
		return Reference{}, fmt.Errorf("invalid image name %q", s)
	}
	if r.Tag == "" && r.Digest == "" {
		r.Tag = "latest"
	}
	return r, nil
}

// String gives the canonical full name.
func (r Reference) String() string {
	s := r.Registry + "/" + r.Repository
	if r.Tag != "" {
		s += ":" + r.Tag
	}
	if r.Digest != "" {
		s += "@" + r.Digest
	}
	return s
}

// Short is how people write it (no default registry or library/).
func (r Reference) Short() string {
	s := r.Repository
	if r.Registry != dockerHub {
		s = r.Registry + "/" + s
	} else {
		s = strings.TrimPrefix(s, "library/")
	}
	if r.Tag != "" {
		s += ":" + r.Tag
	}
	if r.Digest != "" {
		s += "@" + r.Digest
	}
	return s
}

func (r Reference) ref() string {
	if r.Digest != "" {
		return r.Digest
	}
	return r.Tag
}

// RegistryHost gives the registry an image comes from, in the form
// NormalizeRegistry gives (Docker Hub is registry-1.docker.io), or "" for
// a name that does not parse.
func RegistryHost(image string) string {
	r, err := ParseReference(image)
	if err != nil {
		return ""
	}
	return NormalizeRegistry(r.Registry)
}

// NormalizeRegistry turns a registry address as people write it in a login
// ("ghcr.io", "https://index.docker.io/v1/", "" for Docker Hub) into one
// host name, so a login and an image name compare equal. The port is kept
// (localhost:5000 is not localhost), except the default HTTPS one.
func NormalizeRegistry(server string) string {
	s := strings.ToLower(strings.TrimSpace(server))
	if i := strings.Index(s, "://"); i >= 0 {
		s = s[i+3:]
	}
	if i := strings.IndexByte(s, '/'); i >= 0 {
		s = s[:i]
	}
	s = strings.TrimSuffix(s, ":443")
	switch s {
	case "", "docker.io", "index.docker.io", dockerHub, "registry.hub.docker.com":
		return dockerHub
	}
	return s
}

// SameRegistry reports whether a login for server applies to image.
func SameRegistry(server, image string) bool {
	host := RegistryHost(image)
	return host != "" && NormalizeRegistry(server) == host
}
