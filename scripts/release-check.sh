#!/bin/sh
# Checks a published release before it is signed: builds the same version here
# and compares it with what GitHub published. scripts/sign-release.sh runs it,
# after the key is open, so nobody waits to type the password.
# Usage: scripts/release-check.sh VERSION FOLDER (SHA256SUMS is left in it)
set -eu
v="$1"
work="$2"
git fetch -q origin tag "$v"
git worktree add -q --detach "$work/src" "$v"
# What gh prints goes to a file: on a terminal it first asks for its colours.
gh release download "$v" --pattern SHA256SUMS --dir "$work" >"$work/log" 2>&1 || { cat "$work/log" >&2; exit 1; }
# A server that updates downloads its modules: their list has to be out first.
if [ -f "$work/src/modules/versions.json" ]; then
	serial() { grep -a -o '"serial": *[0-9]*' "$1" | head -n 1 | grep -o '[0-9]*$'; }
	gh release download modules --pattern catalog.signed --dir "$work" >"$work/log" 2>&1 || true
	if [ ! -f "$work/catalog.signed" ] || [ "$(serial "$work/catalog.signed")" -lt "$(serial "$work/src/modules/versions.json")" ]; then
		echo "The modules of $v are not published yet: run make sign-modules first." >&2
		exit 1
	fi
fi
echo "Building $v to compare it with what GitHub published..."
cd "$work/src"
GOTOOLCHAIN="go$(sed -n 's/^go //p' go.mod)"
export GOTOOLCHAIN
# The interface and the download of runc do not need each other.
make runc >"$work/log-runc" 2>&1 &
runc=$!
make web >"$work/log" 2>&1 || { wait "$runc" || true; tail -n 20 "$work/log" >&2; exit 1; }
wait "$runc" || { tail -n 20 "$work/log-runc" >&2; exit 1; }
make release VERSION="$v" >"$work/log" 2>&1 || { tail -n 20 "$work/log" >&2; exit 1; }
if ! cmp -s "$work/SHA256SUMS" dist/release/SHA256SUMS; then
	echo "The published files are not the ones this source builds: not signing." >&2
	diff "$work/SHA256SUMS" dist/release/SHA256SUMS >&2 || true
	exit 1
fi
echo "They are the same."
