package oci

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/go-containerregistry/pkg/v1/types"
)

// fakeRegistry serves one image; with user set, only to that login.
type fakeRegistry struct {
	srv       *httptest.Server
	user      string
	manifests atomic.Int32 // manifest requests answered
	layers    atomic.Int32 // layer downloads
}

func digestOf(b []byte) string {
	sum := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func newFakeRegistry(t *testing.T, user, content string) *fakeRegistry {
	t.Helper()
	plain := layer(t, entry{name: "hello.txt", body: content}).Bytes()
	var gz bytes.Buffer
	zw := gzip.NewWriter(&gz)
	zw.Write(plain)
	zw.Close()
	cfg, _ := json.Marshal(map[string]any{"architecture": runtimeArch(), "os": "linux",
		"rootfs": map[string]any{"type": "layers", "diff_ids": []string{digestOf(plain)}}})
	man, _ := json.Marshal(Manifest{SchemaVersion: 2, MediaType: string(types.OCIManifestSchema1),
		Config: Descriptor{MediaType: "application/vnd.oci.image.config.v1+json", Digest: digestOf(cfg), Size: int64(len(cfg))},
		Layers: []Descriptor{{MediaType: "application/vnd.oci.image.layer.v1.tar+gzip", Digest: digestOf(gz.Bytes()), Size: int64(gz.Len())}}})
	f := &fakeRegistry{user: user}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if f.user != "" {
			if u, p, ok := r.BasicAuth(); !ok || u != f.user || p != "right" {
				w.Header().Set("WWW-Authenticate", `Basic realm="r"`)
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
		}
		switch {
		case r.URL.Path == "/v2/":
		case strings.Contains(r.URL.Path, "/manifests/"):
			f.manifests.Add(1)
			w.Header().Set("Content-Type", string(types.OCIManifestSchema1))
			w.Write(man)
		case strings.HasSuffix(r.URL.Path, digestOf(cfg)):
			w.Write(cfg)
		case strings.HasSuffix(r.URL.Path, digestOf(gz.Bytes())):
			f.layers.Add(1)
			w.Write(gz.Bytes())
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeRegistry) image() string {
	return strings.TrimPrefix(f.srv.URL, "http://") + "/team/app:1"
}

func TestPrivateImageStaysWithWhoMayPullIt(t *testing.T) {
	ctx := context.Background()
	s, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	reg := newFakeRegistry(t, "ana", "secret")
	name := reg.image()
	login := func(ws string) Auth { return Auth{Username: "ana", Password: "right", Scope: ws} }

	img, err := s.Ensure(ctx, name, login("ws-a"), false, nil)
	if err != nil {
		t.Fatal(err)
	}
	// The same workspace uses it again without asking the registry.
	asked := reg.manifests.Load()
	if _, err := s.Ensure(ctx, name, Auth{Scope: "ws-a"}, false, nil); err != nil {
		t.Fatalf("the workspace that pulled it: %v", err)
	}
	if reg.manifests.Load() != asked {
		t.Error("asked the registry again for a workspace it already allowed")
	}
	// Another workspace without a login, by name or by id, and the server
	// itself (no scope) are sent to the registry, which refuses.
	for _, a := range []Auth{{Scope: "ws-b"}, {}, {Username: "ana", Password: "wrong", Scope: "ws-b"}} {
		if _, err := s.Ensure(ctx, name, a, false, nil); !errors.Is(err, ErrUnauthorized) {
			t.Errorf("%+v got the image: %v", a.Scope, err)
		}
	}
	if _, err := s.Ensure(ctx, img.ID, Auth{Scope: "ws-b"}, false, nil); !errors.Is(err, ErrNotYours) {
		t.Errorf("by id: %v", err)
	}
	if s.Allowed(name, "ws-b") || s.Allowed("sha256:"+img.ID, "ws-b") || !s.Allowed(name, "ws-a") {
		t.Error("Allowed disagrees")
	}
	// With a login the registry accepts, it is allowed and nothing is
	// downloaded again.
	if _, err := s.Ensure(ctx, name, login("ws-b"), false, nil); err != nil {
		t.Fatalf("ws-b with a login: %v", err)
	}
	if n := reg.layers.Load(); n != 1 {
		t.Errorf("the layer was downloaded %d times", n)
	}
	if !s.Allowed(name, "ws-b") || !s.Allowed(img.ID, "ws-b") {
		t.Error("ws-b is not remembered")
	}
	// Removing the name forgets who had it.
	if _, err := s.Remove(name, nil); err != nil {
		t.Fatal(err)
	}
	if a, _ := s.accessOf(mustRef(t, name)); a != nil {
		t.Errorf("record kept after removal: %+v", a)
	}
}

func mustRef(t *testing.T, name string) string {
	t.Helper()
	r, err := ParseReference(name)
	if err != nil {
		t.Fatal(err)
	}
	return r.String()
}

func TestPublicImageIsEveryones(t *testing.T) {
	ctx := context.Background()
	s, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	reg := newFakeRegistry(t, "", "open")
	name := reg.image()
	// Pulled with a login the registry did not need: still unknown to others,
	// who ask once (no download) and make it public.
	if _, err := s.Ensure(ctx, name, Auth{Username: "x", Password: "y", Scope: "ws-a"}, false, nil); err != nil {
		t.Fatal(err)
	}
	if s.Allowed(name, "ws-b") {
		t.Error("a pull with a login made the image public")
	}
	if _, err := s.Ensure(ctx, name, Auth{Scope: "ws-b"}, false, nil); err != nil {
		t.Fatal(err)
	}
	asked := reg.manifests.Load()
	for _, scope := range []string{"ws-a", "ws-b", "ws-c", ""} {
		if _, err := s.Ensure(ctx, name, Auth{Scope: scope}, false, nil); err != nil {
			t.Errorf("%q: %v", scope, err)
		}
	}
	if reg.manifests.Load() != asked || reg.layers.Load() != 1 {
		t.Errorf("public image asked again (%d manifests, %d layers)", reg.manifests.Load()-asked, reg.layers.Load())
	}
}

func TestBuiltImageBelongsToItsWorkspace(t *testing.T) {
	ctx := context.Background()
	s, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	img, err := s.Commit("local/tools:latest", "ws-a", ImageConfig{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Ensure(ctx, "local/tools:latest", Auth{Scope: "ws-a"}, false, nil); err != nil {
		t.Fatalf("its own workspace: %v", err)
	}
	for _, name := range []string{"local/tools", img.ID} {
		if _, err := s.Ensure(ctx, name, Auth{Scope: "ws-b"}, false, nil); !errors.Is(err, ErrNotYours) {
			t.Errorf("%s for another workspace: %v", name, err)
		}
	}
	// Nobody replaces it with a pull, and another workspace cannot build over it.
	if _, err := s.Ensure(ctx, "local/tools", Auth{Scope: "ws-b"}, true, nil); !errors.Is(err, ErrNotYours) {
		t.Errorf("pull over it: %v", err)
	}
	if err := s.CanTag("local/tools", "ws-b"); !errors.Is(err, ErrNotYours) {
		t.Errorf("CanTag for another workspace: %v", err)
	}
	if err := s.CanTag("local/tools", "ws-a"); err != nil {
		t.Errorf("CanTag for its own: %v", err)
	}
	// Built without a scope (the server's own): open to everyone.
	if _, err := s.Commit("local/base:latest", "", ImageConfig{}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Ensure(ctx, "local/base", Auth{Scope: "ws-b"}, false, nil); err != nil {
		t.Errorf("unscoped build: %v", err)
	}
}
