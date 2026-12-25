package update

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"aead.dev/minisign"
)

// A client that knows a key installs only what that key signed, for the
// version asked, and does not offer the rest.
func TestReleasesAreSigned(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell script as the binary")
	}
	pub, priv, err := minisign.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	_, other, _ := minisign.GenerateKey(rand.Reader)
	asset := AssetName(runtime.GOOS, runtime.GOARCH)
	bin := func(v string) string { return "#!/bin/sh\necho capivaraflow " + v + "\n" }
	sums := func(v string) []byte {
		h := sha256.Sum256([]byte(bin(v)))
		return []byte(hex.EncodeToString(h[:]) + "  " + asset + "\n")
	}
	sigs := map[string][]byte{
		"v1.2.0": minisign.SignWithComments(priv, sums("v1.2.0"), SignedAs("v1.2.0"), "x"),
		"v1.2.1": minisign.SignWithComments(other, sums("v1.2.1"), SignedAs("v1.2.1"), "x"),
		"v1.2.2": minisign.SignWithComments(priv, sums("v1.2.2"), SignedAs("v1.2.0"), "x"),
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/releases") {
			fmt.Fprintf(w, `[{"tag_name":"v1.3.0","assets":[{"name":"SHA256SUMS"}]},{"tag_name":"v1.2.0","assets":[{"name":%q}]}]`, SignatureFile)
			return
		}
		part := strings.Split(r.URL.Path, "/")
		v, file := part[len(part)-2], part[len(part)-1]
		switch file {
		case "SHA256SUMS":
			_, _ = w.Write(sums(v))
		case SignatureFile:
			if sigs[v] == nil {
				http.NotFound(w, r)
				return
			}
			_, _ = w.Write(sigs[v])
		default:
			fmt.Fprint(w, bin(v))
		}
	}))
	defer srv.Close()
	c := &Client{Repository: "o/r", Key: pub.String(), API: srv.URL, Download: srv.URL}
	if r, err := c.Latest(context.Background()); err != nil || r.Version != "v1.2.0" {
		t.Errorf("latest: %+v %v", r, err)
	}
	target := filepath.Join(t.TempDir(), "capi")
	if err := os.WriteFile(target, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	for v, want := range map[string]string{"v1.2.1": "not from capivaraflow's key", "v1.2.2": "belongs to another release", "v1.3.0": "is not signed"} {
		if err := c.Install(context.Background(), v, target); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", v, err)
		}
	}
	if b, _ := os.ReadFile(target); string(b) != "old" {
		t.Fatal("the binary was replaced")
	}
	if err := c.Install(context.Background(), "v1.2.0", target); err != nil {
		t.Error(err)
	}
	c.Key = "not a key"
	if err := c.Install(context.Background(), "v1.2.0", target); err == nil {
		t.Error("a key that cannot be read was ignored")
	}
	if _, err := c.Latest(context.Background()); err == nil {
		t.Error("latest with a key that cannot be read")
	}
	if _, err := c.Releases(context.Background()); err == nil {
		t.Error("the list with a key that cannot be read")
	}
	srv.Close()
	c.Key = pub.String()
	if _, err := c.Latest(context.Background()); err == nil {
		t.Error("latest without the server")
	}
}

// The official repository's releases are checked with the key in the binary;
// another repository's only when it has one of its own.
func TestReleaseKey(t *testing.T) {
	if k, err := (&Client{}).key(); err != nil || k == nil {
		t.Errorf("the key in the binary: %v %v", k, err)
	}
	if k, err := (&Client{Repository: "o/r"}).key(); err != nil || k != nil {
		t.Errorf("another repository: %v %v", k, err)
	}
}

// The official repository asks for signatures however it is written, at the
// address it had before too; another one only with a key of its own.
func TestOfficialRepository(t *testing.T) {
	for repo, official := range map[string]bool{"": true, DefaultRepository: true, "CapiKit/Capivaraflow": true,
		earlierRepository: true, "ana/capivaraflow": false} {
		c := &Client{Repository: repo}
		k, err := c.key()
		if err != nil || (k != nil) != official {
			t.Errorf("%q: key %v, %v", repo, k != nil, err)
		}
		if want := map[bool]string{true: DefaultRepository, false: repo}[official]; c.repo() != want {
			t.Errorf("%q: goes to %q", repo, c.repo())
		}
	}
}
