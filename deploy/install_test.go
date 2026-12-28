package deploy

import (
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"aead.dev/minisign"

	"capivaraflow/internal/update"
)

func TestInstallerCarriesTheReleaseKey(t *testing.T) {
	script, err := os.ReadFile("install.sh")
	if err != nil {
		t.Fatal(err)
	}
	k, err := update.PublicKey("")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(script), "CAPIVARAFLOW_PUBLIC_KEY:-"+k.String()+"}") {
		t.Error("install.sh and internal/update/release.pub have different keys")
	}
}

// The installer takes a release only with its owner's signature for that
// version.
func TestInstallerChecksWhoSigned(t *testing.T) {
	if runtime.GOOS != "linux" || os.Getuid() == 0 {
		t.Skip("installs in a home folder, on Linux")
	}
	if out, _ := exec.Command("openssl", "pkeyutl", "-help").CombinedOutput(); !strings.Contains(string(out), "-rawin") {
		if os.Getenv("CI") != "" {
			t.Fatal("openssl 3 is needed")
		}
		t.Skip("no openssl 3")
	}
	newKey := func() (minisign.PublicKey, minisign.PrivateKey) {
		pub, priv, err := minisign.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		return pub, priv
	}
	pub, priv := newKey()
	_, stranger := newKey()
	binary := []byte("#!/bin/sh\necho v1.2.3\n")
	sums := []byte(fmt.Sprintf("%x  capi_linux_amd64\n%x  capi_linux_arm64\n", sha256.Sum256(binary), sha256.Sum256(binary)))
	sign := func(k minisign.PrivateKey, comment string) []byte {
		return minisign.SignWithComments(k, sums, comment, "")
	}
	good := sign(priv, "capivaraflow v1.2.3")
	for _, c := range []struct {
		name      string
		signature []byte
		sums      []byte
		args      []string
		want      string // "" installs
	}{
		{"signed", good, sums, []string{"--version", "v1.2.3"}, ""},
		{"signed, the latest", good, sums, nil, ""},
		{"not signed", nil, sums, nil, "is not signed"},
		{"not signed, on request", nil, sums, []string{"--skip-signature"}, ""},
		{"another key", sign(stranger, "capivaraflow v1.2.3"), sums, nil, "not from capivaraflow's key"},
		{"another version", sign(priv, "capivaraflow v1.2.2"), sums, []string{"--version", "v1.2.3"}, "another release"},
		{"another kind of file", sign(priv, "capivaraflow modules 3"), sums, nil, "not from capivaraflow's key"},
		{"a comment that was changed", []byte(strings.Replace(string(good), "v1.2.3", "v1.2.4", 1)), sums, nil, "not from capivaraflow's key"},
		{"other sums", good, append([]byte("\n"), sums...), nil, "not from capivaraflow's key"},
		{"not a signature", []byte("hello\n"), sums, nil, "not from capivaraflow's key"},
	} {
		t.Run(c.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var b []byte
				switch file := filepath.Base(r.URL.Path); {
				case file == "SHA256SUMS":
					b = c.sums
				case file == "SHA256SUMS.minisig":
					b = c.signature
				case strings.HasPrefix(file, "capi_linux_"):
					b = binary
				}
				if b == nil {
					http.NotFound(w, r)
					return
				}
				_, _ = w.Write(b)
			}))
			defer srv.Close()
			home := t.TempDir()
			// From standard input, as "curl | sh" gives it.
			script, err := os.Open("install.sh")
			if err != nil {
				t.Fatal(err)
			}
			defer script.Close()
			cmd := exec.Command("sh", append([]string{"-s", "--"}, c.args...)...)
			cmd.Dir, cmd.Stdin = home, script
			cmd.Env = append(os.Environ(), "HOME="+home, "TMPDIR="+t.TempDir(), "CAPIVARAFLOW_DOWNLOAD_URL="+srv.URL, "CAPIVARAFLOW_PUBLIC_KEY="+pub.String())
			out, err := cmd.CombinedOutput()
			_, missing := os.Stat(filepath.Join(home, ".capivaraflow/bin/capi"))
			if c.want == "" && (err != nil || missing != nil) || c.want != "" && (err == nil || missing == nil || !strings.Contains(string(out), c.want)) {
				t.Errorf("want %q: %v, %v\n%s", c.want, err, missing, out)
			}
		})
	}
}

// On a system that keeps a list of the programs that may run containers, an
// installation for one person says how to put capi on it.
func TestInstallerSaysHowToAllowContainers(t *testing.T) {
	if runtime.GOOS != "linux" || os.Getuid() == 0 {
		t.Skip("installs in a home folder, on Linux")
	}
	dir := t.TempDir()
	files := map[string]string{"capi-new": "#!/bin/sh\necho v1.2.3\n", "listed": "1\n", "open": "0\n"}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for list, want := range map[string]bool{"listed": true, "open": false, "none": false} {
		home := t.TempDir()
		cmd := exec.Command("sh", "install.sh", "--binary", filepath.Join(dir, "capi-new"))
		cmd.Env = append(os.Environ(), "HOME="+home, "CAPIVARAFLOW_USERNS="+filepath.Join(dir, list))
		out, err := cmd.CombinedOutput()
		if said := strings.Contains(string(out), "sudo "+home+"/.capivaraflow/bin/capi local allow-containers"); err != nil || said != want {
			t.Errorf("%s: said %v, %v\n%s", list, said, err, out)
		}
	}
}
