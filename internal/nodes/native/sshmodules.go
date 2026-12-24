package native

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
)

// The SSH modules bring a host to a described state: each one looks at what
// is there, changes only what differs and says whether it changed anything
// ("changed", "action"), so running them again is harmless and a check run
// can show the plan. A module is a POSIX shell program sent over the
// connection's standard input (never on a command line, where other users
// of the host could read it) after a preamble that sets its variables.

// sshRun runs a shell program on a host. Tests replace it with a local shell.
type sshRun func(ctx context.Context, script string, sudo bool) (stdout, stderr string, exit int, err error)

// moduleScript is the preamble of every module: its variables, quoted, then
// the helpers and the body. The last line the body prints is the result.
func moduleScript(vars map[string]string, check bool, body string) string {
	var b strings.Builder
	b.WriteString("set -eu\nexport LC_ALL=C\n")
	if check {
		b.WriteString("CHECK=1\n")
	} else {
		b.WriteString("CHECK=0\n")
	}
	for _, k := range sortedKeys(vars) {
		fmt.Fprintf(&b, "%s=%s\n", k, shQuote(vars[k]))
	}
	b.WriteString(`changed=0; action=unchanged; detail=
change() { if [ "$changed" = 0 ]; then changed=1; action=$1; fi; }
note() { if [ -z "$detail" ]; then detail=$1; else detail="$detail, $1"; fi; }
run() { if [ "$CHECK" = 0 ]; then "$@"; fi; }
finish() { printf '\n::capivaraflow %s %s %s\n' "$changed" "$action" "$detail"; exit 0; }
`)
	b.WriteString(body)
	b.WriteString("\nfinish\n")
	return b.String()
}

func shQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

func sortedKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j] < out[j-1]; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

// moduleResult reads what a module answered.
func moduleResult(stdout, stderr string, exit int) (changed bool, action, detail, output string, err error) {
	idx := strings.LastIndex(stdout, "\n::capivaraflow ")
	if exit != 0 || idx < 0 {
		msg := strings.TrimSpace(stderr)
		if msg == "" {
			msg = strings.TrimSpace(stdout)
		}
		if strings.Contains(msg, "sudo:") {
			msg += " (the login needs sudo without a password for this)"
		}
		return false, "", "", "", fmt.Errorf("exit code %d: %s", exit, truncate(msg, 600))
	}
	line := strings.TrimSpace(stdout[idx+len("\n::capivaraflow "):])
	parts := strings.SplitN(line, " ", 3)
	if len(parts) < 2 {
		return false, "", "", "", errors.New("the host answered something unexpected")
	}
	if len(parts) == 3 {
		detail = parts[2]
	}
	return parts[0] == "1", parts[1], detail, strings.TrimSpace(stdout[:idx]), nil
}

// sshModule describes one module: its own parameters and how to turn them
// into the program's variables and what it is about (the plan's target).
type sshModule struct {
	typ, name, description, icon, hints string
	params                              []nodes.ParamSpec
	body                                string
	vars                                func(c nodes.Context, i int) (target string, vars map[string]string, err error)
}

// sshExecutor is how a module reaches the host; tests swap it.
var sshExecutor = func(c nodes.Context, host string, timeout time.Duration) (sshRun, string, func(), error) {
	_, cred, err := c.Credential()
	if err != nil {
		return nil, "", nil, err
	}
	if cred == nil {
		return nil, "", nil, errors.New("select an SSH connection for this step")
	}
	dctx, cancel := context.WithTimeout(c.Ctx(), 30*time.Second)
	client, host, err := dialSSH(dctx, cred, host)
	cancel()
	if err != nil {
		return nil, "", nil, err
	}
	run := func(ctx context.Context, script string, sudo bool) (string, string, int, error) {
		ctx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		cmd := "sh -s"
		if sudo {
			cmd = "sudo -n sh -s"
		}
		so, se, exit, err := sshExec(ctx, client, cmd, []byte(script))
		if err != nil && ctx.Err() != nil {
			err = fmt.Errorf("timed out on %s", host)
		}
		return so, se, exit, err
	}
	return run, host, func() { client.Close() }, nil
}

func (m sshModule) node() nodes.Node {
	params := append([]nodes.ParamSpec{}, m.params...)
	params = append(params,
		nodes.ParamSpec{Name: "sudo", Label: "Run as administrator (sudo)", Type: nodes.TBoolean, Default: false, NoExpr: true,
			Description: "Needs sudo without a password for the connection's user."},
		nodes.ParamSpec{Name: "host", Label: "Host override", Type: nodes.TString, Description: "Optional: overrides the credential host (e.g. {{ $json.host }})."},
		nodes.ParamSpec{Name: "timeout", Advanced: true, Label: "Timeout (seconds)", Type: nodes.TNumber, Default: 300, NoExpr: true},
		concurrencyParam(),
	)
	return define(nodes.Descriptor{
		Type: m.typ, DisplayName: m.name, Category: "infra", Icon: m.icon, Risk: nodes.RiskDestructive, Check: true,
		Description: m.description, Credentials: []string{"ssh"}, Params: params,
		AgentHints: m.hints + ` Idempotent: it changes only what differs. Output per item: {"host","name","changed","action","detail","output"}. In a check run it changes nothing and reports what it would do. Fan out over hosts with the "host" param (one item per host).`,
	}, func(c nodes.Context) (nodes.Result, error) {
		timeout := time.Duration(intParam(c, "timeout", 300)) * time.Second
		sudo, _ := c.Bool("sudo", 0)
		out, err := perItem(c, intParam(c, "concurrency", 1), func(i int, _ domain.Item) ([]domain.Item, error) {
			target, vars, err := m.vars(c, i)
			if err != nil {
				return nil, err
			}
			host, _ := c.String("host", i)
			run, host, done, err := sshExecutor(c, host, timeout)
			if err != nil {
				return nil, err
			}
			defer done()
			so, se, exit, err := run(c.Ctx(), moduleScript(vars, c.Check(), m.body), sudo)
			if err != nil {
				return nil, err
			}
			changed, action, detail, output, err := moduleResult(so, se, exit)
			if err != nil {
				return nil, fmt.Errorf("%s on %s: %w", target, host, err)
			}
			if changed && !c.Check() {
				c.Audit("infra."+m.typ, host, map[string]any{"target": target, "action": action})
			}
			item := domain.Item{"host": host, "name": target, "changed": changed, "action": action, "output": truncate(output, 4000)}
			if detail != "" {
				item["detail"] = detail
			}
			return []domain.Item{item}, nil
		})
		if err != nil {
			return nil, err
		}
		return nodes.Main(out), nil
	})
}

var (
	reSSHName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.@+:-]*$`)
	reSSHMode = regexp.MustCompile(`^[0-7]{3,4}$`)
)

// sshWord reads a parameter that must be one plain word (a user, a unit, a
// package): these are used unquoted in lists, and nothing else is a valid
// name anyway.
func sshWord(c nodes.Context, name string, i int, required bool) (string, error) {
	v, err := c.String(name, i)
	if err != nil {
		return "", err
	}
	v = strings.TrimSpace(v)
	if v == "" {
		if required {
			return "", fmt.Errorf("%s is required", name)
		}
		return "", nil
	}
	if !reSSHName.MatchString(v) {
		return "", fmt.Errorf("%s: %q is not a valid name", name, v)
	}
	return v, nil
}

// sshWords reads a list of plain words separated by spaces, commas or lines.
func sshWords(c nodes.Context, name string, i int) ([]string, error) {
	v, err := c.String(name, i)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, w := range strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ' ' || r == '\n' || r == '\t' || r == '\r' }) {
		if !reSSHName.MatchString(w) {
			return nil, fmt.Errorf("%s: %q is not a valid name", name, w)
		}
		out = append(out, w)
	}
	return out, nil
}

func sshPath(c nodes.Context, name string, i int) (string, error) {
	p, err := c.String(name, i)
	if err != nil {
		return "", err
	}
	p = strings.TrimSpace(p)
	if !strings.HasPrefix(p, "/") || strings.ContainsAny(p, "\n\x00") {
		return "", fmt.Errorf("%s must be an absolute path", name)
	}
	if clean := strings.TrimRight(p, "/"); clean == "" || strings.Count(clean, "/") < 2 && map[string]bool{"/etc": true, "/usr": true, "/var": true, "/bin": true, "/sbin": true, "/lib": true, "/boot": true, "/home": true, "/root": true, "/opt": true, "/dev": true, "/proc": true, "/sys": true}[clean] {
		return "", fmt.Errorf("%s: refusing to manage %s itself", name, p)
	}
	return p, nil
}

func stateParam(def string, opts ...nodes.Option) nodes.ParamSpec {
	return nodes.ParamSpec{Name: "state", Label: "State", Type: nodes.TOptions, Default: def, NoExpr: true, Options: opts}
}

var (
	optPresent = nodes.Option{Value: "present", Label: "Present"}
	optAbsent  = nodes.Option{Value: "absent", Label: "Absent"}
)

func sshModules() []nodes.Node {
	mods := []sshModule{sshFileModule(), sshLineModule(), sshPackageModule(), sshServiceModule(), sshUserModule(), sshCronModule(), sshFirewallModule()}
	out := make([]nodes.Node, len(mods))
	for i, m := range mods {
		out[i] = m.node()
	}
	return out
}

func sshFileModule() sshModule {
	return sshModule{
		typ: "ssh.file", name: "SSH: file", icon: "file-cog",
		description: "Keeps a file or folder on a host as described: its content, permissions and owner.",
		hints:       `Writes "content" (expressions make it a template) to "path" only when it differs.`,
		params: []nodes.ParamSpec{
			{Name: "path", Label: "Path", Type: nodes.TString, Required: true, Placeholder: "/etc/myapp/config.yaml"},
			stateParam("file", nodes.Option{Value: "file", Label: "File with this content"}, nodes.Option{Value: "directory", Label: "Folder"}, optAbsent),
			{Name: "content", Label: "Content", Type: nodes.TString, Multiline: true, ShowIf: map[string][]string{"state": {"file"}},
				Description: "The whole file. Expressions are filled in, so this works as a template."},
			{Name: "mode", Advanced: true, Label: "Permissions", Type: nodes.TString, Placeholder: "644", ShowIf: map[string][]string{"state": {"file", "directory"}}},
			{Name: "owner", Advanced: true, Label: "Owner", Type: nodes.TString, ShowIf: map[string][]string{"state": {"file", "directory"}}},
			{Name: "group", Advanced: true, Label: "Group", Type: nodes.TString, ShowIf: map[string][]string{"state": {"file", "directory"}}},
		},
		vars: func(c nodes.Context, i int) (string, map[string]string, error) {
			p, err := sshPath(c, "path", i)
			if err != nil {
				return "", nil, err
			}
			state, _ := c.String("state", i)
			content, err := c.String("content", i)
			if err != nil {
				return "", nil, err
			}
			mode, _ := c.String("mode", i)
			mode = strings.TrimSpace(mode)
			if mode != "" && !reSSHMode.MatchString(mode) {
				return "", nil, fmt.Errorf("permissions must be octal, like 644")
			}
			if len(mode) == 4 && mode[0] == '0' {
				mode = mode[1:]
			}
			owner, err := sshWord(c, "owner", i, false)
			if err != nil {
				return "", nil, err
			}
			group, err := sshWord(c, "group", i, false)
			if err != nil {
				return "", nil, err
			}
			sum := sha256.Sum256([]byte(content))
			return p, map[string]string{"P": p, "STATE": state, "B64": base64.StdEncoding.EncodeToString([]byte(content)),
				"WANT": hex.EncodeToString(sum[:]), "MODE": mode, "OWNER": owner, "GRP": group}, nil
		},
		body: `case "$STATE" in
absent)
  if [ -e "$P" ] || [ -L "$P" ]; then change removed; run rm -rf -- "$P"; fi
  finish ;;
directory)
  if [ ! -d "$P" ]; then change created; run mkdir -p -- "$P"; fi ;;
*)
  if [ -d "$P" ]; then echo "$P is a folder" >&2; exit 2; fi
  if [ ! -f "$P" ]; then change created
  else
    have=$(sha256sum < "$P" | cut -d' ' -f1)
    if [ "$have" != "$WANT" ]; then change updated; note content; fi
  fi
  if [ "$changed" = 1 ] && [ "$CHECK" = 0 ]; then
    d=$(dirname -- "$P"); mkdir -p -- "$d"
    t=$(mktemp "$d/.capivaraflow.XXXXXX")
    printf %s "$B64" | base64 -d > "$t"
    if [ -f "$P" ]; then chmod "$(stat -c %a "$P")" "$t"; chown "$(stat -c %u:%g "$P")" "$t" 2>/dev/null || true; else chmod 644 "$t"; fi
    mv -f -- "$t" "$P"
  fi ;;
esac
if [ -e "$P" ]; then
  if [ -n "$MODE" ] && [ "$(stat -c %a "$P")" != "$MODE" ]; then change updated; note "permissions $MODE"; run chmod "$MODE" "$P"; fi
  if [ -n "$OWNER" ] && [ "$(stat -c %U "$P")" != "$OWNER" ]; then change updated; note "owner $OWNER"; run chown "$OWNER" "$P"; fi
  if [ -n "$GRP" ] && [ "$(stat -c %G "$P")" != "$GRP" ]; then change updated; note "group $GRP"; run chgrp "$GRP" "$P"; fi
fi`,
	}
}

func sshLineModule() sshModule {
	return sshModule{
		typ: "ssh.line", name: "SSH: line in a file", icon: "text-cursor-input",
		description: "Makes sure a file has (or does not have) one line, without touching the rest of it.",
		hints:       `With "match" (an extended regular expression), the lines it matches are replaced by "line"; without it the line is added at the end when missing.`,
		params: []nodes.ParamSpec{
			{Name: "path", Label: "Path", Type: nodes.TString, Required: true, Placeholder: "/etc/ssh/sshd_config"},
			{Name: "line", Label: "Line", Type: nodes.TString, Required: true, Placeholder: "PasswordAuthentication no"},
			{Name: "match", Advanced: true, Label: "Replaces lines matching", Type: nodes.TString, Placeholder: "^#?PasswordAuthentication ",
				Description: "A regular expression. Empty: the line is added at the end when it is not there."},
			stateParam("present", optPresent, optAbsent),
		},
		vars: func(c nodes.Context, i int) (string, map[string]string, error) {
			p, err := sshPath(c, "path", i)
			if err != nil {
				return "", nil, err
			}
			line, err := c.String("line", i)
			if err != nil {
				return "", nil, err
			}
			if strings.ContainsAny(line, "\n\r") || line == "" {
				return "", nil, errors.New("line must be one line of text")
			}
			match, _ := c.String("match", i)
			if match != "" {
				if _, err := regexp.Compile(match); err != nil {
					return "", nil, fmt.Errorf("match: %w", err)
				}
			}
			state, _ := c.String("state", i)
			return p, map[string]string{"P": p, "LINE": line, "MATCH": match, "STATE": state}, nil
		},
		// awk reads the line and the pattern from the environment, so no
		// character in them is special.
		body: `export LINE MATCH STATE
if [ ! -f "$P" ]; then
  if [ "$STATE" = absent ]; then finish; fi
  change created
  if [ "$CHECK" = 0 ]; then mkdir -p -- "$(dirname -- "$P")"; printf '%s\n' "$LINE" > "$P"; fi
  finish
fi
t=$(mktemp)
awk 'BEGIN { line = ENVIRON["LINE"]; m = ENVIRON["MATCH"]; absent = ENVIRON["STATE"] == "absent" }
{
  if (absent) { if ($0 == line || (m != "" && $0 ~ m)) next; print; next }
  if ($0 == line) { if (!done) print; done = 1; next }
  if (m != "" && $0 ~ m) { if (!done) print line; done = 1; next }
  print
}
END { if (!absent && !done) print line }' "$P" > "$t"
if cmp -s "$t" "$P"; then rm -f "$t"; finish; fi
if [ "$STATE" = absent ]; then change removed; else change updated; fi
if [ "$CHECK" = 0 ]; then cat "$t" > "$P"; fi
rm -f "$t"`,
	}
}

func sshPackageModule() sshModule {
	return sshModule{
		typ: "ssh.package", name: "SSH: packages", icon: "package",
		description: "Installs or removes system packages with the host's own package manager.",
		hints:       `Works with apt, dnf, yum, apk, pacman and zypper. Usually needs sudo.`,
		params: []nodes.ParamSpec{
			{Name: "packages", Label: "Packages", Type: nodes.TString, Required: true, Placeholder: "nginx, curl"},
			stateParam("present", nodes.Option{Value: "present", Label: "Installed"}, nodes.Option{Value: "absent", Label: "Removed"}),
			{Name: "refresh", Advanced: true, Label: "Refresh the package list first", Type: nodes.TBoolean, Default: false, NoExpr: true, ShowIf: map[string][]string{"state": {"present"}}},
		},
		vars: func(c nodes.Context, i int) (string, map[string]string, error) {
			pk, err := sshWords(c, "packages", i)
			if err != nil {
				return "", nil, err
			}
			if len(pk) == 0 {
				return "", nil, errors.New("name at least one package")
			}
			state, _ := c.String("state", i)
			refresh, _ := c.Bool("refresh", i)
			r := "0"
			if refresh {
				r = "1"
			}
			return strings.Join(pk, " "), map[string]string{"PKGS": strings.Join(pk, " "), "STATE": state, "REFRESH": r}, nil
		},
		body: `m=
for c in apt-get dnf yum apk pacman zypper; do if command -v $c >/dev/null 2>&1; then m=$c; break; fi; done
if [ -z "$m" ]; then echo "no supported package manager on this host" >&2; exit 3; fi
has() {
  case $m in
    apt-get) dpkg-query -W -f='${Status}' "$1" 2>/dev/null | grep -q "install ok installed" ;;
    dnf|yum|zypper) rpm -q "$1" >/dev/null 2>&1 ;;
    apk) apk info -e "$1" >/dev/null 2>&1 ;;
    pacman) pacman -Q "$1" >/dev/null 2>&1 ;;
  esac
}
todo=
for p in $PKGS; do
  if has "$p"; then if [ "$STATE" = absent ]; then todo="$todo $p"; fi
  else if [ "$STATE" != absent ]; then todo="$todo $p"; fi; fi
done
if [ -z "$todo" ]; then finish; fi
detail=$(echo $todo)
if [ "$STATE" = absent ]; then
  change removed
  if [ "$CHECK" = 0 ]; then case $m in
    apt-get) DEBIAN_FRONTEND=noninteractive apt-get remove -y -q $todo ;;
    dnf|yum) $m remove -y -q $todo ;;
    apk) apk del $todo ;;
    pacman) pacman -R --noconfirm $todo ;;
    zypper) zypper -n remove $todo ;;
  esac; fi
else
  change installed
  if [ "$CHECK" = 0 ]; then case $m in
    apt-get) if [ "$REFRESH" = 1 ]; then apt-get update -q; fi; DEBIAN_FRONTEND=noninteractive apt-get install -y -q $todo ;;
    dnf|yum) if [ "$REFRESH" = 1 ]; then $m makecache -q; fi; $m install -y -q $todo ;;
    apk) if [ "$REFRESH" = 1 ]; then apk update; fi; apk add $todo ;;
    pacman) if [ "$REFRESH" = 1 ]; then pacman -Sy; fi; pacman -S --noconfirm $todo ;;
    zypper) if [ "$REFRESH" = 1 ]; then zypper -n refresh; fi; zypper -n install $todo ;;
  esac; fi
fi`,
	}
}

func sshServiceModule() sshModule {
	return sshModule{
		typ: "ssh.service", name: "SSH: system service", icon: "activity",
		description: "Keeps a systemd service running or stopped, and on or off at boot.",
		hints:       `"Restarted" and "Reloaded" always act: wire them after a step and run them only when it changed (an If on {{ $json.changed }}).`,
		params: []nodes.ParamSpec{
			{Name: "name", Label: "Service", Type: nodes.TString, Required: true, Placeholder: "nginx"},
			stateParam("started", nodes.Option{Value: "started", Label: "Running"}, nodes.Option{Value: "stopped", Label: "Stopped"},
				nodes.Option{Value: "restarted", Label: "Restarted"}, nodes.Option{Value: "reloaded", Label: "Reloaded"}, nodes.Option{Value: "keep", Label: "Leave as it is"}),
			{Name: "enabled", Label: "At boot", Type: nodes.TOptions, Default: "keep", NoExpr: true, Options: []nodes.Option{
				{Value: "keep", Label: "Leave as it is"}, {Value: "yes", Label: "Starts with the host"}, {Value: "no", Label: "Does not start with the host"}}},
		},
		vars: func(c nodes.Context, i int) (string, map[string]string, error) {
			n, err := sshWord(c, "name", i, true)
			if err != nil {
				return "", nil, err
			}
			state, _ := c.String("state", i)
			en, _ := c.String("enabled", i)
			return n, map[string]string{"N": n, "STATE": state, "ENABLED": en}, nil
		},
		body: `if ! command -v systemctl >/dev/null 2>&1; then echo "this host has no systemd" >&2; exit 3; fi
if ! systemctl cat "$N" >/dev/null 2>&1; then
  if [ "$CHECK" = 1 ]; then change started; note "the service does not exist yet"; finish; fi
  echo "service $N does not exist" >&2; exit 2
fi
active=0; if systemctl is-active --quiet "$N"; then active=1; fi
case "$STATE" in
  started) if [ $active = 0 ]; then change started; run systemctl start "$N"; fi ;;
  stopped) if [ $active = 1 ]; then change stopped; run systemctl stop "$N"; fi ;;
  restarted) change restarted; run systemctl restart "$N" ;;
  reloaded) change reloaded; run systemctl reload-or-restart "$N" ;;
esac
on=0; if systemctl is-enabled --quiet "$N" 2>/dev/null; then on=1; fi
case "$ENABLED" in
  yes) if [ $on = 0 ]; then change enabled; note "starts with the host"; run systemctl enable "$N"; fi ;;
  no) if [ $on = 1 ]; then change disabled; note "does not start with the host"; run systemctl disable "$N"; fi ;;
esac`,
	}
}

func sshUserModule() sshModule {
	return sshModule{
		typ: "ssh.user", name: "SSH: user account", icon: "user-cog",
		description: "Keeps a user account on a host: its shell, groups and the SSH keys allowed to sign in.",
		hints:       `Groups and keys are added, never taken away. Needs sudo.`,
		params: []nodes.ParamSpec{
			{Name: "name", Label: "User", Type: nodes.TString, Required: true, Placeholder: "deploy"},
			stateParam("present", optPresent, optAbsent),
			{Name: "shell", Advanced: true, Label: "Shell", Type: nodes.TString, Placeholder: "/bin/bash", ShowIf: map[string][]string{"state": {"present"}}},
			{Name: "groups", Advanced: true, Label: "Groups", Type: nodes.TString, Placeholder: "sudo, docker", ShowIf: map[string][]string{"state": {"present"}},
				Description: "The user is added to these; other groups are kept."},
			{Name: "system", Advanced: true, Label: "System account (no sign-in, no home)", Type: nodes.TBoolean, Default: false, NoExpr: true, ShowIf: map[string][]string{"state": {"present"}}},
			{Name: "keys", Label: "SSH keys allowed to sign in", Type: nodes.TString, Multiline: true, Placeholder: "ssh-ed25519 AAAA... name", ShowIf: map[string][]string{"state": {"present"}},
				Description: "Public keys, one per line."},
			{Name: "removeHome", Advanced: true, Label: "Also delete the home folder", Type: nodes.TBoolean, Default: false, NoExpr: true, ShowIf: map[string][]string{"state": {"absent"}}},
		},
		vars: func(c nodes.Context, i int) (string, map[string]string, error) {
			n, err := sshWord(c, "name", i, true)
			if err != nil {
				return "", nil, err
			}
			if n == "root" {
				return "", nil, errors.New("refusing to manage root")
			}
			state, _ := c.String("state", i)
			shell, _ := c.String("shell", i)
			shell = strings.TrimSpace(shell)
			if shell != "" && (!strings.HasPrefix(shell, "/") || strings.ContainsAny(shell, " \n'\"")) {
				return "", nil, errors.New("shell must be a path, like /bin/bash")
			}
			groups, err := sshWords(c, "groups", i)
			if err != nil {
				return "", nil, err
			}
			keys, _ := c.String("keys", i)
			var kl []string
			for _, k := range strings.Split(keys, "\n") {
				if k = strings.TrimSpace(k); k != "" {
					kl = append(kl, k)
				}
			}
			b := func(name string) string {
				if v, _ := c.Bool(name, i); v {
					return "1"
				}
				return "0"
			}
			return n, map[string]string{"N": n, "STATE": state, "SHELL_": shell, "GROUPS_": strings.Join(groups, " "),
				"KEYS": strings.Join(kl, "\n"), "SYSTEM": b("system"), "RMHOME": b("removeHome")}, nil
		},
		body: `exists=0; if getent passwd "$N" >/dev/null 2>&1; then exists=1; fi
if [ "$STATE" = absent ]; then
  if [ $exists = 1 ]; then change removed; if [ "$RMHOME" = 1 ]; then run userdel -r "$N"; else run userdel "$N"; fi; fi
  finish
fi
if [ $exists = 0 ]; then
  change created
  if [ "$CHECK" = 0 ]; then
    set --
    if [ "$SYSTEM" = 1 ]; then set -- "$@" -r; else set -- "$@" -m; fi
    if [ -n "$SHELL_" ]; then set -- "$@" -s "$SHELL_"; fi
    useradd "$@" "$N"
  fi
elif [ -n "$SHELL_" ] && [ "$(getent passwd "$N" | cut -d: -f7)" != "$SHELL_" ]; then
  change updated; note "shell $SHELL_"; run usermod -s "$SHELL_" "$N"
fi
for g in $GROUPS_; do
  if [ $exists = 1 ] && id -nG "$N" | tr ' ' '\n' | grep -qxF "$g"; then continue; fi
  change updated; note "group $g"; run usermod -aG "$g" "$N"
done
if [ -n "$KEYS" ]; then
  home=; if getent passwd "$N" >/dev/null 2>&1; then home=$(getent passwd "$N" | cut -d: -f6); fi
  f="$home/.ssh/authorized_keys"
  while IFS= read -r k; do
    if [ -n "$home" ] && [ -f "$f" ] && grep -qxF "$k" "$f"; then continue; fi
    change updated; note "SSH key"
    if [ "$CHECK" = 0 ]; then
      mkdir -p "$home/.ssh"; printf '%s\n' "$k" >> "$f"
      chmod 700 "$home/.ssh"; chmod 600 "$f"; chown -R "$N:" "$home/.ssh"
    fi
  done <<CAPIVARAFLOW_KEYS
$KEYS
CAPIVARAFLOW_KEYS
fi`,
	}
}

func sshCronModule() sshModule {
	return sshModule{
		typ: "ssh.cron", name: "SSH: scheduled command", icon: "calendar-clock",
		description: "Keeps one entry in a user's crontab on a host, found again by its name.",
		hints:       `"schedule" is the five cron fields ("0 3 * * *"). The entry is kept under a "# capivaraflow:<name>" comment; other entries are left alone.`,
		params: []nodes.ParamSpec{
			{Name: "name", Label: "Name", Type: nodes.TString, Required: true, Placeholder: "nightly-backup", Description: "How this entry is found again."},
			stateParam("present", optPresent, optAbsent),
			{Name: "schedule", Label: "Schedule", Type: nodes.TString, Placeholder: "0 3 * * *", ShowIf: map[string][]string{"state": {"present"}}},
			{Name: "command", Label: "Command", Type: nodes.TString, Placeholder: "/usr/local/bin/backup.sh", ShowIf: map[string][]string{"state": {"present"}}},
			{Name: "user", Advanced: true, Label: "Crontab of", Type: nodes.TString, Description: "Empty: the connection's user. Another user needs sudo."},
		},
		vars: func(c nodes.Context, i int) (string, map[string]string, error) {
			n, err := sshWord(c, "name", i, true)
			if err != nil {
				return "", nil, err
			}
			state, _ := c.String("state", i)
			sched, _ := c.String("schedule", i)
			cmd, _ := c.String("command", i)
			sched, cmd = strings.Join(strings.Fields(sched), " "), strings.TrimSpace(cmd)
			if state != "absent" {
				if f := strings.Fields(sched); len(f) != 5 && !(len(f) == 1 && strings.HasPrefix(sched, "@")) {
					return "", nil, errors.New("schedule needs the five cron fields, like 0 3 * * *")
				}
				if cmd == "" || strings.ContainsAny(cmd, "\n\r") {
					return "", nil, errors.New("command must be one line")
				}
			}
			user, err := sshWord(c, "user", i, false)
			if err != nil {
				return "", nil, err
			}
			return n, map[string]string{"N": n, "STATE": state, "ENTRY": sched + " " + cmd, "CUSER": user}, nil
		},
		body: `if ! command -v crontab >/dev/null 2>&1; then echo "this host has no crontab" >&2; exit 3; fi
ct() { if [ -n "$CUSER" ]; then crontab -u "$CUSER" "$@"; else crontab "$@"; fi; }
mark="# capivaraflow:$N"
cur=$(ct -l 2>/dev/null || true)
had=0; if printf '%s\n' "$cur" | grep -qxF "$mark"; then had=1; fi
rest=$(printf '%s\n' "$cur" | awk -v m="$mark" '$0 == m { skip = 1; next } skip { skip = 0; next } { print }')
if [ "$STATE" = absent ]; then
  if [ $had = 0 ]; then finish; fi
  change removed; new=$rest
else
  if [ -z "$rest" ]; then new=$(printf '%s\n%s' "$mark" "$ENTRY"); else new=$(printf '%s\n%s\n%s' "$rest" "$mark" "$ENTRY"); fi
  if [ "$new" = "$cur" ]; then finish; fi
  if [ $had = 1 ]; then change updated; else change created; fi
fi
if [ "$CHECK" = 0 ]; then printf '%s\n' "$new" | ct -; fi`,
	}
}

func sshFirewallModule() sshModule {
	return sshModule{
		typ: "ssh.firewall", name: "SSH: firewall rule", icon: "brick-wall",
		description: "Opens or closes a port in the host's firewall (ufw or firewalld).",
		hints:       `Needs sudo. It never turns the firewall on or off; it only keeps the rule.`,
		params: []nodes.ParamSpec{
			{Name: "port", Label: "Port", Type: nodes.TString, Required: true, Placeholder: "443"},
			{Name: "protocol", Label: "Protocol", Type: nodes.TOptions, Default: "tcp", NoExpr: true, Options: []nodes.Option{{Value: "tcp", Label: "TCP"}, {Value: "udp", Label: "UDP"}}},
			{Name: "from", Label: "Only from", Type: nodes.TString, Placeholder: "10.0.0.0/8", Description: "An address or network. Empty: from anywhere."},
			stateParam("present", nodes.Option{Value: "present", Label: "Allowed"}, nodes.Option{Value: "absent", Label: "Rule removed"}),
		},
		vars: func(c nodes.Context, i int) (string, map[string]string, error) {
			port, _ := c.String("port", i)
			port = strings.TrimSpace(port)
			if !regexp.MustCompile(`^[0-9]{1,5}([:-][0-9]{1,5})?$`).MatchString(port) {
				return "", nil, errors.New("port must be a number or a range like 8000:8100")
			}
			port = strings.ReplaceAll(port, "-", ":")
			proto, _ := c.String("protocol", i)
			if proto != "udp" {
				proto = "tcp"
			}
			from, _ := c.String("from", i)
			from = strings.TrimSpace(from)
			if from != "" && !regexp.MustCompile(`^[0-9a-fA-F:.]+(/[0-9]{1,3})?$`).MatchString(from) {
				return "", nil, errors.New("\"only from\" must be an address or a network like 10.0.0.0/8")
			}
			state, _ := c.String("state", i)
			return port + "/" + proto, map[string]string{"PORT": port, "PROTO": proto, "FROM": from, "STATE": state}, nil
		},
		body: `if [ -n "$FROM" ]; then note "from $FROM"; fi
if command -v ufw >/dev/null 2>&1; then
  if [ -n "$FROM" ]; then set -- allow proto "$PROTO" from "$FROM" to any port "$PORT"; else set -- allow "$PORT/$PROTO"; fi
  if [ "$STATE" = absent ]; then set -- delete "$@"; fi
  # ufw says itself whether the rule is already there (or already gone).
  if ufw --dry-run "$@" 2>&1 | grep -Eqi 'skipping|non-existent'; then finish; fi
  if [ "$STATE" = absent ]; then change removed; else change allowed; fi
  if [ "$CHECK" = 0 ]; then ufw "$@" >/dev/null; fi
elif command -v firewall-cmd >/dev/null 2>&1; then
  fp=$(echo "$PORT" | tr : -)
  if [ -n "$FROM" ]; then
    fam=ipv4; case "$FROM" in *:*) fam=ipv6 ;; esac
    rule="rule family=\"$fam\" source address=\"$FROM\" port port=\"$fp\" protocol=\"$PROTO\" accept"
    q="--query-rich-rule=$rule"; a="--add-rich-rule=$rule"; r="--remove-rich-rule=$rule"
  else
    q="--query-port=$fp/$PROTO"; a="--add-port=$fp/$PROTO"; r="--remove-port=$fp/$PROTO"
  fi
  has=0; if firewall-cmd --permanent "$q" >/dev/null 2>&1; then has=1; fi
  if [ "$STATE" = absent ]; then
    if [ $has = 0 ]; then finish; fi
    change removed; if [ "$CHECK" = 0 ]; then firewall-cmd --permanent "$r" >/dev/null; firewall-cmd --reload >/dev/null; fi
  else
    if [ $has = 1 ]; then finish; fi
    change allowed; if [ "$CHECK" = 0 ]; then firewall-cmd --permanent "$a" >/dev/null; firewall-cmd --reload >/dev/null; fi
  fi
else
  echo "no supported firewall on this host (ufw or firewalld)" >&2; exit 3
fi`,
	}
}
