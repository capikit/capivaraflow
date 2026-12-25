#!/bin/sh
# Signs a published release: asks for the key's password, builds the same
# version here, checks that GitHub published exactly the same files
# (scripts/release-check.sh), signs their sums and uploads the signature.
# Servers take the release only after this. Usage: scripts/sign-release.sh v1.2.3
set -eu
v="${1:?version, such as v1.2.3}"
cd "$(git rev-parse --show-toplevel)"
root="$PWD"
work="$(mktemp -d)"
trap 'cd "$root"; git worktree remove --force "$work/src" 2>/dev/null || true; rm -rf "$work"' EXIT
trap 'exit 130' INT TERM # so that Ctrl+C cleans up too
go run ./scripts/release-sign sign "$v" "$work/SHA256SUMS" -- scripts/release-check.sh "$v" "$work"
gh release upload "$v" "$work/SHA256SUMS.minisig" --clobber
# From now on it is the latest one, which the installer takes.
case "$v" in *-*) ;; *) gh release edit "$v" --prerelease=false --latest ;; esac
echo "$v is signed: servers can install it."
