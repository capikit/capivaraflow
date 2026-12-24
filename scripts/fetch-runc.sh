#!/bin/sh
# Puts the official runc binaries of the pinned version where the build embeds
# them (internal/runc/bin, git-ignored). internal/runc/SHA256SUMS says what
# they must be: a file that differs is refused.
#
# --update takes the version in internal/runc/upstream/go.mod, which Dependabot
# raises: it checks the list of sums against the maintainers' keys (gpg) and
# writes VERSION and SHA256SUMS. Then run the engine's tests and commit.
set -eu
cd "$(dirname "$0")/../internal/runc"
site=https://github.com/opencontainers/runc/releases/download
if [ "${1:-}" = --update ]; then
	version=$(sed -n 's/^require github.com\/opencontainers\/runc //p' upstream/go.mod)
	work=$(mktemp -d)
	curl -fsSL -o "$work/sums" "$site/$version/runc.sha256sum"
	curl -fsSL -o "$work/keys" "https://raw.githubusercontent.com/opencontainers/runc/$version/runc.keyring"
	gpg --homedir "$work" --quiet --import "$work/keys" 2>/dev/null || true
	gpg --homedir "$work" --quiet --output "$work/checked" --decrypt "$work/sums"
	grep -E ' runc\.(amd64|arm64)$' "$work/checked" >SHA256SUMS
	echo "$version" >VERSION
fi
version=$(cat VERSION)
mkdir -p bin
# Kept compressed (scripts/pack). What is inside must be the pinned version.
packed() {
	while read -r sum file; do
		[ -f "bin/$file.gz" ] && [ ! -e "bin/$file" ] &&
			[ "$(gzip -dc "bin/$file.gz" | sha256sum | cut -d ' ' -f 1)" = "$sum" ] || return 1
	done <SHA256SUMS
}
if packed; then
	exit 0
fi
for arch in amd64 arm64; do
	curl -fsSL --retry 3 -o "bin/runc.$arch" "$site/$version/runc.$arch"
done
(cd bin && sha256sum -c ../SHA256SUMS) || {
	echo "the runc binaries are not the ones in internal/runc/SHA256SUMS" >&2
	exit 1
}
(cd ../.. && go run ./scripts/pack internal/runc/bin/runc.amd64 internal/runc/bin/runc.arm64)
