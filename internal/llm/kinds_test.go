package llm

import (
	"os/user"
	"strings"
	"testing"
)

// Each CLI is signed in as the user capivaraflow runs as: with sudo when that
// is a service's, which nobody opens a terminal as.
func TestSignInCommand(t *testing.T) {
	service := &user.User{Username: "capivaraflow", Uid: "998"}
	for _, c := range []struct {
		kind string
		u    *user.User
		want string
	}{
		{"codex", service, "sudo -u capivaraflow -H codex login"},
		{"claudecode", service, "sudo -u capivaraflow -H claude"},
		{"opencode", service, "sudo -u capivaraflow -H opencode auth login"},
		{"antigravity", service, "sudo -u capivaraflow -H sh -c 'agy --gemini_dir ~/.cache/capivaraflow/antigravity login'"},
		{"antigravity", &user.User{Username: "ana", Uid: "1000"}, "agy --gemini_dir ~/.cache/capivaraflow/antigravity login"},
		{"codex", &user.User{Username: "root", Uid: "0"}, "codex login"},
		{"codex", &user.User{Username: "x", Uid: "S-1-5"}, "codex login"},
		{"openai", service, ""},
	} {
		if got := signInAs(c.kind, c.u); got != c.want {
			t.Errorf("%s as %s: %q, want %q", c.kind, c.u.Username, got, c.want)
		}
	}
	for _, k := range KindsWithStatus() {
		if (k.Access == AccessCLI) != (k.SignIn != "") {
			t.Errorf("%s: sign-in %q", k.Kind, k.SignIn)
		}
		if k.Access == AccessCLI && !strings.Contains(notInstalled(k.Name, k.Kind), k.SignIn) {
			t.Errorf("%s: the error does not say how to sign in", k.Kind)
		}
	}
}
