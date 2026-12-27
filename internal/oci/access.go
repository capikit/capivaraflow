package oci

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Who may use an image that is already on the server. The store is shared
// by every workspace, so a name that is present says nothing about who may
// run it: an image one workspace pulled with its registry login, or built,
// would otherwise run for any workspace that guesses its name. The kubelet
// has the same problem and solves it by remembering which credentials
// pulled each image; here the store remembers, per name, which scopes
// (workspaces) proved they may have it.

// ErrNotYours means the image was built by another workspace.
var ErrNotYours = errors.New("the image belongs to another workspace")

// access is what the store knows about one image name.
type access struct {
	// Public: the registry gave the image without a login.
	Public bool `json:"public,omitempty"`
	// Local: built on this server; no registry can vouch for anyone else.
	Local bool `json:"local,omitempty"`
	// Scopes pulled it with a login the registry accepted, or built it.
	Scopes []string `json:"scopes,omitempty"`
}

// allows tells whether scope may use the name without asking the registry.
// A name with no record (imported, or stored before records were kept) is
// open to everyone.
func (a *access) allows(scope string) bool {
	return a == nil || a.Public || (scope != "" && slices.Contains(a.Scopes, scope))
}

func (s *Store) accessLocked() (map[string]*access, error) {
	raw, err := os.ReadFile(filepath.Join(s.root, "access.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]*access{}, nil
	}
	if err != nil {
		return nil, err
	}
	m := map[string]*access{}
	return m, json.Unmarshal(raw, &m)
}

func (s *Store) writeAccess(m map[string]*access) error {
	raw, _ := json.MarshalIndent(m, "", "  ")
	tmp := filepath.Join(s.root, "access.json.tmp")
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(s.root, "access.json"))
}

// accessOf returns the record of a name (nil: none).
func (s *Store) accessOf(ref string) (*access, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.accessLocked()
	if err != nil {
		return nil, err
	}
	return m[ref], nil
}

// pulled records a pull the registry allowed. Without a login the image is
// public. With one, the scope may use it; and when the name now points at
// another image, whoever had the old one has to ask the registry again.
func (s *Store) pulled(ref string, auth Auth, before, after string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.accessLocked()
	if err != nil {
		return err
	}
	a := m[ref]
	if a == nil {
		a = &access{}
		m[ref] = a
	}
	a.Local = false
	if auth.Anonymous() {
		a.Public = true
	} else {
		if before != "" && before != after {
			a.Public, a.Scopes = false, nil
		}
		if auth.Scope != "" && !slices.Contains(a.Scopes, auth.Scope) {
			a.Scopes = append(a.Scopes, auth.Scope)
		}
	}
	return s.writeAccess(m)
}

// built records that the scopes built the name; with no scope (the command
// line on the server) the image is open to everyone.
func (s *Store) built(ref string, scopes ...string) error {
	scopes = slices.DeleteFunc(slices.Clone(scopes), func(scope string) bool { return scope == "" })
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.accessLocked()
	if err != nil {
		return err
	}
	if len(scopes) == 0 {
		delete(m, ref)
	} else {
		m[ref] = &access{Local: true, Scopes: scopes}
	}
	return s.writeAccess(m)
}

// forget drops the records of names that no longer exist.
func (s *Store) forgetLocked(refs map[string]string) error {
	m, err := s.accessLocked()
	if err != nil {
		return err
	}
	changed := false
	for k := range m {
		if _, ok := refs[k]; !ok {
			delete(m, k)
			changed = true
		}
	}
	if !changed {
		return nil
	}
	return s.writeAccess(m)
}

// CanTag tells whether scope may give an image it builds this name: not
// when another workspace built the image that has it now.
func (s *Store) CanTag(name, scope string) error {
	ref, err := ParseReference(name)
	if err != nil {
		return err
	}
	a, err := s.accessOf(ref.String())
	if err != nil {
		return err
	}
	if a != nil && a.Local && !a.allows(scope) {
		return fmt.Errorf("image %s: %w", ref.Short(), ErrNotYours)
	}
	return nil
}

// Allowed tells whether scope may use a local image without asking a
// registry: by name, the name's record decides; by id, any of the image's
// names (an image with no name left is open). It is what lists show.
func (s *Store) Allowed(name, scope string) bool {
	ok, _ := s.allowed(name, scope)
	return ok
}

// allowed also reports whether the name was built here (no registry to ask).
func (s *Store) allowed(name, scope string) (ok, local bool) {
	if id := strings.TrimPrefix(name, "sha256:"); len(id) == 64 {
		img, err := s.load(id)
		if err != nil {
			return true, false // not here: nothing to protect
		}
		if len(img.Refs) == 0 {
			return true, false
		}
		for _, r := range img.Refs { // short names, as shown
			ref, err := ParseReference(r)
			if err != nil {
				continue
			}
			if a, err := s.accessOf(ref.String()); err == nil && a.allows(scope) {
				return true, false
			}
		}
		return false, true // an id cannot be checked with a registry
	}
	ref, err := ParseReference(name)
	if err != nil {
		return true, false // the pull reports the bad name
	}
	a, err := s.accessOf(ref.String())
	if err != nil {
		return false, true
	}
	return a.allows(scope), a != nil && a.Local
}

// Tag gives the image src another name, dst, for scope: only an image
// scope may use, and never a name another workspace built. The new name is
// scope's, like an image it built.
func (s *Store) Tag(src, dst, scope string) error {
	if !s.Allowed(src, scope) {
		return fmt.Errorf("image %s: %w", src, ErrNotYours)
	}
	img, err := s.Get(src)
	if err != nil {
		return err
	}
	ref, err := ParseReference(dst)
	if err != nil {
		return err
	}
	if err := s.CanTag(dst, scope); err != nil {
		return err
	}
	if err := s.nameFree(ref, scope); err != nil {
		return err
	}
	if err := s.tag(ref, img.ID); err != nil {
		return err
	}
	return s.built(ref.String(), scope)
}

// ErrNameInUse means a new name given by Tag already belongs to an image
// someone else may rely on.
var ErrNameInUse = errors.New("is in use on this server; pick another name")

// nameFree tells whether scope may write the name ref with Tag: only a name
// that is not stored and has no record, or one scope alone built. Tag makes
// the name scope's (Local), so taking a name pulled from a registry, or one
// another workspace may use, would lock everybody else out of it. The server
// itself (no scope) may name anything.
func (s *Store) nameFree(ref Reference, scope string) error {
	if scope == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	refs, err := s.refsLocked()
	if err != nil {
		return err
	}
	m, err := s.accessLocked()
	if err != nil {
		return err
	}
	key := ref.String()
	a := m[key]
	_, stored := refs[key]
	if a == nil && !stored {
		return nil
	}
	if a != nil && a.Local && !a.Public && len(a.Scopes) == 1 && a.Scopes[0] == scope {
		return nil
	}
	return fmt.Errorf("image name %s %w", ref.Short(), ErrNameInUse)
}
