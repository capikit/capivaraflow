// Package service installs llmflow as a systemd service under one folder,
// /opt/llmflow, and manages it (llmflow service ...). It replaces what the
// install script used to do in bash: the script now only puts the binary on
// the machine, and the binary sets up the service, so a laptop that only
// needs llmflow ctl gets no service, and the unit always matches the binary.
package service

import (
	"bytes"
	"text/template"
)

// Layout is where everything lives. Deleting Prefix (plus the units, the key
// and the user, which uninstall --purge does) removes llmflow completely.
type Layout struct {
	Prefix string // /opt/llmflow
	User   string // the service's system user
	Units  string // /etc/systemd/system
	Link   string // /usr/local/bin/llmflow, the one file outside Prefix on the PATH
}

// Default is the layout install.sh has always used.
var Default = Layout{Prefix: "/opt/llmflow", User: "llmflow", Units: "/etc/systemd/system", Link: "/usr/local/bin/llmflow"}

func (l Layout) Bin() string           { return l.Prefix + "/bin/llmflow" }
func (l Layout) Config() string        { return l.Prefix + "/config.yaml" }
func (l Layout) EnvFile() string       { return l.Prefix + "/llmflow.env" }
func (l Layout) Data() string          { return l.Prefix + "/data" }
func (l Layout) Home() string          { return l.Prefix + "/home" }
func (l Layout) UpdateRequest() string { return l.Data() + "/update/request" }
func (l Layout) Unit() string          { return l.Units + "/llmflow.service" }
func (l Layout) UpdatePath() string    { return l.Units + "/llmflow-update.path" }
func (l Layout) UpdateUnit() string    { return l.Units + "/llmflow-update.service" }

// Master key locations: encrypted by systemd-creds, or root-only on systemd
// older than 250.
const (
	KeyEncrypted = "/etc/credstore.encrypted/llmflow.master_key"
	KeyPlain     = "/etc/credstore/llmflow.master_key"
	AppArmor     = "/etc/apparmor.d/opt.llmflow.bin.llmflow"
	// OldProfile put /opt/llmflow/bin on the PATH before the /usr/local/bin link.
	OldProfile = "/etc/profile.d/llmflow.sh"
)

const capOn = "AmbientCapabilities=CAP_NET_BIND_SERVICE"

type unitData struct {
	Layout
	KeyLine, CapLine string
}

var unitTmpl = template.Must(template.New("unit").Parse(`[Unit]
Description=llmflow automation platform
Documentation=https://github.com/iagobragadasilva/llmflow
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User={{.User}}
Group={{.User}}
WorkingDirectory={{.Prefix}}
Environment=HOME={{.Home}}
Environment=LLMFLOW_MASTER_KEY_FILE=%d/master_key
# Updates approved in the app are written here and installed by llmflow-update.
Environment=LLMFLOW_UPDATE_REQUEST_FILE={{.UpdateRequest}}
# Secrets and overrides (LLMFLOW_*), kept out of config.yaml.
EnvironmentFile=-{{.EnvFile}}
{{.KeyLine}}
ExecStart={{.Bin}} serve --config {{.Config}}
Restart=on-failure
RestartSec=3
# Containers outlive llmflow restarts and upgrades and are adopted again, as with
# containerd: stopping the service stops only llmflow itself.
KillMode=process
TimeoutStopSec=30
# Lets llmflow enforce container memory, CPU and process limits (cgroup v2).
Delegate=yes
LimitNOFILE=65536
# Only this capability, and only to bind the public ports for routes; the
# service still runs as {{.User}}.
{{.CapLine}}
# Hardening that leaves rootless containers working: they need user namespaces and
# mounts (so no RestrictNamespaces or SystemCallFilter), and the setuid helpers
# newuidmap/newgidmap to give containers their range of users (so no
# NoNewPrivileges, as with rootless Podman).
PrivateTmp=yes
ProtectSystem=full
ProtectHome=yes
ReadWritePaths={{.Data}} {{.Home}}

[Install]
WantedBy=multi-user.target
`))

var updatePathTmpl = template.Must(template.New("path").Parse(`[Unit]
Description=Install llmflow updates approved in the app

[Path]
PathExists={{.UpdateRequest}}
Unit=llmflow-update.service

[Install]
WantedBy=multi-user.target
`))

// The service user cannot replace its own binary: the app writes the approved
// version to UpdateRequest, and this root unit installs it.
var updateUnitTmpl = template.Must(template.New("update").Parse(`[Unit]
Description=Install an llmflow update approved in the app
After=network-online.target
Wants=network-online.target

[Service]
Type=oneshot
ExecStart={{.Bin}} update --config {{.Config}} --request {{.UpdateRequest}} --restart llmflow.service
NoNewPrivileges=yes
PrivateTmp=yes
ProtectSystem=full
ProtectHome=yes
`))

var appArmorTmpl = template.Must(template.New("apparmor").Parse(`# Lets llmflow's built-in container engine create user namespaces.
abi <abi/4.0>,
include <tunables/global>

profile llmflow {{.Bin}} flags=(unconfined) {
  userns,
  include if exists <local/llmflow>
}
`))

func render(t *template.Template, d any) []byte {
	var b bytes.Buffer
	if err := t.Execute(&b, d); err != nil {
		panic(err) // the templates are fixed; a failure is a bug
	}
	return b.Bytes()
}

// Unit renders llmflow.service. encrypted says where the master key is;
// publicPorts grants binding :80/:443.
func (l Layout) UnitFile(encrypted, publicPorts bool) []byte {
	d := unitData{Layout: l, KeyLine: "LoadCredential=master_key:" + KeyPlain,
		CapLine: "# " + capOn + "   (llmflow service install --public-ports to listen on :80/:443)"}
	if encrypted {
		d.KeyLine = "LoadCredentialEncrypted=master_key:" + KeyEncrypted
	}
	if publicPorts {
		d.CapLine = capOn
	}
	return render(unitTmpl, d)
}

func (l Layout) UpdatePathFile() []byte { return render(updatePathTmpl, l) }
func (l Layout) UpdateUnitFile() []byte { return render(updateUnitTmpl, l) }
func (l Layout) AppArmorFile() []byte   { return render(appArmorTmpl, l) }

// HasPublicPorts reports whether an installed unit already grants the
// capability, so later installs keep it without --public-ports.
func HasPublicPorts(unit []byte) bool {
	for _, line := range bytes.Split(unit, []byte("\n")) {
		if string(bytes.TrimSpace(line)) == capOn {
			return true
		}
	}
	return false
}

// EnvTemplate is written once to llmflow.env.
const EnvTemplate = `# Secrets for llmflow, read by the systemd service. One VARIABLE=value per line.
# Any setting of config.yaml works here as LLMFLOW_ + the key in upper case with
# "." as "_", and wins over the file. After editing: sudo llmflow service restart
#
# ANTHROPIC_API_KEY=
# OPENAI_API_KEY=
# LLMFLOW_DB_DSN=postgres://llmflow:password@db.example.com:5432/llmflow
#
# The master key is not set here: it is kept encrypted by systemd-creds.
`
