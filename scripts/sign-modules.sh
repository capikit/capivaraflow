#!/bin/sh
# Publishes the official modules of main: packs them here, signs their list
# with the release key and uploads everything to the "modules" release. Servers
# take a new version of a module only after this. Usage: scripts/sign-modules.sh
#
# The release is marked as a pre-release and never as the latest one, so it is
# not taken for a version of capivaraflow. A package published once is never
# replaced: its version is in lists already signed, and servers may go back to it.
set -eu
tag=modules
cd "$(git rev-parse --show-toplevel)"
root="$PWD"
work="$(mktemp -d)"
trap 'cd "$root"; git worktree remove --force "$work/src" 2>/dev/null || true; rm -rf "$work"' EXIT
trap 'exit 130' INT TERM # so that Ctrl+C cleans up too
git fetch -q origin main
git worktree add -q --detach "$work/src" origin/main
cd "$work/src"
mkdir "$work/out" "$work/now"
go run ./scripts/modules pack "$work/out"
serial() { grep -a -o '"serial":[0-9]*' "$1" | head -n 1 | cut -d: -f2; }
new="$(serial "$work/out/catalog.json")"
old=0
if assets="$(gh release view "$tag" --json assets --jq '.assets[].name' 2>/dev/null)"; then
	if printf '%s\n' "$assets" | grep -qx catalog.signed; then
		gh release download "$tag" --pattern catalog.signed --dir "$work/now"
		old="$(serial "$work/now/catalog.signed")"
	fi
else
	assets=""
	gh release create "$tag" --prerelease --latest=false --target "$(git rev-parse HEAD)" --title "Official modules" \
		--notes "The official modules and their signed list. Servers download them from here; this is not a version of capivaraflow."
fi
if [ "$new" -le "$old" ]; then
	echo "List $old is already published: there is nothing to sign."
	exit 0
fi
cd "$root"
(cd "$work/src" && CAPIVARAFLOW_RELEASE_KEY="${CAPIVARAFLOW_RELEASE_KEY:-}" go run ./scripts/release-sign modules "$work/out/catalog.json")
cd "$work/out"
set --
for f in *.zip; do
	printf '%s\n' "$assets" | grep -qx "$f" || set -- "$@" "$f"
done
# The packages first: the list must never name one that is not there.
[ $# -eq 0 ] || gh release upload "$tag" "$@" --repo "$(cd "$root" && gh repo view --json nameWithOwner --jq .nameWithOwner)"
cd "$root"
gh release upload "$tag" "$work/out/catalog.signed" --clobber
echo "List $new is published: servers see it within 12 hours, or now with \"Reload modules\"."
