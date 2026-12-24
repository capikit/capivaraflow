package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestCompare(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"v1.0.0", "v1.0.0", 0}, {"v1.0.1", "v1.0.0", 1}, {"1.2.0", "v1.10.0", -1},
		{"v2.0.0-rc.1", "v2.0.0", -1}, {"v2.0.0", "v2.0.0-rc.1", 1}, {"abc123-dirty", "v0.0.1", -1},
		// builds made between releases, as git describes them
		{"v0.1.0-7-g211d978", "v0.1.0", 1}, {"v0.1.0", "v0.1.0-7-g211d978", -1},
		{"v0.1.0-7-g211d978-dirty", "v0.1.0", 1}, {"v0.1.0-7-g211d978", "v0.1.1", -1},
		{"v0.1.0-7-g211d978", "v0.1.0-9-gabcdef0", -1}, {"v2.0.0-rc.1-3-gabc1234", "v2.0.0-rc.1", 1},
		{"v2.0.0-rc.1-3-gabc1234", "v2.0.0", -1},
	}
	for _, c := range cases {
		if got := Compare(c.a, c.b); got != c.want {
			t.Errorf("Compare(%s, %s) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
	for _, v := range []string{"v1", "latest", "v1.0.0; rm -rf /", "../v1.0.0"} {
		if Valid(v) {
			t.Errorf("%q accepted", v)
		}
	}
}

// fakeRelease serves a release whose binary is a shell script printing its version.
func fakeRelease(t *testing.T, version string, tamper bool) *httptest.Server {
	t.Helper()
	bin := fmt.Sprintf("#!/bin/sh\necho capivaraflow %s\n", version)
	sum := sha256.Sum256([]byte(bin))
	asset := AssetName(runtime.GOOS, runtime.GOARCH)
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/o/r/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"tag_name":%q,"name":"Release","body":"notes","html_url":"https://example.test/r"}`, version)
	})
	mux.HandleFunc("/o/r/releases/download/"+version+"/SHA256SUMS", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "%s  %s\n", hex.EncodeToString(sum[:]), asset)
	})
	mux.HandleFunc("/o/r/releases/download/"+version+"/"+asset, func(w http.ResponseWriter, r *http.Request) {
		if tamper {
			bin += "# changed\n"
		}
		fmt.Fprint(w, bin)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestInstallAndRequest(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell script as the binary")
	}
	srv := fakeRelease(t, "v1.2.0", false)
	c := &Client{Repository: "o/r", API: srv.URL, Download: srv.URL}
	dir := t.TempDir()
	target := filepath.Join(dir, "capivaraflow")
	if err := os.WriteFile(target, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	k := &Checker{Client: c, Current: "v1.1.0", RequestFile: filepath.Join(dir, "update", "request")}
	st := k.Status(context.Background(), true)
	if !st.Available || st.Latest.Version != "v1.2.0" || !st.CanApply {
		t.Fatalf("status: %+v", st)
	}
	if err := k.Request("v1.0.0"); err == nil {
		t.Fatal("an older version was requested")
	}
	if err := k.Request("v1.2.0"); err != nil {
		t.Fatal(err)
	}
	if st := k.Status(context.Background(), false); st.Pending != "v1.2.0" {
		t.Fatalf("pending: %+v", st)
	}
	got, err := ApplyRequest(context.Background(), c, k.RequestFile, "v1.1.0", target)
	if err != nil || got != "v1.2.0" {
		t.Fatalf("apply: %q %v", got, err)
	}
	if b, _ := os.ReadFile(target); !strings.Contains(string(b), "v1.2.0") {
		t.Fatalf("binary not replaced: %q", b)
	}
	if _, err := os.Stat(k.RequestFile); !os.IsNotExist(err) {
		t.Fatal("request file left behind")
	}
	// Nothing requested: nothing to do.
	if got, err := ApplyRequest(context.Background(), c, k.RequestFile, "v1.2.0", target); got != "" || err != nil {
		t.Fatalf("empty request: %q %v", got, err)
	}
}

func TestApplyRequestRefuses(t *testing.T) {
	dir := t.TempDir()
	req := filepath.Join(dir, "request")
	c := &Client{Repository: "o/r", API: "http://127.0.0.1:1", Download: "http://127.0.0.1:1"}
	for _, body := range []string{"v1.0.0", "not-a-version", strings.Repeat("v", 200)} {
		os.WriteFile(req, []byte(body), 0o640)
		if _, err := ApplyRequest(context.Background(), c, req, "v1.1.0", filepath.Join(dir, "bin")); err == nil {
			t.Errorf("%q accepted", body[:min(len(body), 20)])
		}
	}
	secret := filepath.Join(dir, "secret")
	os.WriteFile(secret, []byte("v9.9.9"), 0o600)
	os.Symlink(secret, req)
	if _, err := ApplyRequest(context.Background(), c, req, "v1.1.0", filepath.Join(dir, "bin")); err == nil {
		t.Error("a symlinked request was followed")
	}
}

func TestInstallRejectsTamperedBinary(t *testing.T) {
	srv := fakeRelease(t, "v1.2.0", true)
	c := &Client{Repository: "o/r", API: srv.URL, Download: srv.URL}
	target := filepath.Join(t.TempDir(), "capivaraflow")
	os.WriteFile(target, []byte("old"), 0o755)
	var steps []string
	c.Progress = func(s Step) {
		if len(steps) == 0 || steps[len(steps)-1] != s.Name {
			steps = append(steps, s.Name)
		}
	}
	defer func() {
		if got := strings.Join(steps, " "); got != "checksums download verify" {
			t.Errorf("steps reported: %s", got)
		}
	}()
	if err := c.Install(context.Background(), "v1.2.0", target); err == nil || !strings.Contains(err.Error(), "checksum") {
		t.Fatalf("tampered binary: %v", err)
	}
	if b, _ := os.ReadFile(target); string(b) != "old" {
		t.Fatal("target changed")
	}
}

func TestAssetNameIsCapi(t *testing.T) {
	if got := AssetName("linux", "amd64"); got != "capi_linux_amd64" {
		t.Fatalf("asset: %s", got)
	}
}

// The copy comes first: without it nothing is asked for.
func TestRequestWithBackup(t *testing.T) {
	ctx := context.Background()
	k := &Checker{Client: &Client{}, Current: "v1.1.0", RequestFile: filepath.Join(t.TempDir(), "update", "request")}
	calls := 0
	bad := func(context.Context) (string, error) { calls++; return "", errors.New("disk full") }
	if name, err := k.RequestWithBackup(ctx, "v1.2.0", bad); err == nil || name != "" || !strings.Contains(err.Error(), "disk full") || !strings.Contains(err.Error(), "nothing was installed") {
		t.Errorf("a failed backup: %q %v", name, err)
	}
	if _, err := os.Stat(k.RequestFile); !os.IsNotExist(err) {
		t.Error("the version was asked for without a backup")
	}
	if _, err := k.RequestWithBackup(ctx, "v1.0.0", bad); err == nil || calls != 1 {
		t.Errorf("a version that cannot be installed made a backup: %v, %d", err, calls)
	}
	good := func(context.Context) (string, error) {
		if _, err := os.Stat(k.RequestFile); err == nil {
			t.Error("the request came before the backup")
		}
		return "b.tar.gz", nil
	}
	if name, err := k.RequestWithBackup(ctx, "v1.2.0", good); err != nil || name != "b.tar.gz" {
		t.Errorf("%q %v", name, err)
	}
	if b, _ := os.ReadFile(k.RequestFile); strings.TrimSpace(string(b)) != "v1.2.0" {
		t.Errorf("request: %q", b)
	}
}
