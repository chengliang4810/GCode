#!/bin/sh
set -eu
cd "$(dirname -- "$0")/.."
export CGO_ENABLED=0 NO_COLOR=1 GOWORK=off
platforms=darwin/amd64,darwin/arm64,darwin/universal
case "$#:${1:-}" in
    0:) ;;
    1:--local) unset MYGO_UPDATER_PRIVATE_KEY ;;
    *) echo "Usage: sh scripts/build-macos.sh [--local]" >&2; exit 2 ;;
esac
MYGO_LDFLAGS=$(go run ./scripts/check-framework.go -ldflags)
export MYGO_LDFLAGS
if [ "$#" -eq 0 ]; then
    if [ -z "${MYGO_UPDATER_PRIVATE_KEY:-}" ]; then
        key=${GCODE_UPDATE_PRIVATE_KEY_FILE:-"$HOME/.gcode/update-keys/mygo-update.key"}
        [ -f "$key" ] || { echo "Missing release signing key. See docs/updates.md or use --local." >&2; exit 1; }
        MYGO_UPDATER_PRIVATE_KEY=$(cat "$key")
        export MYGO_UPDATER_PRIVATE_KEY
    fi
    go run ./scripts/check-updates.go -check-key
fi
go tool mygo build -platform "$platforms" -o build -skip-notarize
unset MYGO_UPDATER_PRIVATE_KEY
go run ./scripts/verify-package -root build -targets "$platforms"
if [ "$#" -eq 0 ]; then
    go run ./scripts/check-updates.go -root build -targets "$platforms"
fi
