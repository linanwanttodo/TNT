#!/usr/bin/env bash
# Builds the Go CLI and assembles a self-contained release tarball:
#   tnt-cli-v<version>-<platform>-<arch>.tar.gz
# Layout: package/bin/tnt and package/.tnt (skills + manual payload).
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
VERSION="${VERSION:-$(git -C "$ROOT" describe --tags --always 2>/dev/null | sed 's/^v//')}"
[ -n "$VERSION" ] || VERSION="0.0.1"
GOOS="${GOOS:-$(go env GOOS)}"
GOARCH="${GOARCH:-$(go env GOARCH)}"
case "$GOOS" in
    linux) PLATFORM="linux" ;;
    darwin) PLATFORM="darwin" ;;
    windows) PLATFORM="win32" ;;
    *) PLATFORM="$GOOS" ;;
esac
case "$GOARCH" in
    amd64) ARCH="x64" ;;
    arm64) ARCH="arm64" ;;
    arm) ARCH="armv7l" ;;
    *) ARCH="$GOARCH" ;;
esac
ASSET="tnt-cli-v${VERSION}-${PLATFORM}-${ARCH}.tar.gz"
STAGING="$(mktemp -d)"
trap 'rm -rf "$STAGING"' EXIT
mkdir -p "$STAGING/package/bin" "$STAGING/package/.tnt"

echo "==> Building TNT CLI v${VERSION} (${GOOS}/${GOARCH})"
(cd "$ROOT" && GOOS="$GOOS" GOARCH="$GOARCH" go build -ldflags "-X github.com/linanwanttodo/TNT/internal/version.Version=${VERSION}" -o "$STAGING/package/bin/tnt" ./cmd/tnt)
if [ "$GOOS" = "windows" ]; then
    mv "$STAGING/package/bin/tnt" "$STAGING/package/bin/tnt.exe"
fi
cp -R "$ROOT/.tnt/." "$STAGING/package/.tnt/"
tar -czf "$ASSET" -C "$STAGING" package
if command -v sha256sum &>/dev/null; then
    sha256sum "$ASSET" > "$ASSET.sha256"
elif command -v shasum &>/dev/null; then
    shasum -a 256 "$ASSET" > "$ASSET.sha256"
fi
ls -lh "$ASSET" "$ASSET.sha256" 2>/dev/null || ls -lh "$ASSET"
echo "==> Upload with: gh release upload v${VERSION} ${ASSET} ${ASSET}.sha256 scripts/install.sh --clobber"
