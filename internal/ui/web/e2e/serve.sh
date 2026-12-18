#!/bin/sh
# Starts a throwaway capivaraflow for the browser tests: a fresh data folder,
# a throwaway master key and one administrator. Used by playwright.config.ts;
# never point it at a real data folder.
set -eu
BIN=${CAPI_BIN:?set CAPI_BIN to a built capivaraflow binary}
DIR=$(mktemp -d "${TMPDIR:-/tmp}/capi-e2e-XXXXXX")
trap 'rm -rf "$DIR"' EXIT INT TERM
export CAPIVARAFLOW_DATA_DIR="$DIR/data"
export CAPIVARAFLOW_PORT="${E2E_PORT:-7891}"
"$BIN" server keygen > "$DIR/master.key"
chmod 600 "$DIR/master.key"
export CAPIVARAFLOW_MASTER_KEY_FILE="$DIR/master.key"
CAPIVARAFLOW_NEW_PASSWORD="${E2E_PASSWORD:?}" "$BIN" server users create --admin --email "${E2E_EMAIL:?}" --name "Test person" >/dev/null
"$BIN" server start
