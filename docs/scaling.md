# 扩容与运维指南（Scaling & Operations）

本文面向「单机可用」之后的阶段，说明如何把 TNT 服务端
（`go/cmd/server`）扩展到**数万并发 WebSocket 连接**，并给出上线前的检查清单。
阅读前请先看 [architecture.md](architecture.md)（组件与数据目录）和
[https-deployment.md](https-deployment.md)（TLS / Cloudflare / systemd 单机部署）。

## 0. 现状与目标：先看清差距

当前代码是**单实例**设计，下表中的「现状」指 `master` 上实际存在的实现，
「目标」是水平扩容前必须落地的改造。本文中的架构图、容量数字和限流策略都按目标形态描述；
标有「需改造」的条目在代码中目前**并不存在**。

| 维度 | 现状（已实现） | 水平扩容目标（需改造） |
| --- | --- | --- |
| 进程模型 | 单个 Go 二进制，`-addr` 监听，默认 `127.0.0.1:8787` | 无状态多实例，前置 nginx，按连接数水平扩 |
| WebSocket | `/ws`，连接、订阅和事件日志都在进程内存（`internal/hub`） | 每个实例持有本机连接；事件跨实例扇出 |
| 会话/用户存储 | SQLite（`BAREZEN_DATA_DIR`）+ 兼容用 JSON / JSONL 文件 | PostgreSQL 作为权威存储，实例不再本地落盘 |
| 跨实例广播 | 无 | Redis pub/sub（+ 持久事件日志做补发） |
| 限流 | 进程内按 IP 令牌桶，只包公共端点 | Redis 共享计数 + 消息级/用户级限流 + 网关层限流 |
| 优雅关闭 | 无（`http.ListenAndServe`，收到信号直接退出） | `SIGTERM` 排空连接与进行中的回合 |
| 监控 | 每进程一个 `/metrics`（Prometheus 文本），`/metrics` 目前未鉴权 | 各实例被抓取，网关/Redis/Postgres 一并接入 |
| 附件 | 数据目录内存放 | 对象存储或共享卷 |
| 自动化调度 | 进程内 cron（`automations.Service.Start`） | 单主（leader 锁）或独立 scheduler 进程 |

> 结论：**在完成第 1 节的存储与广播改造之前，不要直接起多个实例。**
> 多个进程各自持有 SQLite 和内存会话，会出现同一会话在不同实例上状态不一致、
> 事件只能发给本机连接、限流额度按实例数翻倍等问题。

## 1. 水平扩容架构

```mermaid
flowchart LR
  Client["Android / Desktop 客户端"] -->|wss://link.example.com| CF["Cloudflare（可选）"]
  CF --> NGINX["nginx<br/>TLS 终止 · WebSocket 升级 · 限流 · 真实 IP"]
  NGINX -->|least_conn| S1["Instance 1<br/>Go server"]
  NGINX --> S2["Instance 2<br/>Go server"]
  NGINX --> S3["Instance N<br/>Go server"]
  S1 <-->|SUB / PUB| R[("Redis<br/>事件扇出 · 限流 · 在线状态")]
  S2 <-->|SUB / PUB| R
  S3 <-->|SUB / PUB| R
  S1 --> PG[("PostgreSQL<br/>用户 · 会话 · 回合 · 事件日志 · 自动化")]
  S2 --> PG
  S3 --> PG
  S1 --> OSS[("对象存储 / 共享卷<br/>附件与工作区快照")]
  S2 --> OSS
  S3 --> OSS
  Worker["Turn runner / ACP 子进程<br/>归属到某个实例"] -.-> PG
```

### 1.1 请求路径

1. **nginx** 终止 TLS（后端只监听内网/`127.0.0.1`，不再设置 `BAREZEN_TLS_CERT/KEY`），
   对 `/ws` 做 WebSocket 升级，对 `/api/*` 做普通反代；`/metrics` 只允许监控网段访问。
2. **任一实例**都能接收任意用户的 `/ws` 与 REST 请求。实例不保存「只有我知道」的状态：
   读写都走 PostgreSQL，事件经 Redis 发布，任何实例拿到请求结果都一致。
3. **Redis pub/sub** 负责把事件送到持有目标连接的实例。建议按接收方分频道，
   而不是全局广播：

   | 频道 | 订阅者 | 用途 |
   | --- | --- | --- |
   | `bz:evt:session:<sessionId>` | 本机已打开该会话的客户端所在实例 | 回合更新、工具调用、审批请求 |
   | `bz:evt:user:<email>` | 本机有该用户连接的实例 | 会话列表变化、自动化完成、推送通知 |
   | `bz:presence:<user>` | 需要在线状态的实例 | 在线设备/实例计数（可放 Redis Hash 而非 pub/sub） |

   实例启动时只订阅本机有连接的频道，连接关闭且本机不再需要时退订，避免
   「N 个实例都收全量事件」的扇出放大。Redis Cluster 下使用 Redis 7 的
   sharded pub/sub，让频道按 slot 分布到不同分片。

4. **PostgreSQL** 是唯一权威数据源。建议在迁移时至少拆出这些表：
   `users`、`tokens/sessions`（登录会话）、`ahp_sessions`、`turns`、
   `event_log(session_id, seq, payload)`、`automations`、`automation_runs`、
   `attachments`、`telemetry_events`、`push_devices`。当前 SQLite 中的
   `sessions`/`turns` 与 JSON 文件（`users.json`、`resets.json`、`version.json`
   等）需要迁移并删除本地写路径。
5. **事件序列号**必须全局一致：现在 `Hub.serverSeq` 是进程内变量。目标实现可用
   `bigserial` / 每会话自增序号（数据库分配），事件先写 `event_log` 再发布到 Redis。
   Redis pub/sub 是 fire-and-forget，实例崩溃或短暂断连会丢消息，所以客户端重连后
   应按「最后收到的 `seq`」从 `event_log` 补拉，而不是假设 pub/sub 一定送达。
6. **回合执行（ACP 子进程）有归属**：一个进行中的回合只属于一个实例。
   在回合记录上写 `owner_instance` 和心跳；实例失联时由维护任务把回合标记为
   `interrupted` 或重新入队，不能让另一个实例直接接管原进程。
7. **自动化 cron** 是单主任务：要么用 PostgreSQL advisory lock / Redis 租约选出
   leader，要么把调度器拆成单独的 `scheduler` 进程，多实例只负责执行。
8. **附件**：本地 `data/attachments` 在 N 个实例间不可见；Hub 已支持通过
   `BAREZEN_S3_ENDPOINT/BUCKET/KEY/SECRET` 切换到 S3 兼容对象存储（path-style +
   Signature V4，MinIO/OSS 兼容），多实例共享同一桶即可；未配置时仍使用本地目录或共享 NFS 卷。
   接口返回预签名 URL 或反向代理下载仍由 Go 负责鉴权。
9. **粘性会话不是必须的**：有了 Redis 扇出后无需 `ip_hash`。若短期保留内存订阅实现，
   可用 nginx `ip_hash` / `hash $arg_token` 过渡，但代价是扩缩容和故障转移体验差，
   只作为迁移期权宜方案。

### 1.2 改造顺序（推荐）

1. 抽出存储接口，SQLite → PostgreSQL，双写 + 校验后切读。
2. 接入 Redis 事件总线，替换 `Hub` 内直接对 `clients` 广播的路径；加事件持久化与补发。
3. 限流器改为 Redis 共享实现；解析可信代理头拿到真实 IP。
4. 加优雅关闭与健康/就绪探针；上 nginx 多实例。
5. 补监控指标与告警；压测后按容量表定实例数。
6. 调度器单主化、附件外置。

## 2. 容量规划

### 2.1 单连接成本

一个空闲的 `/ws` 连接在 Go 侧的主要开销：

| 组成 | 量级 | 说明 |
| --- | --- | --- |
| gorilla 读写缓冲 | ~8 KB | 默认 `ReadBufferSize`/`WriteBufferSize` 各 4 KB |
| 读循环 + 写循环 goroutine 栈 | ~4–16 KB | `serveWs` 主循环 + `writeLoop` |
| `send` 缓冲队列 | 0 起，上不封顶 | `make(chan []byte, 64)`，极端慢客户端时积压 64 条 |
| Client 结构、订阅 map | < 1 KB | `subs` 随订阅会话增长 |
| 连接级临时缓冲 | 1–4 KB | 典型 JSON-RPC 请求 |

规划时按 **64 KB/连接** 估算 p95、**128 KB/连接** 估算最坏情况，再留 30% 给
Go 运行时、堆碎片和 GC 峰值（`GOGC` 默认 100，建议生产设 `GOMEMLIMIT` 为容器内存的
80% 左右）：

| 并发连接 | 典型内存（64 KB/连接） | 最坏内存（128 KB/连接） |
| --- | --- | --- |
| 1,000 | 64 MB | 128 MB |
| 10,000 | 640 MB | 1.3 GB |
| 50,000 | 3.2 GB | 6.4 GB |
| 100,000 | 6.4 GB | 12.8 GB |

以上是**单实例连接总量**的估算，跨实例时平均分布。注意 `send` 队列在有慢客户端、
大事件（diff、附件摘要）时会显著膨胀，所以必须设写超时和发送队列上限（见第 3 节）。

### 2.2 实例数与规格

以 **4 vCPU / 8 GB** 为单实例基线，目标单实例 **8,000–10,000 个 WS 连接**
（需用与生产同规模的回放/压测确认；现有 `TestServerLoadE2E` 只覆盖 50 WS + 20 HTTP，
远不足以代表数万连接）。公式：

```
实例数 = ceil(峰值连接 / 单实例连接上限 × 1.3) + 1（滚动发布与故障余量）
```

| 峰值并发 WS | Go 实例（4c/8G，按 10k/台） | nginx | Redis | PostgreSQL |
| --- | --- | --- | --- | --- |
| 1,000 | 1 | 1 台小规格 | 单节点 1C/2G | 2C/4G |
| 10,000 | 2 + 1 余量 | 2 台 2C/4G | 2C/4G 主 + 从 | 4C/16G |
| 50,000 | 6（5 计算 + 1 余量） | 2 台 4C/8G（keepalived/云 LB） | 4C/8G 主 + 从 | 8C/32G + pgbouncer |
| 100,000 | 12（10 计算 + 2 余量） | 2 台 8C/16G | 8C/16G 主 + 从 | 16C/64G + pgbouncer |

同一台机器上还可以按 CPU/内存拆成更多小实例；关键是每实例的连接上限和 GC 压力可控，
并且 **N+1**，让滚动发布和单实例故障不影响总容量。

其他容易先到顶的资源：

- **文件描述符**：每个 WS 占 1 个客户端 fd；nginx 每条代理连接占 2 个 fd（客户端 + upstream）；
  每个 ACP 子进程再占 3 个（stdin/stdout/stderr）+ 若干文件。
  Go 实例建议 `LimitNOFILE=200000`，nginx `worker_rlimit_nofile 200000`。
- **nginx 并发**：`worker_connections` 默认 512，必须调到 `65535` 并按
  「worker 数 × worker_connections ≥ 2 × 总连接」计算。
- **Redis**：pub/sub 是单线程内存操作，1 万 QPS 的 fanout 很轻松，瓶颈通常在上行带宽；
  每个实例至少 2 条连接（pub + sub）。Redis 重启会丢 pub/sub 订阅，实例必须自动重连并重新订阅。
- **PostgreSQL 连接数**：每实例连接池建议 `max=20, min=2`，100 个实例的上限会超过
  `max_connections`，所以前面放 **pgbouncer**（transaction 模式），
  并注意不要用 LISTEN/NOTIFY 传事件（transaction 池化下不可用）。
- **带宽**：`事件大小 × 订阅者数 × 事件频率`。例如每个回合事件 2 KB、单会话 3 个订阅者、
  全局 100 事件/秒约为 600 KB/s 下行；diff 事件可能达数百 KB，需单列预算并考虑压缩。
- **回合执行**：ACP 子进程是 CPU/内存大户，且每回合启动 `sh -c <BAREZEN_ACP_CMD>`。
  该容量与 WS 连接数独立评估：按同时活跃回合数（每实例上限）和队列长度扩容，
  不要用「能连多少 WS」来推断「能跑多少回合」。

## 3. 连接与系统调优

### 3.1 Go 服务端

当前代码的事实与需要补的项：

| 项 | 现状 | 建议 |
| --- | --- | --- |
| 连接读取上限 | `maxWSReadLimit = 32 MB`（`hub.go`） | 保持为附件硬上限；普通 JSON-RPC 已有 256 KB 应用层限制 |
| 写超时 | 无 | 写循环 `SetWriteDeadline`（如 10 s），写失败即断开，防慢客户端拖垮 `send` 队列 |
| 心跳 | 无 | 每 30 s 发 ping，`SetReadDeadline(now+60s)` 并在 pong 时续期，清理半开连接 |
| 单连接发送队列 | `make(chan []byte, 64)` | 队列满时断开或丢弃非关键事件（需在订阅/事件层设计） |
| 连接总数上限 | 无 | 加每实例最大连接数（如 12,000）和每用户上限（已登录 20、匿名 2），超限在升级前返回 503 |
| `CheckOrigin` | 恒为 `true` | 生产按域名白名单校验 |
| `http.Server` | 直接 `ListenAndServe`，无超时 | 用 `http.Server{ReadHeaderTimeout: 10s, IdleTimeout: 120s}`；**不要**在全局 `WriteTimeout` 上设短值，WebSocket 升级后不再适用，但会影响长轮询/下载 |
| TLS | 可选由 Go 终止 | 多实例时统一由 nginx 终止，后端明文内网通信 |
| pprof | 未注册 | 在仅内网可访问的 admin 监听上暴露 `net/http/pprof`，用于排查连接泄漏和内存 |

### 3.2 nginx 示例

```nginx
worker_processes auto;
worker_rlimit_nofile 200000;

events {
    worker_connections 65535;
    multi_accept on;
}

http {
    map $http_upgrade $connection_upgrade {
        default upgrade;
        ''      close;
    }

    upstream barezen_link {
        least_conn;
        server 10.0.0.11:8787 max_fails=3 fail_timeout=10s;
        server 10.0.0.12:8787 max_fails=3 fail_timeout=10s;
        server 10.0.0.13:8787 backup;
        keepalive 64;
    }

    # 网关层第一道限流；后端还有应用层限流（见第 4 节）
    limit_req_zone  $binary_remote_addr zone=api_rl:20m rate=20r/s;
    limit_conn_zone $binary_remote_addr zone=ws_conn:20m;
    limit_req_status 429;
    limit_conn_status 429;

    server {
        listen 443 ssl;
        http2 on;
        server_name link.example.com;
        ssl_certificate     /etc/letsencrypt/live/link.example.com/fullchain.pem;
        ssl_certificate_key /etc/letsencrypt/live/link.example.com/privkey.pem;

        client_max_body_size 25m;          # 附件请求（当前服务端上限 20 MB）

        location /ws {
            proxy_pass http://barezen_link;
            proxy_http_version 1.1;
            proxy_set_header Upgrade $http_upgrade;
            proxy_set_header Connection $connection_upgrade;
            proxy_set_header Host $host;
            proxy_set_header X-Real-IP $remote_addr;
            proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
            proxy_set_header X-Forwarded-Proto $scheme;

            proxy_read_timeout 3600s;
            proxy_send_timeout 3600s;
            proxy_buffering off;
            proxy_request_buffering off;

            limit_conn ws_conn 200;        # 单 IP 最大并发 WS 连接
        }

        location /api/ {
            proxy_pass http://barezen_link;
            proxy_http_version 1.1;
            proxy_set_header Host $host;
            proxy_set_header X-Real-IP $remote_addr;
            proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
            proxy_set_header X-Forwarded-Proto $scheme;
            proxy_set_header Connection "";
            limit_req zone=api_rl burst=60 nodelay;
        }

        location = /metrics {
            allow 10.0.0.0/8;              # 只允许监控网段直接抓取
            deny  all;
            proxy_pass http://barezen_link;
        }

        location / {
            proxy_pass http://barezen_link;
            proxy_http_version 1.1;
            proxy_set_header Host $host;
            proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
            proxy_set_header X-Forwarded-Proto $scheme;
        }
    }
}
```

若前面还有 Cloudflare，应在 nginx 使用 `set_real_ip_from <Cloudflare 段>` +
`real_ip_header CF-Connecting-IP` 还原客户端 IP，否则限流和日志里的 IP 都是 Cloudflare 边缘节点。

### 3.3 内核与 systemd

`/etc/sysctl.d/99-barezen.conf`：

```ini
net.core.somaxconn = 65535
net.ipv4.tcp_max_syn_backlog = 65535
net.ipv4.ip_local_port_range = 10240 65000
net.ipv4.tcp_tw_reuse = 1
net.ipv4.tcp_keepalive_time = 600
net.ipv4.tcp_keepalive_intvl = 30
net.ipv4.tcp_keepalive_probes = 5
fs.file-max = 1000000
```

systemd 单元（见 `docs/https-deployment.md` 的基础版本）建议补充：

```ini
[Service]
Environment=BAREZEN_DATA_DIR=/var/lib/tnt
Environment=BAREZEN_REQUIRE_AUTH=1
Environment=BAREZEN_RATE_LIMIT=300
LimitNOFILE=200000
KillSignal=SIGTERM
TimeoutStopSec=45
```

Docker 部署时（当前 `deploy/docker-compose.yml` 只有单服务、无卷、无环境变量）至少要把
`BAREZEN_DATA_DIR` 挂成卷，并设置 `stop_grace_period: 45s` 与上表环境变量。

## 4. 限流与配额

### 4.1 现状

`go/cmd/server/ratelimit.go` 实现了一个进程内令牌桶：

- 默认 **300 次/分钟/IP**，可用 `BAREZEN_RATE_LIMIT` 覆盖；
- 桶容量 `burst = ceil(perMinute / 6)`，上限 60；
- 超限返回 `429` 与 `Retry-After`（秒）；
- 仅包装公共端点：`/ws` 升级、`/api/auth/register|forgot|reset|verify-email`、
  `/api/telemetry/batch`、`/api/oauth/device/*`、`/link-pair/v0/*`、`/link-pair/v0/machines`；
- **`clientIP()` 只读 `r.RemoteAddr`**，不解析 `X-Forwarded-For`。放到 nginx 后面时所有请求的
  远端地址都是 nginx，全站会共享同一个 300/分钟桶——这是上线前必须改的（见 4.2）。

此外已有与限流互补的**配额**：`go/cmd/server/quota.go` 按套餐限制每用户每日 token 用量
（Free 10 万、Pro 100 万、Team 500 万），在创建会话和发送消息时校验。

### 4.2 目标：分层限流

三层各司其职，实例扩容时额度不会翻倍：

1. **nginx 层**（连接与粗粒度洪水）：按真实 IP 的 `rate` / `burst`、单 IP 最大 WS 并发连接数。
2. **应用层公共接口**（防暴力破解与刷量）：Redis 共享令牌桶或滑动窗口，key 为真实客户端 IP。
   先改 `clientIP()` 支持可信代理头（只信任 nginx 写入的 `X-Real-IP` / 配置好的代理段），
   再把桶迁移到 Redis（Lua 原子实现，或 GCRA 固定窗口+突发）。
3. **消息/业务层**（当前缺失，数万连接时最关键）：对已建立连接上的 JSON-RPC 方法和资源做限流：

| 维度 | 建议默认值 | 超限行为 |
| --- | --- | --- |
| 匿名/登录接口（按 IP） | 注册 10/min、登录 20/min、忘记密码 5/min | 429 + `Retry-After` |
| `/ws` 升级（按 IP） | 60/min，突发 20 | 429/503 |
| WS 连接数（按用户） | 已登录 20、匿名 2 | 升级前 503 |
| WS 消息（按用户） | 600/min，突发 60 | JSON-RPC 错误码（限流类），连续超限则关闭 1008 |
| 附件上传（按用户） | 20 次 / 5 min，单文件 5 MB、请求 20 MB | 413 / 429 |
| 同时进行回合（按用户） | Free 2、Pro 5、Team 10 | JSON-RPC 错误，提示稍后重试 |
| token 配额（按套餐/日） | 10 万 / 100 万 / 500 万（现有） | 已有配额错误 |

实现要点：

- **Redis key 带窗口粒度**，例如 `rl:msg:<email>:<minute>` INCR + EXPIRE 120s，
  或 Lua 令牌桶；宁可略微不精确，也不要为了精确限流拖慢每条消息。
- 限流计数失败时 **fail-open**（放行并打日志），避免 Redis 抖动导致全站不可用；
  连接数/同时回合这类资源保护可 fail-closed。
- 每个 429/503 都要带 `Retry-After`，客户端按指数退避 + 抖动重连，**禁止**客户端立即重连风暴
  （连接断开后应等 1s、2s、4s……最多 60s）。
- 容量评估时把限流表和配额写进压测脚本，避免只测「无限流」的乐观数字。

## 5. 优雅关闭与滚动发布

### 5.1 现状

`go/cmd/server/main.go` 现在直接调用 `http.ListenAndServe` / `ListenAndServeTLS`，
没有信号处理；`automationSvc.Stop()` 的 `defer` 在 `os.Exit` 路径上不会执行。
收到 `SIGTERM` 时进程立刻结束：已建立的 WebSocket 被硬断，写入中的数据库事务可能中断，
自动化任务的状态也不会落盘。

### 5.2 目标行为

收到 `SIGTERM` 后按以下顺序在 30–45 秒内退出：

1. **停止接收新连接**：把就绪探针置为 false，`http.Server.Shutdown(ctx)` 停止监听，
   对新的 `/ws` 升级返回 503。
2. **通知现有 WebSocket**：向所有连接发送关闭帧（1001 Going Away），
   停止向 `send` 队列写入新事件，给客户端 2–5 秒重连窗口。
3. **排空进行中的回合**：等待（或取消并写入中断状态）本实例拥有的回合。
   回合记录写入 `interrupted` 并标记 `owner_instance` 释放，客户端重连后可重试。
4. **停止调度器**：`automations.Service.Stop()`。多实例时释放 leader 租约，让别的实例接管。
5. **收尾**：持久化事件日志、关闭 Redis 连接、关闭数据库连接池。
6. **兜底**：超时后强制退出；systemd 的 `TimeoutStopSec=45` 必须大于服务自身的排空超时。

实现骨架：

```go
ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
defer stop()

srv := &http.Server{
    Addr:              *addr,
    Handler:           root,
    ReadHeaderTimeout: 10 * time.Second,
    IdleTimeout:       120 * time.Second,
}

go func() {
    if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
        logger.Error("server exited", "error", err)
        stop()
    }
}()

<-ctx.Done()

// 1) 就绪探针置 false，摘流量
setReady(false)

// 2) 通知客户端 / 排空回合 / 停调度器
shutdownCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
defer cancel()
h.Drain(shutdownCtx)        // 关闭 1001、取消或等待回合

// 3) 停止 HTTP 监听并等待在途请求
_ = srv.Shutdown(shutdownCtx)

// 4) 收尾
automationSvc.Stop()
h.CloseDB()
```

nginx 侧配合：`proxy_next_upstream error timeout http_502 http_503`、
`upstream` 的 `max_fails/fail_timeout`；滚动发布时先摘一台、等 `Shutdown` 完成再启动下一台。

### 5.3 客户端配合

- 断线重连：指数退避 + 抖动，上限 60 s；恢复后重新 `authenticate`、按订阅重新订阅。
- 事件补发：重连请求带最后收到的 `seq`，服务端从 `event_log` 补发缺失事件；
  请求本身要幂等（相同的 `id` 重放不应重复创建回合）。
- 推送兜底：`/ws` 断连期间通过 FCM 推送（已注册设备见 `push-devices.json`）提醒用户。

## 6. 监控（`/metrics`）

### 6.1 现有指标

`/metrics` 由 `go/internal/obs/metrics.go` 输出 Prometheus 文本格式，
当前每个进程独立计数：

| 指标 | 类型 | 含义 | 告警建议 |
| --- | --- | --- | --- |
| `http_requests_total{method,status}` | counter | 按方法和状态码的 HTTP 请求数（含 `/ws` 升级 101） | 5xx 占比 > 1% 持续 5 分钟 |
| `ws_connections_total` | counter | 进程启动以来接受的 WS 连接总数 | 增长率突增（重连风暴）；**注意是累计值，不是当前在线数** |
| `turns_started_total` / `turns_completed_total` | counter | 开始/结束的回合数 | 两者差值持续增大（回合堆积） |
| `telemetry_batches_total` | counter | 接收的遥测批次数 | 突增（客户端异常重试） |
| `push_queue_depth` | gauge | 待发送推送队列长度 | > 1000 持续 5 分钟 |

`obs.Middleware` 还会为每个请求输出结构化访问日志（含 request ID、method、path、
状态码、耗时），日志级别由 `BAREZEN_LOG_LEVEL` 控制。

### 6.2 需要补的指标与接入

- **活跃连接数 gauge**（`ws_connections_active`）：当前只有累计值，无法直接看在线规模；
  在 `serveWs` 增删 `clients` 时增减即可。
- **回合/广播延迟直方图**：`.._duration_seconds_bucket`，否则无法算 p95/p99。
- **每实例的 Redis 订阅数、pub/sub 断连次数、事件发布失败数**。
- **GC/goroutine/fd**：引入 `prometheus/client_golang` 的 `promhttp.Handler()`（自带 Go collector），
  或至少增加 `runtime.NumGoroutine`、`runtime.MemStats`。
- **依赖健康**：PostgreSQL 连接池使用率、Redis 延迟、ACP 子进程数量。

抓取与告警示例（Prometheus）：

```yaml
scrape_configs:
  - job_name: tnt
    metrics_path: /metrics
    static_configs:
      - targets:
          - 10.0.0.11:8787
          - 10.0.0.12:8787
          - 10.0.0.13:8787
```

常用 PromQL：

```promql
# 每实例 5xx 比例
sum by (instance) (rate(http_requests_total{status=~"5.."}[5m]))
  / sum by (instance) (rate(http_requests_total[5m]))

# 每实例 WS 接受速率（连接风暴检测）
sum by (instance) (rate(ws_connections_total[5m]))

# 回合未完成堆积
sum(turns_started_total) - sum(turns_completed_total)

# 推送队列积压
push_queue_depth > 1000
```

其他数据源：

- nginx：`stub_status` + `nginx-prometheus-exporter`（活动连接、读/写/等待数）；
- Redis：`redis_exporter`（内存、连接数、pubsub 频道数、慢查询）；
- PostgreSQL：`postgres_exporter`（连接数、复制延迟、慢查询、事务速率）；
- 主机：`node_exporter`（CPU、内存、fd、TCP 连接数）。

### 6.3 日志与安全

- 访问日志在数万连接时仍只按请求记录，WS 升级只产生一条 101 日志；但断连重连风暴会放大日志量，
  建议日志采样或按 IP/用户聚合统计。
- **`/metrics` 目前注册在公网 `mux` 上且没有鉴权**，任何能访问 8787 的人都能抓取指标。
  上线前必须在 nginx 层限制来源（见 3.2）或给后端加内部鉴权；`/admin` 保持
  `BAREZEN_ADMIN_TOKEN` 为强随机值，不要沿用默认的 `admin-test-token`。
- 敏感信息：访问日志不要记录 token、cookie 或附件 base64；`BAREZEN_REQUIRE_AUTH=1` 必须开启。

### 6.4 压测

- 现有 `go test ./cmd/server -run TestServerLoadE2E` 只模拟 50 个 WS + 20 个 HTTP 客户端，
  用来验证无 goroutine 泄漏与延迟基线，**不能**作为容量结论。
- 上量前用独立压测机（不要和服务同机）跑 1k → 5k → 10k → 目标峰值的阶梯压测：
  每个阶段记录单实例 RSS、goroutine 数、CPU、fd、p95 事件延迟、断连率；
  同时观察 Redis/Postgres 资源。压测脚本发起的连接必须模拟真实心跳、订阅和重连行为。
- 压测数据与生产隔离（独立数据库/Redis 库号），避免写入真实用户数据。

## 7. 上线检查清单

### A. 架构与数据

- [ ] 已确认当前单实例限制，完成 PostgreSQL 存储改造并迁移 SQLite/JSON 数据。
- [ ] 所有会话状态写入 PostgreSQL；实例本地不再作为唯一数据源。
- [ ] 事件带全局单调 `seq`，持久化到 `event_log`；客户端重连可补发。
- [ ] Redis pub/sub 按会话/用户频道扇出，实例断连自动重连并重新订阅。
- [ ] 自动化任务只由一个 leader 调度，或拆分为独立 scheduler。
- [ ] 附件与工作区快照放到对象存储或共享卷，N 个实例可访问。
- [ ] 回合记录带 `owner_instance`，实例故障后可标记/清理残留回合。

### B. 配置与安全

- [ ] `BAREZEN_REQUIRE_AUTH=1`；匿名 `/ws` 已关闭（或只允许明确的白名单场景）。
- [ ] `BAREZEN_ADMIN_TOKEN` 已改为强随机值；`/admin` 不暴露公网或加额外访问控制。
- [ ] TLS 在 nginx 终止，后端只监听内网/`127.0.0.1`；HTTP 自动跳转 HTTPS。
- [ ] `/metrics` 只允许监控网段访问。
- [ ] `CheckOrigin` 按生产域名限制；CORS 按需配置。
- [ ] 密钥、管理员令牌、数据库密码通过环境变量/密钥管理注入，仓库中无真实凭据。
- [ ] `BAREZEN_DATA_DIR`（或迁移后的存储路径）在持久卷且已纳入备份。

### C. 连接与系统调优

- [ ] Go：`http.Server` 设置 `ReadHeaderTimeout`/`IdleTimeout`；WebSocket 有心跳（ping/pong）与写超时。
- [ ] Go：每实例最大连接数、每用户最大连接数已生效，超限返回 503。
- [ ] Go：`send` 队列有界，慢客户端会被断开，不会无限积压内存。
- [ ] nginx：`worker_connections`、`worker_rlimit_nofile`、`keepalive`、WS 超时、
      `proxy_buffering off`、`client_max_body_size` 已按本文配置。
- [ ] 内核参数 `somaxconn`、端口范围、`tcp_tw_reuse` 已生效；`ulimit -n` 足够。
- [ ] 进程级 `GOMEMLIMIT`/容器内存限制已设置；Go 实例数量为 N+1。
- [ ] 数据库连接经 pgbouncer 或已核对 `max_connections` 与实例数匹配。

### D. 限流与配额

- [ ] `clientIP()` 已支持可信代理头（或 nginx 已还原真实 IP），限流按真实客户端生效。
- [ ] 限流状态在 Redis 共享，扩容后不会按实例数放大额度。
- [ ] `/ws` 升级、认证、遥测、配对、OAuth 端点均有限流；WS 消息级限流与同时回合上限已上线。
- [ ] 429/503 带 `Retry-After`；客户端指数退避重连已实现并有测试。
- [ ] 套餐 token 配额与限流行为已用测试账号验证。

### E. 优雅关闭与发布

- [ ] 服务处理 `SIGTERM`：摘流量 → 关闭 1001 → 排空回合并落库 → 停调度器 → 关连接池。
- [ ] systemd `TimeoutStopSec` / Docker `stop_grace_period` 大于服务排空超时。
- [ ] 滚动发布流程已演练：一次只摘一台，确认在线连接数平滑，无 5xx 尖峰。
- [ ] 客户端重连与事件补发在真实断开场景验证通过。
- [ ] 回滚方案已准备（上一版本镜像/二进制 + 数据库迁移向后兼容）。

### F. 监控与告警

- [ ] Prometheus 抓取所有实例的 `/metrics`，Grafana 面板展示连接数、请求速率、
      5xx/429 比例、回合完成率、推送队列、各实例内存/goroutine。
- [ ] 活跃 WS 连接数、回合延迟直方图等缺失指标已补齐。
- [ ] 告警已配置：实例宕机、5xx 比例、429 突增、内存/连接逼近上限、Redis/Postgres 异常。
- [ ] 访问日志集中收集（可按 request ID 串联），且不记录敏感信息。
- [ ] 已按目标峰值完成阶梯压测并记录单实例连接上限，容量表与本文一致。

### G. 上线后观察

- [ ] 上线首小时盯防：连接建立速率、重连风暴、内存增长斜率、GC 暂停、DB 连接池等待。
- [ ] 确认 nginx 没有把 WS 连接限死在默认超时或缓冲上。
- [ ] 记录基线指标，之后扩容/调参以基线为依据。
