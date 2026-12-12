#!/usr/bin/env bash
# Installs llmflow as a system service.
#
#   sudo ./install.sh [--binary PATH] [--address ADDR] [--port PORT] [--docker] [--no-start]
#   sudo ./install.sh --uninstall [--purge [--yes]]
#
# Everything lives in /opt/llmflow (binary, config, data, the service user's home);
# nothing is written to users' home directories. Running it again upgrades the binary
# and keeps the config, the data and the master key.
#
# Layout:
#   /opt/llmflow/bin/llmflow        the binary (root-owned)
#   /opt/llmflow/llmflow.yaml       config (root:llmflow 0640), created once
#   /opt/llmflow/data/              database, files, images, containers (llmflow 0750)
#   /opt/llmflow/home/              HOME of the service user (CLI tools such as Codex)
#   /etc/systemd/system/llmflow.service
#   /etc/credstore.encrypted/llmflow.master_key   master key, encrypted by systemd-creds
#     (or /etc/credstore/llmflow.master_key, root-only, on systemd older than 250)
set -euo pipefail

PREFIX=/opt/llmflow
USER_NAME=llmflow
UNIT=/etc/systemd/system/llmflow.service
APPARMOR=/etc/apparmor.d/opt.llmflow.bin.llmflow
KEY_ENC=/etc/credstore.encrypted/llmflow.master_key
KEY_PLAIN=/etc/credstore/llmflow.master_key

BINARY="" ADDRESS=127.0.0.1 PORT=7731 DOCKER=0 START=1 UNINSTALL=0 PURGE=0 YES=0

say() { printf '\033[1m==>\033[0m %s\n' "$*"; }
warn() { printf '\033[33mwarning:\033[0m %s\n' "$*" >&2; }
die() { printf '\033[31merror:\033[0m %s\n' "$*" >&2; exit 1; }

usage() { sed -n '2,8p' "$0" | sed 's/^# \{0,1\}//'; exit "${1:-0}"; }

while [ $# -gt 0 ]; do
	case "$1" in
	--binary) BINARY="${2:?}"; shift ;;
	--address) ADDRESS="${2:?}"; shift ;;
	--port) PORT="${2:?}"; shift ;;
	--docker) DOCKER=1 ;;
	--no-start) START=0 ;;
	--uninstall) UNINSTALL=1 ;;
	--purge) PURGE=1 ;;
	--yes) YES=1 ;;
	-h | --help) usage ;;
	*) warn "unknown option $1"; usage 1 ;;
	esac
	shift
done

[ "$(uname -s)" = Linux ] || die "llmflow installs as a service on Linux only."
[ "$(id -u)" -eq 0 ] || die "run as root (sudo $0 ...)."
command -v systemctl >/dev/null || die "systemd is required."

# --- uninstall ---------------------------------------------------------------------
if [ "$UNINSTALL" -eq 1 ]; then
	if [ "$PURGE" -eq 1 ] && [ "$YES" -eq 0 ]; then
		printf 'This deletes every workflow, connection and container in %s and the master key, for good.\nType "delete" to go on: ' "$PREFIX"
		read -r answer
		[ "$answer" = delete ] || die "nothing was changed."
	fi
	say "Stopping llmflow and its containers, removing the service"
	# Stopping the service leaves containers running (KillMode=process); end them too.
	systemctl kill --kill-who=all llmflow.service 2>/dev/null || true
	systemctl disable --now llmflow.service 2>/dev/null || true
	rm -f "$UNIT"
	systemctl daemon-reload
	if [ -f "$APPARMOR" ]; then
		apparmor_parser -R "$APPARMOR" 2>/dev/null || true
		rm -f "$APPARMOR"
	fi
	rm -rf "$PREFIX/bin"
	if [ "$PURGE" -eq 1 ]; then
		say "Deleting data, config, master key and the $USER_NAME user"
		# A separately mounted data disk cannot be removed itself; empty it and go on.
		rm -rf "$PREFIX" 2>/dev/null || { find "$PREFIX" -mindepth 1 -delete 2>/dev/null; warn "kept mount points under $PREFIX"; }
		rm -f "$KEY_ENC" "$KEY_PLAIN"
		userdel "$USER_NAME" 2>/dev/null || true
	else
		say "Kept $PREFIX (data and config) and the master key. Use --purge to delete them."
	fi
	exit 0
fi

# --- find the binary ---------------------------------------------------------------
here="$(cd "$(dirname "$0")" && pwd)"
if [ -z "$BINARY" ]; then
	for c in ./llmflow ./dist/llmflow "$here/llmflow" "$here/../dist/llmflow"; do
		if [ -f "$c" ]; then BINARY="$c"; break; fi
	done
fi
[ -n "$BINARY" ] && [ -f "$BINARY" ] || die "llmflow binary not found; pass --binary PATH (build it with: make build)."
"$BINARY" version >/dev/null 2>&1 || die "$BINARY does not run on this machine (wrong architecture?)."

# --- user and directories ----------------------------------------------------------
if ! id "$USER_NAME" >/dev/null 2>&1; then
	say "Creating the system user $USER_NAME"
	useradd --system --user-group --home-dir "$PREFIX/home" --no-create-home \
		--shell /usr/sbin/nologin --comment "llmflow service" "$USER_NAME"
fi
install -d -m 0755 -o root -g root "$PREFIX" "$PREFIX/bin"
install -d -m 0750 -o "$USER_NAME" -g "$USER_NAME" "$PREFIX/data" "$PREFIX/home"
if [ "$DOCKER" -eq 1 ]; then
	getent group docker >/dev/null || die "--docker given but there is no docker group (is Docker installed?)."
	usermod -aG docker "$USER_NAME"
fi

# --- binary (atomic replace, so an upgrade never leaves half a file) ---------------
say "Installing $PREFIX/bin/llmflow ($("$BINARY" version 2>/dev/null | head -n1))"
install -m 0755 -o root -g root "$BINARY" "$PREFIX/bin/llmflow.new"
mv -f "$PREFIX/bin/llmflow.new" "$PREFIX/bin/llmflow"

# --- config (created once; later runs leave the admin's edits alone) ---------------
if [ ! -f "$PREFIX/llmflow.yaml" ]; then
	say "Writing $PREFIX/llmflow.yaml"
	cat >"$PREFIX/llmflow.yaml" <<EOF
# llmflow configuration. See llmflow.example.yaml in the repository for every key.
address: "$ADDRESS"
port: "$PORT"
data_dir: $PREFIX/data
# Containers: built-in engine (no Docker needed), Docker, or off.
container_engine: $([ "$DOCKER" -eq 1 ] && echo docker || echo auto)
allow_docker: $([ "$DOCKER" -eq 1 ] && echo true || echo false)
EOF
	chown root:"$USER_NAME" "$PREFIX/llmflow.yaml"
	chmod 0640 "$PREFIX/llmflow.yaml"
fi

# --- master key --------------------------------------------------------------------
# Generated once and piped straight into systemd-creds, so it never touches the disk
# in clear text. llmflow reads it through LLMFLOW_MASTER_KEY_FILE from the service's
# private credentials directory.
creds_ok=0
if command -v systemd-creds >/dev/null && [ "$(systemctl --version | awk 'NR==1{print $2}')" -ge 250 ]; then
	creds_ok=1
fi
if [ -f "$KEY_ENC" ]; then
	KEY_MODE=encrypted
elif [ -f "$KEY_PLAIN" ]; then
	KEY_MODE=plain
elif [ "$creds_ok" -eq 1 ]; then
	say "Creating the master key (encrypted with systemd-creds)"
	install -d -m 0700 /etc/credstore.encrypted
	"$PREFIX/bin/llmflow" keygen | systemd-creds encrypt --name=master_key - "$KEY_ENC"
	chmod 0600 "$KEY_ENC"
	KEY_MODE=encrypted
else
	warn "systemd-creds needs systemd 250 or newer; the master key is stored root-only, unencrypted."
	install -d -m 0700 /etc/credstore
	(umask 077 && "$PREFIX/bin/llmflow" keygen >"$KEY_PLAIN")
	KEY_MODE=plain
fi
if [ "$KEY_MODE" = encrypted ]; then
	key_line="LoadCredentialEncrypted=master_key:$KEY_ENC"
else
	key_line="LoadCredential=master_key:$KEY_PLAIN"
fi

# --- AppArmor: Ubuntu 23.10+ blocks unprivileged user namespaces unless a profile ---
# allows them. The built-in container engine needs them (rootless containers).
if [ -e /proc/sys/kernel/apparmor_restrict_unprivileged_userns ] && command -v apparmor_parser >/dev/null; then
	say "Allowing user namespaces for llmflow (AppArmor profile)"
	cat >"$APPARMOR" <<EOF
# Lets llmflow's built-in container engine create user namespaces.
abi <abi/4.0>,
include <tunables/global>

profile llmflow $PREFIX/bin/llmflow flags=(unconfined) {
  userns,
  include if exists <local/llmflow>
}
EOF
	apparmor_parser -r "$APPARMOR" || warn "could not load the AppArmor profile; containers may not start."
fi

# --- systemd unit ------------------------------------------------------------------
say "Writing $UNIT"
cat >"$UNIT" <<EOF
[Unit]
Description=llmflow automation platform
Documentation=https://github.com/iagobragadasilva/llmflow
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=$USER_NAME
Group=$USER_NAME
WorkingDirectory=$PREFIX
Environment=HOME=$PREFIX/home
Environment=LLMFLOW_MASTER_KEY_FILE=%d/master_key
$key_line
ExecStart=$PREFIX/bin/llmflow serve --config $PREFIX/llmflow.yaml
Restart=on-failure
RestartSec=3
# Containers outlive llmflow restarts and upgrades and are adopted again, as with
# containerd: stopping the service stops only llmflow itself.
KillMode=process
TimeoutStopSec=30
# Lets llmflow enforce container memory, CPU and process limits (cgroup v2).
Delegate=yes
LimitNOFILE=65536
# Hardening that leaves rootless containers working (they need user namespaces and
# mounts, so no RestrictNamespaces or SystemCallFilter).
NoNewPrivileges=yes
PrivateTmp=yes
ProtectSystem=full
ProtectHome=yes
ReadWritePaths=$PREFIX/data $PREFIX/home

[Install]
WantedBy=multi-user.target
EOF
systemctl daemon-reload

if [ "$START" -eq 0 ]; then
	say "Installed. Start it with: systemctl enable --now llmflow"
	exit 0
fi

say "Starting llmflow"
systemctl enable --now llmflow.service >/dev/null
systemctl restart llmflow.service
host="$ADDRESS"
[ "$host" = 0.0.0.0 ] || [ "$host" = "::" ] && host=127.0.0.1
port="$(awk -F'"' '/^port:/{print $2}' "$PREFIX/llmflow.yaml")"
for _ in $(seq 1 30); do
	if curl -fsS "http://$host:${port:-$PORT}/api/v1/health" >/dev/null 2>&1; then
		say "llmflow is running: http://$host:${port:-$PORT}"
		echo "    Open it to create the first administrator."
		echo "    Logs:    journalctl -u llmflow -f"
		echo "    Config:  $PREFIX/llmflow.yaml (then: systemctl restart llmflow)"
		echo "    Back up $PREFIX/data and the master key; without the key the data cannot be read."
		[ "$KEY_MODE" = encrypted ] && echo "    The key is bound to this machine. Keep a copy: systemd-creds decrypt --name=master_key $KEY_ENC - > somewhere-safe"
		exit 0
	fi
	sleep 1
done
warn "llmflow did not answer yet. Check: journalctl -u llmflow -n 50"
exit 1
