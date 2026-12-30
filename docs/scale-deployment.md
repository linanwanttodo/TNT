# 高并发部署指南：HTTP/WebSocket 调优、Nginx 负载均衡与 systemd

本文说明如何把 TNT 服务端部署在高并发场景下：Go 进程内置的
HTTP/WebSocket 保护参数、Nginx 反向代理与负载均衡配置，以及 systemd
单元中的文件句柄上限（`LimitNOFILE`）。桌面端（`go/cmd/desktop`）使用
同样的 HTTP/WebSocket 调优参数，本文的服务器部分主要针对
`go/cmd/server`。

## 1. 服务端内置调优

服务端启动时通过 `newHTTPServer` 创建 `http.Server`（见
`go/cmd/server/scale.go`），默认参数如下：

| 参数 | 默认值 | 作用 |
| --- | --- | --- |
| `ReadHeaderTimeout` | 10s | 读取请求头的最长时间，缓解 Slowloris 慢速攻击 |
| `ReadTimeout` | 120s | 读取完整请求（含上传）的最长时间 |
| `WriteTimeout` | 120s | 写出响应（含大附件下载）的最长时间 |
| `IdleTimeout` | 120s | keep-alive 空闲连接回收时间 |
| `MaxHeaderBytes` | 1 MiB | 请求头总大小上限 |
| keep-alive | 启用 | 复用 TCP 连接，减少握手开销 |

WebSocket（`/ws`）相关参数：

- **压缩**：升级器开启 `EnableCompression`，与客户端协商
  `permessage-deflate`，显著降低大消息带宽消耗。
- **读取上限**：单条消息硬上限 32 MiB（容忍附件 base64 负载），普通
  业务消息 256 KiB 以上返回 JSON-RPC 错误。
- **写超时**：每条消息写入前刷新 10s 写超时，慢客户端不会阻塞广播循环。
- **全局连接预算**：进程级并发 WebSocket 连接上限，默认 4096，可用环境
  变量 `BAREZEN_MAX_WS_CONNS` 覆盖。预算耗尽时升级前返回
  `503 Service Unavailable` 与 `Retry-After: 5`，属于可重试的优雅拒绝，
  不会直接断开已有连接。

桌面端的 `/ws`（上游代理或本地 Hub）与 `/ws/terminal` 共用同一套连接
预算逻辑（环境变量同为 `BAREZEN_MAX_WS_CONNS`）。

## 2. Nginx 负载均衡配置

示例配置位于 [`deploy/nginx.conf`](../deploy/nginx.conf)，特点：

- `upstream` 使用 `least_conn` 负载均衡，并配置 `keepalive 64` 上游长
  连接池；
- 通过 `map $http_upgrade $connection_upgrade` 仅在 WebSocket 升级请求
  上发送 `Connection: upgrade`，普通请求不发送 `Connection` 头，确保
  upstream keepalive 生效；
- `/ws` 单独放宽 `proxy_read_timeout` / `proxy_send_timeout` 到 1 小时
  并关闭缓冲，其余接口使用 120s 超时。

安装与校验：

```bash
sudo cp deploy/nginx.conf /etc/nginx/conf.d/tnt.conf
# 按实际域名与后端实例修改 server_name 与 upstream server 列表
sudo nginx -t
sudo systemctl reload nginx
```

若需要多实例负载均衡，在 `upstream barezen_link` 中追加多个 `server`
条目即可；所有实例共享同一数据目录时请先确认 SQLite 存储未被多进程同时
写入，否则应为每个实例配置独立的 `BAREZEN_DATA_DIR`。

## 3. systemd 部署与 LimitNOFILE

示例单元位于 [`deploy/tnt-server.service`](../deploy/tnt-server.service)。
高并发 WebSocket 场景下每个连接都会占用一个文件描述符，因此必须显式
提升 `LimitNOFILE`（systemd 默认值通常只有 1024，远小于默认的 4096 连接
预算）：

```ini
[Service]
# 至少为 BAREZEN_MAX_WS_CONNS 的 4 倍：客户端连接 + 上游连接 + 静态文件等
LimitNOFILE=65536
LimitNPROC=8192
Environment=BAREZEN_MAX_WS_CONNS=4096
```

安装步骤：

```bash
sudo useradd --system --home /var/lib/tnt --shell /usr/sbin/nologin barezen
sudo install -d -m 750 -o barezen -g barezen /opt/tnt /var/lib/tnt
sudo install -m 755 dist/tnt-server /opt/tnt/tnt-server

sudo cp deploy/tnt-server.service /etc/systemd/system/tnt.service
sudo systemctl daemon-reload
sudo systemctl enable --now tnt
sudo systemctl status tnt
```

同时建议调整内核参数，确保系统级连接队列与文件句柄上限足够：

```bash
# /etc/sysctl.d/99-tnt.conf
fs.file-max = 1048576
net.core.somaxconn = 4096
net.ipv4.tcp_max_syn_backlog = 4096
net.ipv4.ip_local_port_range = 10240 65000
```

```bash
sudo sysctl --system
```

如需通过 `systemctl edit tnt` 临时覆盖，请确认修改的
`LimitNOFILE` 已经写入 `[Service]` 段并执行 `daemon-reload`。

## 4. 验证

```bash
# 确认服务端进程实际生效的句柄上限
systemctl show tnt -p LimitNOFILE
cat /proc/$(systemctl show -p MainPID --value tnt)/limits | grep -i "open files"

# 经 Nginx 的健康检查与 WebSocket 升级
curl -sS http://link.example.com/health
curl -sS -o /dev/null -w '%{http_code}\n' \
  -H 'Connection: Upgrade' -H 'Upgrade: websocket' \
  -H 'Sec-WebSocket-Version: 13' \
  -H 'Sec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==' \
  http://link.example.com/ws          # 未带 token 时应返回 401 而非 502

# 查看连接数与拒绝情况（服务端 /metrics 与日志）
curl -sS http://127.0.0.1:8787/metrics | grep ws_connections_total
journalctl -u tnt -f | grep "connection budget exhausted"

# 压力验证：将预算调小后观察是否返回 503 + Retry-After
BAREZEN_MAX_WS_CONNS=1 ./tnt-server -addr 127.0.0.1:8787
websocat ws://127.0.0.1:8787/ws &
websocat ws://127.0.0.1:8787/ws   # 应看到 503 与 Retry-After
```

## 5. 参数调优建议

| 场景 | 建议 |
| --- | --- |
| 单机数万长连接 | 将 `LimitNOFILE` 提升至 262144，并同步调高 `BAREZEN_MAX_WS_CONNS` |
| 多实例水平扩展 | 使用 Nginx `least_conn` + 各自独立的 `BAREZEN_DATA_DIR`，或改用共享存储方案 |
| 客户端频繁重连 | 保留 503 的 `Retry-After` 语义，在客户端加入带抖动的指数退避 |
| 大附件上传/下载 | 根据平均带宽适当提高 Nginx 的 `client_body_timeout`/`proxy_read_timeout` 与后端 `ReadTimeout`/`WriteTimeout` |
