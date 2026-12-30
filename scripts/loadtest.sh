#!/usr/bin/env bash
# 文件说明：一键在本机启动服务端并运行 WebSocket 压测。
# 默认使用 1000 个客户端，适合笔记本；压测 10k 客户端时请先提高 ulimit 与内存。
# 用法示例：
#   ./scripts/loadtest.sh
#   CLIENTS=10000 HOLD=5s ./scripts/loadtest.sh
#   CLIENTS=500 MSG_PROB=0.1 ./scripts/loadtest.sh -timeout 90s
set -euo pipefail

# 切换到 go 模块根目录，保证 go build 与相对路径正确。
cd "$(dirname "$0")/.."

CLIENTS="${CLIENTS:-1000}"
PORT="${PORT:-8787}"
HOLD="${HOLD:-3s}"
MSG_PROB="${MSG_PROB:-0.05}"
RAMP="${RAMP:-0s}"

# 尽量把当前 shell 的 FD 上限提升到硬上限；失败也不影响小规模运行。
ulimit -n 65536 2>/dev/null || true

BIN_DIR="$(mktemp -d)"
DATA_DIR="$(mktemp -d)"
SERVER_PID=""
cleanup() {
  if [[ -n "$SERVER_PID" ]] && kill -0 "$SERVER_PID" 2>/dev/null; then
    kill "$SERVER_PID" 2>/dev/null || true
    wait "$SERVER_PID" 2>/dev/null || true
  fi
  rm -rf "$BIN_DIR" "$DATA_DIR"
}
trap cleanup EXIT

# 编译服务端与压测工具（禁用缓存以反映当前源码）。
go build -o "$BIN_DIR/server" ./cmd/tnt-server
go build -o "$BIN_DIR/bench" ./cmd/tnt-bench

# 以临时数据目录启动服务端，避免污染仓库中的 data/。
# 压测会瞬间建立大量 WebSocket 连接，放宽公共限流器的速率与突发容量。
BAREZEN_DATA_DIR="$DATA_DIR" BAREZEN_LOG_LEVEL=error \
  BAREZEN_RATE_LIMIT="${BAREZEN_RATE_LIMIT:-600000}" \
  BAREZEN_RATE_LIMIT_BURST="${BAREZEN_RATE_LIMIT_BURST:-20000}" \
  "$BIN_DIR/server" -addr "127.0.0.1:$PORT" >"$BIN_DIR/server.log" 2>&1 &
SERVER_PID=$!

# 等待 /health 就绪（最多约 10 秒）。
READY=0
for _ in $(seq 1 100); do
  if curl -fsS "http://127.0.0.1:$PORT/health" >/dev/null 2>&1; then
    READY=1
    break
  fi
  if ! kill -0 "$SERVER_PID" 2>/dev/null; then
    break
  fi
  sleep 0.1
done
if [[ "$READY" != "1" ]]; then
  echo "服务端启动失败，日志如下：" >&2
  cat "$BIN_DIR/server.log" >&2 || true
  exit 1
fi

# 运行压测；额外参数可透传给 bench（例如 -timeout 90s）。
"$BIN_DIR/bench" \
  -url "ws://127.0.0.1:$PORT/ws" \
  -clients "$CLIENTS" \
  -hold "$HOLD" \
  -msg-prob "$MSG_PROB" \
  -ramp "$RAMP" \
  "$@"

echo
echo "提示：压测 10k 客户端前请执行 ulimit -n 65536，并留出足够内存与端口。"
