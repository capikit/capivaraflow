package oci

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"

	"github.com/google/go-containerregistry/pkg/v1/types"
)

// registryOf answers GET /v2/ and what the paths' ends say.
func registryOf(t *testing.T, answers map[string]http.HandlerFunc) (*client, string) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for end, h := range answers {
			if strings.HasSuffix(r.URL.Path, end) {
				h(w, r)
				return
			}
		}
		if r.URL.Path != "/v2/" {
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	c, err := newClient(Reference{Registry: strings.TrimPrefix(srv.URL, "http://"), Repository: "team/app", Tag: "1"}, Auth{Username: "ana", Password: "right"})
	if err != nil {
		t.Fatal(err)
	}
	return c, srv.URL
}

func answer(kind types.MediaType, body any) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", string(kind))
		raw, ok := body.([]byte)
		if !ok {
			raw, _ = json.Marshal(body)
		}
		_, _ = w.Write(raw)
	}
}

// An index leads to this machine's image, and a registry with a token
// service gives the login to it alone.
func TestRegistryTokenAndIndex(t *testing.T) {
	config := []byte(`{"os":"linux"}`)
	man, _ := json.Marshal(Manifest{SchemaVersion: 2, Config: Descriptor{Digest: digestOf(config), Size: int64(len(config))}})
	index := Manifest{SchemaVersion: 2, Manifests: []Descriptor{
		{Digest: digestOf([]byte("other")), Platform: &Platform{OS: "linux", Architecture: "s390x"}},
		{Digest: digestOf(man), Size: int64(len(man)), Platform: &Platform{OS: "linux", Architecture: runtime.GOARCH}}}}
	var url string
	withToken := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer t0" {
				w.Header().Set("WWW-Authenticate", `Bearer realm="`+url+`/token",service="s"`)
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			h(w, r)
		}
	}
	c, u := registryOf(t, map[string]http.HandlerFunc{
		"/v2/": withToken(func(http.ResponseWriter, *http.Request) {}),
		"/token": func(w http.ResponseWriter, r *http.Request) {
			if user, pass, _ := r.BasicAuth(); user != "ana" || pass != "right" || !strings.Contains(r.URL.Query().Get("scope"), "team/app:pull") {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			_, _ = io.WriteString(w, `{"token":"t0"}`)
		},
		"/manifests/1":                withToken(answer(types.OCIImageIndex, index)),
		"/manifests/" + digestOf(man): withToken(answer(types.OCIManifestSchema1, man)),
		"/blobs/" + digestOf(config):  withToken(answer(types.OCIConfigJSON, config)),
	})
	url = u
	m, err := c.manifest(context.Background())
	if err != nil || m.Config.Digest != digestOf(config) {
		t.Fatalf("%+v %v", m, err)
	}
	rc, err := c.blob(context.Background(), m.Config.Digest)
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()
	if got, err := io.ReadAll(rc); err != nil || string(got) != string(config) {
		t.Errorf("%q %v", got, err)
	}
	c.ref.Digest = digestOf(man)
	if m, err := c.manifest(context.Background()); err != nil || len(m.Manifests) != 0 {
		t.Errorf("by digest: %+v %v", m, err)
	}
}

// What a registry gets wrong is said in words, and nothing it names is
// trusted.
func TestRegistryAnswersThatAreRefused(t *testing.T) {
	good := digestOf([]byte("x"))
	mine := &Platform{OS: "linux", Architecture: runtime.GOARCH}
	index := func(d ...Descriptor) http.HandlerFunc {
		return answer(types.OCIImageIndex, Manifest{SchemaVersion: 2, Manifests: d})
	}
	for want, h := range map[string]http.HandlerFunc{
		"not found":    func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNotFound) },
		"418":          func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) },
		"bad manifest": answer(types.OCIManifestSchema1, []byte("{")),
		"a bad digest": answer(types.OCIManifestSchema1, Manifest{Config: Descriptor{Digest: good}, Layers: []Descriptor{{Digest: "sha256:12"}}}),
		"no image for": index(Descriptor{Digest: good, Platform: &Platform{OS: "plan9"}}),
		"names a bad":  index(Descriptor{Digest: "../../x", Platform: mine}),
		"too large":    answer(types.OCIManifestSchema1, make([]byte, 5<<20)),
	} {
		c, _ := registryOf(t, map[string]http.HandlerFunc{"/manifests/1": h})
		if _, err := c.manifest(context.Background()); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v, want %q", err, want)
		}
	}
	nested, _ := json.Marshal(Manifest{SchemaVersion: 2, Manifests: []Descriptor{{Digest: good, Platform: mine}}})
	c, _ := registryOf(t, map[string]http.HandlerFunc{
		"/manifests/1":                   index(Descriptor{Digest: digestOf(nested), Platform: mine}),
		"/manifests/" + digestOf(nested): answer(types.OCIImageIndex, nested),
		"/blobs/" + good:                 answer(types.OCILayer, []byte("something else")),
	})
	if _, err := c.manifest(context.Background()); err == nil || !strings.Contains(err.Error(), "nested") {
		t.Errorf("an index in an index: %v", err)
	}
	rc, err := c.blob(context.Background(), good)
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()
	if _, err := io.ReadAll(rc); err == nil {
		t.Error("a blob with other bytes was read to its end")
	}
	if _, err := c.blob(context.Background(), digestOf([]byte("gone"))); err == nil {
		t.Error("a missing blob")
	}
	if _, err := newClient(Reference{Registry: "bad host", Repository: "a"}, Auth{}); err == nil {
		t.Error("a registry with a space")
	}
}

// Only a registry on this machine may answer without HTTPS.
func TestRegistryWithoutHTTPS(t *testing.T) {
	for host, want := range map[string]bool{"localhost:5000": true, "localhost": true, "127.0.0.1:80": true, "[::1]:5000": true,
		"localhost.example.com": false, "127.0.0.1.example.com": false, "192.0.2.4:5000": false, "ghcr.io": false} {
		if local(host) != want {
			t.Errorf("local(%q) is %v", host, !want)
		}
	}
	asked := false
	e := guarded{next: roundTrip(func(*http.Request) (*http.Response, error) { asked = true; return nil, errors.New("sent") })}
	req, _ := http.NewRequest(http.MethodGet, "http://registry.example.com/v2/", nil)
	if _, err := e.RoundTrip(req); asked || err == nil {
		t.Errorf("sent in the clear: %v", err)
	}
	req.URL.Scheme = "https"
	if _, err := e.RoundTrip(req); !asked || err == nil {
		t.Error("HTTPS did not go through")
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
