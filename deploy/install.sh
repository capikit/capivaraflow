#!/usr/bin/env bash
# Installs llmflow as a system service, or upgrades it. Safe to run again.
#
#   curl -fsSL https://raw.githubusercontent.com/iagobragadasilva/llmflow/main/deploy/install.sh | sudo bash
#   curl -fsSL .../install.sh | sudo bash -s -- --port 8000 --address 0.0.0.0
#   sudo ./install.sh --binary dist/llmflow          # install a local build
#   sudo ./install.sh --uninstall [--purge [--yes]]
#
# Everything lives in /opt/llmflow; nothing is written to users' home directories.
# Running it again changes only what differs: the binary when another one is given,
# the systemd units when they changed. The config, the data and the master key are
# kept, and the service restarts only when something changed.
#
# Layout:
#   /opt/llmflow/bin/llmflow        the binary (root-owned), on the PATH of login shells
#   /opt/llmflow/config.yaml        settings (root:llmflow 0640), created once by "llmflow config init"
#   /opt/llmflow/llmflow.env        secrets as LLMFLOW_* variables (root:llmflow 0640), created once
#   /opt/llmflow/data/              database, files, images, containers (llmflow 0750)
#   /opt/llmflow/home/              HOME of the service user (CLI tools: Codex, OpenCode)
#   /etc/profile.d/llmflow.sh       adds /opt/llmflow/bin to PATH
#   /etc/systemd/system/llmflow.service
#   /etc/systemd/system/llmflow-update.{path,service}   installs updates approved in the app
#   /etc/credstore.encrypted/llmflow.master_key   master key, encrypted by systemd-creds
#     (or /etc/credstore/llmflow.master_key, root-only, on systemd older than 250)

# Everything runs from main, called on the last line, so a download cut short by
# "curl | bash" never runs half a script.
set -euo pipefail

REPO="${LLMFLOW_REPO:-iagobragadasilva/llmflow}"
# Releases come from GitHub; a mirror serving the same paths can stand in.
DOWNLOAD_URL="${LLMFLOW_DOWNLOAD_URL:-https://github.com}"
PREFIX=/opt/llmflow
USER_NAME=llmflow
CONFIG="$PREFIX/config.yaml"
ENV_FILE="$PREFIX/llmflow.env"
PROFILE=/etc/profile.d/llmflow.sh
UNIT=/etc/systemd/system/llmflow.service
UPDATE_PATH=/etc/systemd/system/llmflow-update.path
UPDATE_UNIT=/etc/systemd/system/llmflow-update.service
UPDATE_REQUEST="$PREFIX/data/update/request"
APPARMOR=/etc/apparmor.d/opt.llmflow.bin.llmflow
KEY_ENC=/etc/credstore.encrypted/llmflow.master_key
KEY_PLAIN=/etc/credstore/llmflow.master_key

BINARY="" VERSION=latest ADDRESS=127.0.0.1 PORT=7731 DOCKER=0 PUBLIC_PORTS=0 START=1 UNINSTALL=0 PURGE=0 YES=0
CHANGED=0 UNITS_CHANGED=0 TMP="" KEY_MODE="" KEY_LINE="" CAP_LINE=""

say() { printf '\033[1m==>\033[0m %s\n' "$*"; }
warn() { printf '\033[33mwarning:\033[0m %s\n' "$*" >&2; }
die() { printf '\033[31merror:\033[0m %s\n' "$*" >&2; exit 1; }
cleanup() { if [ -n "$TMP" ]; then rm -rf "$TMP"; fi; }

usage() {
	cat <<'EOF'
Install or upgrade llmflow as a systemd service under /opt/llmflow.

  curl -fsSL https://raw.githubusercontent.com/iagobragadasilva/llmflow/main/deploy/install.sh | sudo bash
  curl -fsSL .../install.sh | sudo bash -s -- [options]
  sudo ./install.sh [options]

  --version VERSION   release to install (default: the latest)
  --binary PATH       install this binary instead of downloading a release
  --address ADDR      listen address on first install (default 127.0.0.1)
  --port PORT         port on first install (default 7731)
  --docker            run llmflow's containers on Docker (adds the service user to the docker group)
  --public-ports      let the service listen on ports 80 and 443 (http_addr, https_addr) for
                      routes with automatic HTTPS; kept on later upgrades
  --no-start          install without starting the service
  --uninstall         remove the service; keeps data, config and the master key
  --purge             with --uninstall, also delete data, config, key and user
  --yes               do not ask before --purge
EOF
	exit "${1:-0}"
}

# write_if_changed FILE MODE < content: writes FILE only when the content
# differs; succeeds when it wrote.
write_if_changed() {
	local file="$1" mode="$2" new
	new="$(mktemp "$(dirname "$file")/.llmflow-install.XXXXXX")"
	cat >"$new"
	if [ -f "$file" ] && cmp -s "$new" "$file"; then
		rm -f "$new"
		return 1
	fi
	chmod "$mode" "$new"
	mv -f "$new" "$file"
	return 0
}

fetch() { # fetch URL FILE
	if command -v curl >/dev/null; then
		curl -fsSL --retry 3 -o "$2" "$1"
	elif command -v wget >/dev/null; then
		wget -q -O "$2" "$1"
	else
		die "curl or wget is needed to download llmflow."
	fi
}

# download_release fetches the binary for this machine and checks its SHA-256
# against the release's SHA256SUMS. Sets BINARY.
download_release() {
	local arch asset base
	case "$(uname -m)" in
	x86_64 | amd64) arch=amd64 ;;
	aarch64 | arm64) arch=arm64 ;;
	*) die "there is no llmflow release for $(uname -m); build it from source and pass --binary." ;;
	esac
	asset="llmflow_linux_$arch"
	if [ "$VERSION" = latest ]; then
		base="$DOWNLOAD_URL/$REPO/releases/latest/download"
	else
		base="$DOWNLOAD_URL/$REPO/releases/download/$VERSION"
	fi
	TMP="$(mktemp -d)"
	say "Downloading $asset ($VERSION) from $DOWNLOAD_URL/$REPO"
	fetch "$base/$asset" "$TMP/$asset" || die "could not download $base/$asset"
	fetch "$base/SHA256SUMS" "$TMP/SHA256SUMS" || die "could not download $base/SHA256SUMS"
	(cd "$TMP" && grep -E "[[:space:]]\*?$asset\$" SHA256SUMS | sha256sum -c --status) ||
		die "the downloaded binary does not match the release checksum; nothing was changed."
	chmod 0755 "$TMP/$asset"
	BINARY="$TMP/$asset"
}

uninstall() {
	if [ "$PURGE" -eq 1 ] && [ "$YES" -eq 0 ]; then
		# Under "curl | bash" stdin is the script, so ask on the terminal.
		(: </dev/tty) 2>/dev/null || die "--purge needs --yes when there is no terminal to confirm on."
		printf 'This deletes every workflow, connection and container in %s and the master key, for good.\nType "delete" to go on: ' "$PREFIX"
		local answer
		read -r answer </dev/tty
		[ "$answer" = delete ] || die "nothing was changed."
	fi
	say "Stopping llmflow and its containers, removing the service"
	# Stopping the service leaves containers running (KillMode=process); end them too.
	systemctl kill --kill-who=all llmflow.service 2>/dev/null || true
	systemctl disable --now llmflow.service llmflow-update.path 2>/dev/null || true
	rm -f "$UNIT" "$UPDATE_PATH" "$UPDATE_UNIT" "$PROFILE"
	systemctl daemon-reload
	if [ -f "$APPARMOR" ]; then
		apparmor_parser -R "$APPARMOR" 2>/dev/null || true
		rm -f "$APPARMOR"
	fi
	rm -rf "${PREFIX:?}/bin"
	if [ "$PURGE" -eq 1 ]; then
		say "Deleting data, config, master key and the $USER_NAME user"
		# A separately mounted data disk cannot be removed itself; empty it and go on.
		rm -rf "${PREFIX:?}" 2>/dev/null || { find "${PREFIX:?}" -mindepth 1 -delete 2>/dev/null; warn "kept mount points under $PREFIX"; }
		rm -f "$KEY_ENC" "$KEY_PLAIN"
		userdel "$USER_NAME" 2>/dev/null || true
	else
		say "Kept $PREFIX (data and config) and the master key. Use --purge to delete them."
	fi
}

install_binary() {
	"$BINARY" version >/dev/null 2>&1 || die "$BINARY does not run on this machine (wrong architecture?)."
	local new old
	new="$("$BINARY" version 2>/dev/null | head -n1)"
	if [ -f "$PREFIX/bin/llmflow" ] && cmp -s "$BINARY" "$PREFIX/bin/llmflow"; then
		say "llmflow $new is already installed"
		return
	fi
	old="$("$PREFIX/bin/llmflow" version 2>/dev/null | head -n1 || true)"
	if [ -n "$old" ]; then say "Installing llmflow $new (replacing $old)"; else say "Installing llmflow $new"; fi
	# Atomic replace, so an upgrade never leaves half a file.
	install -m 0755 -o root -g root "$BINARY" "$PREFIX/bin/llmflow.new"
	mv -f "$PREFIX/bin/llmflow.new" "$PREFIX/bin/llmflow"
	CHANGED=1
}

write_config() {
	# Installs before the rename to config.yaml used llmflow.yaml.
	if [ ! -f "$CONFIG" ] && [ -f "$PREFIX/llmflow.yaml" ]; then
		say "Renaming $PREFIX/llmflow.yaml to $CONFIG"
		mv "$PREFIX/llmflow.yaml" "$CONFIG"
		CHANGED=1
	fi
	# Created once; later runs leave the admin's edits alone. The binary writes
	# it, so every key is there with its explanation.
	if [ ! -f "$CONFIG" ]; then
		say "Writing $CONFIG"
		local engine=auto
		if [ "$DOCKER" -eq 1 ]; then engine=docker; fi
		env -i PATH="$PATH" LLMFLOW_ADDRESS="$ADDRESS" LLMFLOW_PORT="$PORT" LLMFLOW_DATA_DIR="$PREFIX/data" \
			LLMFLOW_CONTAINER_ENGINE="$engine" \
			"$PREFIX/bin/llmflow" config init -o "$CONFIG" 2>/dev/null
		chown root:"$USER_NAME" "$CONFIG"
		chmod 0640 "$CONFIG"
		CHANGED=1
	fi
	if [ ! -f "$ENV_FILE" ]; then
		say "Writing $ENV_FILE (for secrets)"
		(umask 027 && cat >"$ENV_FILE" <<'EOF'
# Secrets for llmflow, read by the systemd service. One VARIABLE=value per line.
# Any setting of config.yaml works here as LLMFLOW_ + the key in upper case with
# "." as "_", and wins over the file. After editing: sudo systemctl restart llmflow
#
# ANTHROPIC_API_KEY=
# OPENAI_API_KEY=
# LLMFLOW_DB_DSN=postgres://llmflow:password@db.example.com:5432/llmflow
#
# The master key is not set here: it is kept encrypted by systemd-creds.
EOF
		)
		chown root:"$USER_NAME" "$ENV_FILE"
		CHANGED=1
	fi
	if ! "$PREFIX/bin/llmflow" config validate "$CONFIG" >/dev/null 2>&1; then
		"$PREFIX/bin/llmflow" config validate "$CONFIG" >&2 || true
		warn "fix $CONFIG, then: systemctl restart llmflow"
	fi
}

# path: login shells find the binary as "llmflow".
path() {
	write_if_changed "$PROFILE" 0644 <<EOF || true
# Added by the llmflow installer: puts the llmflow command on the PATH.
case ":\$PATH:" in
*:$PREFIX/bin:*) ;;
*) PATH="\$PATH:$PREFIX/bin" ;;
esac
EOF
}

# master_key: generated once and piped straight into systemd-creds, so it never
# touches the disk in clear text. llmflow reads it through LLMFLOW_MASTER_KEY_FILE
# from the service's private credentials directory.
master_key() {
	local creds_ok=0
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
		CHANGED=1
	else
		warn "systemd-creds needs systemd 250 or newer; the master key is stored root-only, unencrypted."
		install -d -m 0700 /etc/credstore
		(umask 077 && "$PREFIX/bin/llmflow" keygen >"$KEY_PLAIN")
		KEY_MODE=plain
		CHANGED=1
	fi
	if [ "$KEY_MODE" = encrypted ]; then
		KEY_LINE="LoadCredentialEncrypted=master_key:$KEY_ENC"
	else
		KEY_LINE="LoadCredential=master_key:$KEY_PLAIN"
	fi
}

# apparmor: Ubuntu 23.10+ blocks unprivileged user namespaces unless a profile
# allows them. The built-in container engine needs them (rootless containers).
apparmor() {
	if [ ! -e /proc/sys/kernel/apparmor_restrict_unprivileged_userns ] || ! command -v apparmor_parser >/dev/null; then
		return 0
	fi
	if write_if_changed "$APPARMOR" 0644 <<EOF; then
# Lets llmflow's built-in container engine create user namespaces.
abi <abi/4.0>,
include <tunables/global>

profile llmflow $PREFIX/bin/llmflow flags=(unconfined) {
  userns,
  include if exists <local/llmflow>
}
EOF
		say "Allowing user namespaces for llmflow (AppArmor profile)"
		apparmor_parser -r "$APPARMOR" || warn "could not load the AppArmor profile; containers may not start."
		CHANGED=1
	fi
}

# userranges: rootless containers get many users (like rootless Podman) when
# the service user has a range in /etc/subuid and /etc/subgid and the setuid
# helpers newuidmap/newgidmap exist. Without them containers still run, with
# a single user (images that switch users, like apt's, then fail).
userranges() {
	if ! command -v newuidmap >/dev/null || ! command -v newgidmap >/dev/null; then
		say "Installing newuidmap/newgidmap (user ranges for containers)"
		if command -v apt-get >/dev/null; then
			DEBIAN_FRONTEND=noninteractive apt-get install -y -qq uidmap >/dev/null || warn "could not install uidmap."
		elif command -v dnf >/dev/null; then
			dnf install -y -q shadow-utils >/dev/null || warn "could not install shadow-utils."
		elif command -v zypper >/dev/null; then
			zypper --non-interactive install shadow >/dev/null || warn "could not install shadow."
		elif command -v apk >/dev/null; then
			apk add -q shadow-uidmap || warn "could not install shadow-uidmap."
		else
			warn "install newuidmap and newgidmap (package uidmap or shadow) for containers with many users."
		fi
		CHANGED=1
	fi
	local f start end
	touch /etc/subuid /etc/subgid
	# The first free 65536 ids from 100000, after every range in use; the
	# same range for users and groups.
	start=$(awk -F: 'BEGIN { m = 100000 } NF >= 3 { e = $2 + $3; if (e > m) m = e } END { print m }' /etc/subuid /etc/subgid)
	end=$((start + 65535))
	for f in /etc/subuid /etc/subgid; do
		if grep -q "^$USER_NAME:" "$f"; then
			continue
		fi
		say "Giving $USER_NAME the ids $start-$end in $f"
		echo "$USER_NAME:$start:65536" >>"$f"
		CHANGED=1
	done
}

units() {
	# Ports below 1024 (http_addr :80, https_addr :443 for routes) need
	# CAP_NET_BIND_SERVICE. Granted only when asked (--public-ports) and kept
	# when an earlier install granted it, so upgrades never change it silently.
	if [ "$PUBLIC_PORTS" -eq 1 ] || { [ -f "$UNIT" ] && grep -q '^AmbientCapabilities=CAP_NET_BIND_SERVICE$' "$UNIT"; }; then
		CAP_LINE="AmbientCapabilities=CAP_NET_BIND_SERVICE"
	else
		CAP_LINE="# AmbientCapabilities=CAP_NET_BIND_SERVICE   (install with --public-ports to listen on :80/:443)"
	fi
	if write_if_changed "$UNIT" 0644 <<EOF; then
[Unit]
Description=llmflow automation platform
Documentation=https://github.com/$REPO
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=$USER_NAME
Group=$USER_NAME
WorkingDirectory=$PREFIX
Environment=HOME=$PREFIX/home
Environment=LLMFLOW_MASTER_KEY_FILE=%d/master_key
# Updates approved in the app are written here and installed by llmflow-update.
Environment=LLMFLOW_UPDATE_REQUEST_FILE=$UPDATE_REQUEST
# Secrets and overrides (LLMFLOW_*), kept out of config.yaml.
EnvironmentFile=-$ENV_FILE
$KEY_LINE
ExecStart=$PREFIX/bin/llmflow serve --config $CONFIG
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
# service still runs as $USER_NAME.
$CAP_LINE
# Hardening that leaves rootless containers working: they need user namespaces and
# mounts (so no RestrictNamespaces or SystemCallFilter), and the setuid helpers
# newuidmap/newgidmap to give containers their range of users (so no
# NoNewPrivileges, as with rootless Podman).
PrivateTmp=yes
ProtectSystem=full
ProtectHome=yes
ReadWritePaths=$PREFIX/data $PREFIX/home

[Install]
WantedBy=multi-user.target
EOF
		say "Wrote $UNIT"
		UNITS_CHANGED=1
	fi

	# The service user cannot replace its own binary. The app writes the approved
	# version to $UPDATE_REQUEST; this root unit installs it (newer releases only,
	# checked against the release's SHA-256) and restarts llmflow.
	if write_if_changed "$UPDATE_PATH" 0644 <<EOF; then
[Unit]
Description=Install llmflow updates approved in the app

[Path]
PathExists=$UPDATE_REQUEST
Unit=llmflow-update.service

[Install]
WantedBy=multi-user.target
EOF
		UNITS_CHANGED=1
	fi
	if write_if_changed "$UPDATE_UNIT" 0644 <<EOF; then
[Unit]
Description=Install an llmflow update approved in the app
After=network-online.target
Wants=network-online.target

[Service]
Type=oneshot
ExecStart=$PREFIX/bin/llmflow update --config $CONFIG --request $UPDATE_REQUEST --restart llmflow.service
NoNewPrivileges=yes
PrivateTmp=yes
ProtectSystem=full
ProtectHome=yes
EOF
		UNITS_CHANGED=1
	fi
	if [ "$UNITS_CHANGED" -eq 1 ]; then
		systemctl daemon-reload
		CHANGED=1
	fi
}

health() {
	local host port scheme=http settings
	# The settings in effect, as the service sees them (the env file can override).
	# Read the env file as VARIABLE=value lines, as systemd does, without running it.
	local -a vars=()
	local line
	if [ -f "$ENV_FILE" ]; then
		while IFS= read -r line || [ -n "$line" ]; do
			if [[ "$line" =~ ^[A-Za-z_][A-Za-z0-9_]*= ]]; then vars+=("$line"); fi
		done <"$ENV_FILE"
	fi
	settings="$(env "${vars[@]}" "$PREFIX/bin/llmflow" config show -o env --config "$CONFIG" 2>/dev/null)" || true
	host="$(sed -n 's/^LLMFLOW_ADDRESS=//p' <<<"$settings")"
	port="$(sed -n 's/^LLMFLOW_PORT=//p' <<<"$settings")"
	if [ -n "$(sed -n 's/^LLMFLOW_TLS_CERT_FILE=//p' <<<"$settings")" ]; then scheme=https; fi
	host="${host:-$ADDRESS}"
	port="${port:-$PORT}"
	if [ "$host" = 0.0.0.0 ] || [ "$host" = "::" ]; then host=127.0.0.1; fi
	for _ in $(seq 1 30); do
		if curl -fsSk "$scheme://$host:$port/api/v1/health" >/dev/null 2>&1; then
			say "llmflow is running: $scheme://$host:$port"
			cat <<EOF
    On a fresh install, open it to create the first administrator.

    Settings:  $CONFIG
    Secrets:   $ENV_FILE
    After editing either:  sudo $PREFIX/bin/llmflow config validate && sudo systemctl restart llmflow
    Logs:      journalctl -u llmflow -f
    Command:   llmflow (in new login shells; or $PREFIX/bin/llmflow)

    Back up $PREFIX/data and the master key; without the key the data cannot be read.
EOF
			if [ "$KEY_MODE" = encrypted ]; then
				echo "    The key is bound to this machine. Keep a copy: systemd-creds decrypt --name=master_key $KEY_ENC - > somewhere-safe"
			fi
			return 0
		fi
		sleep 1
	done
	warn "llmflow did not answer yet. Check: journalctl -u llmflow -n 50"
	return 1
}

main() {
	while [ $# -gt 0 ]; do
		case "$1" in
		--version) VERSION="${2:?}"; shift ;;
		--binary) BINARY="${2:?}"; shift ;;
		--address) ADDRESS="${2:?}"; shift ;;
		--port) PORT="${2:?}"; shift ;;
		--docker) DOCKER=1 ;;
		--public-ports) PUBLIC_PORTS=1 ;;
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
	[ "$(id -u)" -eq 0 ] || die "run as root (curl ... | sudo bash, or sudo ./install.sh)."
	command -v systemctl >/dev/null || die "systemd is required."
	trap cleanup EXIT

	if [ "$UNINSTALL" -eq 1 ]; then
		uninstall
		return
	fi

	# Run from a checkout or an unpacked release, a build next to the script wins
	# unless a version is asked for. Under "curl | bash" there is no script file.
	local src="${BASH_SOURCE[0]:-}"
	if [ -z "$BINARY" ] && [ "$VERSION" = latest ] && [ -n "$src" ] && [ -f "$src" ]; then
		local here c
		here="$(cd "$(dirname "$src")" && pwd)"
		for c in "$here/llmflow" "$here/../dist/llmflow"; do
			if [ -f "$c" ]; then BINARY="$c"; break; fi
		done
	fi
	[ -n "$BINARY" ] || download_release
	[ -f "$BINARY" ] || die "binary not found: $BINARY"

	if ! id "$USER_NAME" >/dev/null 2>&1; then
		say "Creating the system user $USER_NAME"
		useradd --system --user-group --home-dir "$PREFIX/home" --no-create-home \
			--shell /usr/sbin/nologin --comment "llmflow service" "$USER_NAME"
		CHANGED=1
	fi
	install -d -m 0755 -o root -g root "$PREFIX" "$PREFIX/bin"
	install -d -m 0750 -o "$USER_NAME" -g "$USER_NAME" "$PREFIX/data" "$PREFIX/home" "$PREFIX/data/update"
	if [ "$DOCKER" -eq 1 ]; then
		getent group docker >/dev/null || die "--docker given but there is no docker group (is Docker installed?)."
		if ! id -nG "$USER_NAME" | grep -qw docker; then
			usermod -aG docker "$USER_NAME"
			CHANGED=1
		fi
	fi

	install_binary
	path
	write_config
	master_key
	apparmor
	userranges
	units

	systemctl enable --now llmflow-update.path >/dev/null 2>&1 ||
		warn "could not start llmflow-update.path; updates approved in the app will not install."
	if [ "$START" -eq 0 ]; then
		say "Installed. Start it with: systemctl enable --now llmflow"
		return
	fi
	systemctl enable llmflow.service >/dev/null 2>&1
	if [ "$CHANGED" -eq 1 ] || ! systemctl is-active --quiet llmflow.service; then
		say "Starting llmflow"
		systemctl restart llmflow.service
	else
		say "Nothing changed; llmflow keeps running."
	fi
	health
}

main "$@"
