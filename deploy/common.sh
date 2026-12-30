#!/usr/bin/env bash
# 共享函数：统一解析版本号与 Debian 架构名，供构建、打包和发布脚本 source 使用。

# 归一化版本号：优先使用环境变量 VERSION，其次 git describe 标签，均不可用时回退 0.1.0。
# 结果保证以数字开头，可直接用于 Debian/control 的 Version 字段。
bz_version() {
  local root="$1" raw
  if [[ -n "${VERSION:-}" ]]; then
    raw="$VERSION"
  else
    raw="$(git -C "$root" describe --tags --dirty 2>/dev/null || true)"
    [[ -n "$raw" ]] || raw="0.1.0"
  fi
  # 去掉 git 标签常见的 v 前缀，并把路径分隔符等非法字符替换掉
  raw="${raw#v}"
  raw="${raw//\//~}"
  raw="${raw// /-}"
  if [[ ! "$raw" =~ ^[0-9] ]]; then
    raw="0.1.0+${raw}"
  fi
  printf '%s\n' "$raw"
}

# 将 Go 的 GOARCH 映射为 Debian 架构名
bz_deb_arch() {
  case "${1:-amd64}" in
    amd64) echo amd64 ;;
    arm64) echo arm64 ;;
    386)   echo i386 ;;
    arm)   echo armhf ;;
    *)     echo "${1:-amd64}" ;;
  esac
}
