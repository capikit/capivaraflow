#!/bin/sh
# Signs a published release: builds the same version here, checks that GitHub
# published exactly the same files, signs their sums and uploads the signature.
# Servers take the release only after this. Usage: scripts/sign-release.sh v1.2.3
set -eu
v="${1:?version, such as v1.2.3}"
cd "$(git rev-parse --show-toplevel)"
root="$PWD"
work="$(mktemp -d)"
trap 'cd "$root"; git worktree remove --force "$work/src" 2>/dev/null || true; rm -rf "$work"' EXIT
git fetch -q origin tag "$v"
git worktree add -q --detach "$work/src" "$v"
gh release download "$v" --pattern SHA256SUMS --dir "$work"
# A server that updates downloads its modules: their list has to be out first.
if [ -f "$work/src/modules/versions.json" ]; then
	serial() { grep -a -o '"serial": *[0-9]*' "$1" | head -n 1 | grep -o '[0-9]*$'; }
	gh release download modules --pattern catalog.signed --dir "$work" || true
	if [ ! -f "$work/catalog.signed" ] || [ "$(serial "$work/catalog.signed")" -lt "$(serial "$work/src/modules/versions.json")" ]; then
		echo "The modules of $v are not published yet: run make sign-modules first." >&2
		exit 1
	fi
fi
echo "Building $v to compare it with what GitHub published..."
(
	cd "$work/src"
	go="$(sed -n 's/^go //p' go.mod)"
	export GOTOOLCHAIN="go$go"
	make web >"$work/log" 2>&1 && make release VERSION="$v" >>"$work/log" 2>&1
) || { tail -n 20 "$work/log"; exit 1; }
if ! cmp -s "$work/SHA256SUMS" "$work/src/dist/release/SHA256SUMS"; then
	echo "The published files are not the ones this source builds: not signing." >&2
	diff "$work/SHA256SUMS" "$work/src/dist/release/SHA256SUMS" >&2 || true
	exit 1
fi
echo "They are the same."
cd "$root"
go run ./scripts/release-sign sign "$v" "$work/SHA256SUMS"
gh release upload "$v" "$work/SHA256SUMS.minisig" --clobber
# From now on it is the latest one, which the installer takes.
case "$v" in *-*) ;; *) gh release edit "$v" --prerelease=false --latest ;; esac
echo "$v is signed: servers can install it."
