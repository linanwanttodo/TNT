#!/usr/bin/env bash
# Builds the working tree and installs it as `tnt` without a release download.
#   bash scripts/install-local.sh [--no-build]
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
TNT_HOME="${TNT_GLOBAL_DIR:-$HOME/.tnt}"
INSTALL_DIR="${TNT_CLI_HOME:-$TNT_HOME/cli}"
BIN_DIR="${TNT_CLI_BIN_DIR:-$HOME/.local/bin}"
CLI_COMMAND="tnt"
VERSION="${VERSION:-0.0.1}"
BUILD=1

for arg in "$@"; do
    case "$arg" in
        --no-build) BUILD=0 ;;
        *)
            echo "Unknown argument: $arg" >&2
            echo "Usage: bash scripts/install-local.sh [--no-build]" >&2
            exit 2
            ;;
    esac
done

STAGING="$(mktemp -d)"
trap 'rm -rf "$STAGING"' EXIT
mkdir -p "$STAGING/package/bin" "$STAGING/package/.tnt"

if [ "$BUILD" = 1 ]; then
    echo "==> Building TNT CLI"
    (cd "$ROOT" && go build -ldflags "-X github.com/linanwanttodo/TNT/internal/version.Version=${VERSION}" -o "$STAGING/package/bin/$CLI_COMMAND" ./cmd/tnt)
else
    if [ ! -f "$ROOT/bin/$CLI_COMMAND" ]; then
        echo "Error: bin/$CLI_COMMAND not found; run without --no-build." >&2
        exit 1
    fi
    cp "$ROOT/bin/$CLI_COMMAND" "$STAGING/package/bin/$CLI_COMMAND"
fi
cp -R "$ROOT/.tnt/." "$STAGING/package/.tnt/"
chmod +x "$STAGING/package/bin/$CLI_COMMAND"

echo "==> Installing to $INSTALL_DIR"
rm -rf "$INSTALL_DIR"
mkdir -p "$INSTALL_DIR" "$BIN_DIR"
cp -R "$STAGING/package" "$INSTALL_DIR/package"
ln -sfn "$INSTALL_DIR/package/bin/$CLI_COMMAND" "$BIN_DIR/$CLI_COMMAND"
mkdir -p "$TNT_HOME"
cp -R "$INSTALL_DIR/package/.tnt/." "$TNT_HOME/"
"$BIN_DIR/$CLI_COMMAND" --version >/dev/null
echo "==> TNT CLI v$VERSION installed"
echo "    binary:  $BIN_DIR/$CLI_COMMAND -> $INSTALL_DIR/package/bin/$CLI_COMMAND"
echo "    payload: $TNT_HOME (skills and manual)"
echo "If your shell hashed the old path, run: hash -r"
