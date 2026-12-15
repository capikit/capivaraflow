package native

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// localModule runs a module's program in a local shell, with dir first in
// PATH so tests can stand in for the host's tools.
func localModule(t *testing.T, bin string, vars map[string]string, check bool, body string) (bool, string, string) {
	t.Helper()
	cmd := exec.CommandContext(context.Background(), "sh", "-s")
	cmd.Stdin = strings.NewReader(moduleScript(vars, check, body))
	cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"))
	var so, se bytes.Buffer
	cmd.Stdout, cmd.Stderr = &so, &se
	exit := 0
	if err := cmd.Run(); err != nil {
		exit = cmd.ProcessState.ExitCode()
	}
	changed, action, detail, _, err := moduleResult(so.String(), se.String(), exit)
	if err != nil {
		t.Fatalf("module failed: %v", err)
	}
	return changed, action, detail
}

func stub(t *testing.T, dir, name, script string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestSSHFileModule(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "sub", "app.conf")
	body := sshFileModule().body
	vars := func(content, mode string) map[string]string {
		return map[string]string{"P": p, "STATE": "file", "B64": b64(content), "WANT": sum(content), "MODE": mode, "OWNER": "", "GRP": ""}
	}
	// A check run reports and writes nothing.
	if ch, act, _ := localModule(t, dir, vars("a=1\n", "600"), true, body); !ch || act != "created" {
		t.Fatalf("check: %v %s", ch, act)
	}
	if _, err := os.Stat(p); err == nil {
		t.Fatal("check run wrote the file")
	}
	if ch, act, _ := localModule(t, dir, vars("a=1\n", "600"), false, body); !ch || act != "created" {
		t.Fatalf("create: %v %s", ch, act)
	}
	got, _ := os.ReadFile(p)
	st, _ := os.Stat(p)
	if string(got) != "a=1\n" || st.Mode().Perm() != 0o600 {
		t.Fatalf("content %q mode %v", got, st.Mode().Perm())
	}
	if ch, act, _ := localModule(t, dir, vars("a=1\n", "600"), false, body); ch || act != "unchanged" {
		t.Fatalf("second run changed: %v %s", ch, act)
	}
	if ch, act, det := localModule(t, dir, vars("a=2 'q' $x\n", "640"), false, body); !ch || act != "updated" || !strings.Contains(det, "content") || !strings.Contains(det, "permissions") {
		t.Fatalf("update: %v %s %q", ch, act, det)
	}
	got, _ = os.ReadFile(p)
	if string(got) != "a=2 'q' $x\n" {
		t.Fatalf("content %q", got)
	}
	v := vars("", "")
	v["STATE"] = "absent"
	if ch, act, _ := localModule(t, dir, v, false, body); !ch || act != "removed" {
		t.Fatalf("remove: %v %s", ch, act)
	}
	if ch, _, _ := localModule(t, dir, v, false, body); ch {
		t.Fatal("removing twice changed")
	}
}

func TestSSHLineModule(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "sshd_config")
	os.WriteFile(p, []byte("Port 22\n#PasswordAuthentication yes\nX a|b\n"), 0o644)
	body := sshLineModule().body
	v := map[string]string{"P": p, "LINE": "PasswordAuthentication no", "MATCH": "^#?PasswordAuthentication ", "STATE": "present"}
	if ch, _, _ := localModule(t, dir, v, true, body); !ch {
		t.Fatal("check saw no change")
	}
	if ch, act, _ := localModule(t, dir, v, false, body); !ch || act != "updated" {
		t.Fatalf("%v %s", ch, act)
	}
	got, _ := os.ReadFile(p)
	if string(got) != "Port 22\nPasswordAuthentication no\nX a|b\n" {
		t.Fatalf("%q", got)
	}
	if ch, _, _ := localModule(t, dir, v, false, body); ch {
		t.Fatal("second run changed")
	}
	add := map[string]string{"P": p, "LINE": `back\slash & 'quote'`, "MATCH": "", "STATE": "present"}
	localModule(t, dir, add, false, body)
	if ch, _, _ := localModule(t, dir, add, false, body); ch {
		t.Fatal("added line twice")
	}
	add["STATE"] = "absent"
	if ch, act, _ := localModule(t, dir, add, false, body); !ch || act != "removed" {
		t.Fatalf("%v %s", ch, act)
	}
	got, _ = os.ReadFile(p)
	if string(got) != "Port 22\nPasswordAuthentication no\nX a|b\n" {
		t.Fatalf("%q", got)
	}
}

func TestSSHPackageModule(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	// A stand-in apk: "curl" is installed, anything else is not.
	stub(t, dir, "apk", `if [ "$1" = info ]; then [ "$3" = curl ]; exit $?; fi; echo "$@" >> `+log)
	for _, hide := range []string{"apt-get", "dnf", "yum"} {
		stub(t, dir, hide, "exit 127")
	}
	body := strings.Replace(sshPackageModule().body, "for c in apt-get dnf yum apk pacman zypper", "for c in apk", 1)
	v := map[string]string{"PKGS": "curl nginx", "STATE": "present", "REFRESH": "0"}
	if ch, act, det := localModule(t, dir, v, true, body); !ch || act != "installed" || det != "nginx" {
		t.Fatalf("%v %s %q", ch, act, det)
	}
	if _, err := os.Stat(log); err == nil {
		t.Fatal("check run installed")
	}
	localModule(t, dir, v, false, body)
	if got, _ := os.ReadFile(log); strings.TrimSpace(string(got)) != "add nginx" {
		t.Fatalf("ran %q", got)
	}
	v = map[string]string{"PKGS": "curl", "STATE": "present", "REFRESH": "0"}
	if ch, _, _ := localModule(t, dir, v, false, body); ch {
		t.Fatal("installed package reported a change")
	}
}

func TestSSHServiceModule(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	// nginx exists, is stopped and is not enabled.
	stub(t, dir, "systemctl", `case "$1" in cat) [ "$2" = nginx ]; exit $?;; is-active|is-enabled) exit 3;; esac; echo "$@" >> `+log)
	body := sshServiceModule().body
	v := map[string]string{"N": "nginx", "STATE": "started", "ENABLED": "yes"}
	if ch, act, _ := localModule(t, dir, v, true, body); !ch || act != "started" {
		t.Fatalf("%v %s", ch, act)
	}
	if _, err := os.Stat(log); err == nil {
		t.Fatal("check run started the service")
	}
	localModule(t, dir, v, false, body)
	if got, _ := os.ReadFile(log); string(got) != "start nginx\nenable nginx\n" {
		t.Fatalf("ran %q", got)
	}
	// A service that is not there yet is a plan, not an error, in a check run.
	v["N"] = "later"
	if ch, _, det := localModule(t, dir, v, true, body); !ch || det == "" {
		t.Fatalf("%v %q", ch, det)
	}
}

func TestSSHCronModule(t *testing.T) {
	dir := t.TempDir()
	tab := filepath.Join(dir, "tab")
	os.WriteFile(tab, []byte("0 1 * * * /keep\n"), 0o644)
	stub(t, dir, "crontab", `if [ "$1" = -l ]; then cat `+tab+`; else cat > `+tab+`; fi`)
	body := sshCronModule().body
	v := map[string]string{"N": "backup", "STATE": "present", "ENTRY": "0 3 * * * /b.sh 'x' %y", "CUSER": ""}
	if ch, act, _ := localModule(t, dir, v, false, body); !ch || act != "created" {
		t.Fatalf("%v %s", ch, act)
	}
	if ch, _, _ := localModule(t, dir, v, false, body); ch {
		t.Fatal("second run changed")
	}
	v["ENTRY"] = "0 4 * * * /b.sh"
	if ch, act, _ := localModule(t, dir, v, false, body); !ch || act != "updated" {
		t.Fatalf("%v %s", ch, act)
	}
	if got, _ := os.ReadFile(tab); string(got) != "0 1 * * * /keep\n# capivaraflow:backup\n0 4 * * * /b.sh\n" {
		t.Fatalf("%q", got)
	}
	v["STATE"] = "absent"
	localModule(t, dir, v, false, body)
	if got, _ := os.ReadFile(tab); string(got) != "0 1 * * * /keep\n" {
		t.Fatalf("%q", got)
	}
}

func b64(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }
func sum(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }
