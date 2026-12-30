#!/usr/bin/env bash
# 发布脚本：编译服务端二进制并写入 SHA256SUMS 校验文件。
# 桌面宿主已移除，发布产物只剩服务端可执行文件。
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
source "$ROOT/deploy/common.sh"

DIST="${DIST:-$ROOT/dist}"
GOOS="${GOOS:-linux}"
GOARCH="${GOARCH:-amd64}"
VERSION="$(bz_version "$ROOT")"
# 统一导出给构建步骤，保证版本与输出目录一致
export VERSION GOOS GOARCH

mkdir -p "$DIST"
echo "[release] 版本 ${VERSION} (${GOOS}/${GOARCH})"

# 1. 编译服务端二进制
cd "$ROOT/go"
GOOS="$GOOS" GOARCH="$GOARCH" go build -o "$DIST/tnt-server" ./cmd/server

# 2. 写入校验和
(
  cd "$DIST"
  sha256sum tnt-server > SHA256SUMS
)

echo "[release] 产物位于 $DIST"
ls -lh "$DIST/tnt-server" "$DIST/SHA256SUMS"
