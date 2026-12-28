#!/bin/sh
# Starts a throwaway capivaraflow for the browser tests: a fresh data folder,
# a throwaway master key and one administrator. Used by playwright.config.ts;
# never point it at a real data folder.
set -eu
BIN=${CAPI_BIN:?set CAPI_BIN to a built capi binary}
DIR=$(mktemp -d "${TMPDIR:-/tmp}/capi-e2e-XXXXXX")
trap 'rm -rf "$DIR" "${TMPDIR:-/tmp}/capi-e2e-${E2E_PORT:-7891}.dir"' EXIT INT TERM
# module-folder.spec.ts puts a module in this folder.
mkdir -p "$DIR/data"
echo "$DIR/data" > "${TMPDIR:-/tmp}/capi-e2e-${E2E_PORT:-7891}.dir"
export CAPIVARAFLOW_DATA_DIR="$DIR/data"
export CAPIVARAFLOW_PORT="${E2E_PORT:-7891}"
# chat-scroll.spec.ts plays an AI provider at this address; 127.0.0.1 stays refused.
export CAPIVARAFLOW_OUTBOUND_ALLOW="127.0.0.2/32"
# The people of the tests (fixtures.ts, member) come from addresses of their own.
export CAPIVARAFLOW_TRUSTED_PROXIES="127.0.0.1,::1"
# The official modules of this very source, signed with a key made now.
(cd ../../.. && go run ./scripts/modules dev "$DIR/modules" > "$DIR/modules.env")
. "$DIR/modules.env"
"$BIN" local keygen > "$DIR/master.key"
chmod 600 "$DIR/master.key"
export CAPIVARAFLOW_MASTER_KEY_FILE="$DIR/master.key"
CAPIVARAFLOW_NEW_PASSWORD="${E2E_PASSWORD:?}" "$BIN" local user create --admin --email "${E2E_EMAIL:?}" --name "Test person" >/dev/null
"$BIN" local run
