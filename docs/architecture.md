# TNT 架构

TNT 是手机优先的远程智能体客户端：Android 应用通过 AHP（WebSocket 上的 JSON-RPC 2.0）与 Go 服务端通信，服务端通过 stdio 驱动 ACP 智能体进程执行回合并流式回传更新。宿主侧的编辑器集成由独立的 VS Code 插件承担（ACP 协议），本仓库只包含服务端与 Android 应用。

运行时代码集中在 Go 服务端、一个 Kotlin/Compose Android 应用，以及 `go/webapp/` 下的服务端落地页与 React 控制台。Go 桌面宿主及其 `go/webapp-react/` 前端已移除，宿主侧改由 VS Code 插件的 ACP 客户端承担。旧的 JVM 服务端 / 桌面 Gradle 模块已移除，`settings.gradle.kts` 仅包含 `:app:androidApp`、`:app:shared` 与 `:core`。

## 代码约定

所有手写源码都带中文注释：Go、Kotlin、React TS/TSX/CSS、Shell 脚本与 Makefile 均以中文文件头注释说明用途，非显然的函数、代码块与 CSS 区块补一行简洁中文注释。标识符、API 字段、协议名与日志键保持英文。界面文案双语（`src/locales/en.ts` 与 `src/locales/zh-CN.ts`，默认 zh-CN）。

## 组件图

```mermaid
flowchart LR
  subgraph Android["Android 应用（Kotlin / Compose）"]
    UI["Compose 页面<br/>Home, Chat, Review, Data, Settings"]
    Store["LinkStore + LinkState"]
    AhpClient["AhpLiveClient<br/>AHP over WebSocket"]
    HttpClients["AuthClient / PairingClient / TelemetryClient"]
    E2ee["E2eeChannel<br/>Noise XX"]
    Persist["LocalPersistence<br/>SharedPreferences 快照"]
    Notify["NotifyManager<br/>本地通知"]
  end

  subgraph Server["Go 服务端（go/cmd/server）"]
    WsHub["AHP hub<br/>/ws JSON-RPC 路由"]
    Runner["回合运行器<br/>ACP 或模拟"]
    Accounts["账号 API<br/>/api/auth/* /api/me /api/usage"]
    Pairing["link-pair REST<br/>/link-pair/v0/*"]
    Automations["自动化 API + cron<br/>/api/automations"]
    Telemetry["遥测 API<br/>/api/telemetry/*"]
    Admin["管理后台<br/>/admin /api/admin/*"]
    Vcs["VCS API<br/>/api/vcs/* /api/review/prs"]
    Attachments["附件存储<br/>本地文件 / S3 兼容"]
    StoreFiles["数据目录<br/>用户、会话、配对、遥测、E2EE"]
  end

  Agent["ACP 智能体进程<br/>子进程，stdio JSON-RPC"]

  UI --> Store
  Store --> AhpClient
  Store --> HttpClients
  Store --> E2ee
  Store --> Persist
  Store --> Notify

  AhpClient -->|"AHP JSON-RPC 2.0 over WS /ws（可加密）"| WsHub
  HttpClients -->|"HTTPS REST"| Accounts
  HttpClients -->|"HTTPS REST /link-pair/v0"| Pairing
  HttpClients -->|"HTTPS REST /api/telemetry/batch"| Telemetry
  E2ee -.->|"Noise XX 帧（Base64 封装）"| WsHub

  WsHub --> Runner
  Runner -->|"ACP JSON-RPC over stdio"| Agent
  WsHub --> StoreFiles
  WsHub --> Attachments
  Accounts --> StoreFiles
  Pairing --> StoreFiles
  Telemetry --> StoreFiles
  Admin --> StoreFiles
  Automations --> WsHub
  Vcs --> StoreFiles

```

## 组件

### Android 应用（`app/androidApp`）

Kotlin/Compose 应用，包名 `com.barezen.tnt`，Gradle 仅包含一个模块（`minSdk 32`、`targetSdk 36`，版本 `1.261220.1`）。主要部分：

| 领域 | 文件 | 说明 |
| --- | --- | --- |
| 状态 | `store/LinkStore.kt`, `store/LinkState.kt` | 持有会话、轮次、草稿、队列、配对与设置的单一状态仓库 |
| 持久化 | `store/LocalPersistence.kt` | SharedPreferences 快照（`link_prefs` / `link_state_snapshot`） |
| AHP | `protocol/AhpLive.kt`, `protocol/Clients.kt`, `protocol/Wire.kt` | WebSocket JSON-RPC 客户端、事件与动作 |
| 鉴权 / 配对 / 遥测 | `protocol/AuthClient.kt`, `protocol/PairingClient.kt`, `protocol/TelemetryClient.kt` | 对接 Go 服务端的 HTTP 客户端 |
| E2EE | `protocol/E2eeChannel.kt` | Noise XX 握手与传输层，与 Go `internal/e2ee` 对应 |
| 附件 / 语音 | `protocol/AttachmentUploader.kt`, `protocol/VoiceTranscriber.kt` | Content-URI base64 上传、SpeechRecognizer 流式识别 |
| 通知 | `NotifyManager.kt` | 审批、输入、完成、失败四类本地通知渠道 |
| 界面 | `ui/screens/*`, `ui/Sheets.kt`, `ui/components/*` | 主页、项目、搜索、聊天、设置 |

应用内置的默认服务端地址指向部署主机 `158.101.5.132:8787`（`https://tnt.linanwanttodo.dpdns.org:8443`、`ws://158.101.5.132:8787/ws`）。

### Go 服务端（`go/cmd/server`）

单个静态 Go 二进制（`github.com/barezen/tnt`），默认监听 `127.0.0.1:8787`。提供：

- `/health` — 存活检查 JSON。
- `/ws` — WebSocket 上的 AHP JSON-RPC 2.0（hub 位于 `internal/hub`）。设置 `BAREZEN_ACP_CMD` 后，回合会拉起 ACP 智能体并流式回传更新；未设置时由模拟智能体回复。连接可选 Noise XX 端到端加密，开启强制加密后拒绝明文帧。
- `/api/auth/register`、`/api/auth/login`、`/api/auth/logout`、
  `/api/auth/refresh`、`/api/auth/forgot`、`/api/auth/reset`、
  `/api/auth/verify-email`、`/api/me`、`/api/usage`。
- `/api/admin/login`、`/api/admin/users*`、`/api/admin/telemetry/*`、
  `/api/admin/version`、`/api/admin/push/*`，以及 `/admin` 管理控制台页面。
- `/api/automations`（CRUD）、`/api/automations/{id}/run`、`.../runs`，带 cron 调度器（`internal/automations`）。
- `/api/vcs/status`、`/api/vcs/diff`、`/api/review/prs`（`internal/vcs`）。
- `/api/telemetry/batch`、`/api/telemetry/status` 与 `/api/version`。
- `/link-pair/v0/machines`、`/devices`、`/pairing`、`/pairing/claim`、
  `/connect-requests`。
- `/api/attachments/{id}` — 附件下载；附件内容由存储适配器保存（默认本地文件系统，配置 S3 后改为 S3 兼容对象存储）。
- `/api/e2ee/handshake` — 自包含的 Noise XX 握手/回声演示。

Web 资源在 `/`（落地页）与 `/app/`（React 登录/控制台）提供，来源为 `go/webapp/dist`。

**生命周期与优雅退出**：服务端监听 `SIGTERM`（以及 `SIGINT`）后进入优雅关闭流程——拒绝新的 WebSocket 升级并停止 HTTP 监听，最多等待 25 秒让进行中的回合自然结束（超时则取消活跃回合），随后关闭剩余客户端连接、Hub 与存储，记录摘要日志后退出；systemd 单元使用 `KillSignal=SIGTERM` 与 `TimeoutStopSec=30`。

### ACP 智能体进程（`go/internal/acp`）

由服务端 hub 运行器通过 `sh -c <BAREZEN_ACP_CMD>` 在工作区目录中拉起。基于 stdio 的换行分隔 JSON-RPC 2.0：`initialize`、`session/new`、`session/load`、`session/prompt`、`session/cancel`、流式 `session/update` 通知、权限请求（可用 `BAREZEN_ACP_AUTO_APPROVE=1` 自动批准）以及终端辅助调用。

## 协议

### WebSocket 上的 AHP

- 传输：`/ws` 上的 WebSocket；JSON-RPC 2.0 消息。
- 频道：`ahp-root://`、`ahp-session:/<id>`、`ahp-chat:/<id>`、`ahp-terminal:/<id>`、`ahp-changeset:/<id>`。
- 方法：`initialize`、`reconnect`、`authenticate`、`ping`、`subscribe`、
  `unsubscribe`、`listSessions`、`createSession`、`disposeSession`、
  `fetchTurns`、`dispatchAction`、`resourceRead`、`resourceWrite`、
  `resourceDelete`。
- `dispatchAction` 支持的动作类型：`sendMessage`（别名为 `startTurn`/`prompt`）、`stopTurn`（别名 `cancelTurn`/`cancel`）、`rename`、`setArchived`、`requestInput`、`completeInput`、`confirm`。
- 事件：`root/sessionAdded`、`root/sessionSummaryChanged`、
  `root/sessionRemoved`、`chat/turnStarted`、`chat/delta`、
  `chat/reasoning`、`chat/responsePart`、`chat/toolCallStart`、
  `chat/toolCallComplete`、`chat/toolCallAuthRequired`、
  `chat/toolCallAuthResolved`、`chat/toolCallConfirmed`、
  `chat/turnComplete`、`chat/turnCancelled`、`chat/error`、`chat/usage`、
  `chat/inputRequested`、`chat/inputCompleted`、`session/inputNeededSet`、
  `session/inputNeededRemoved`、`session/titleChanged`、
  `session/isArchivedChanged`。
- 错误码：JSON-RPC 标准错误码加 AHP 扩展 `-32001`（会话不存在）、`-32005`（不支持的协议版本）、`-32007`（需要鉴权）、`-32009`（无权限）、`-32010`（已存在）。详见 `docs/protocol-ahp.md` 与 `docs/protocol-dto.md`。

### stdio 上的 ACP

Go 服务端与智能体进程之间的换行分隔 JSON-RPC 2.0。服务端负责 `initialize`、`session/new` / `session/load`、`session/prompt`、`session/cancel`，将 `session/update` 通知映射为 AHP 聊天事件，把权限请求转发为 `chat/toolCallAuthRequired`，并为智能体工具调用提供终端辅助。

### link-pair REST

基础路径 `/link-pair/v0`，供移动端配对与设备管理使用的未鉴权 JSON REST：

| 路由 | 用途 |
| --- | --- |
| `GET /machines` | 主机及其 IDE 实例/项目 |
| `GET/POST /devices`, `PATCH/DELETE /devices/{id}` | 已配对设备注册表（X25519 公钥、吊销） |
| `POST /pairing` | 签发 5 分钟配对码（二维码载荷包含主机公钥与强制加密标记） |
| `GET /pairing?code=...` | 轮询配对状态 |
| `POST /pairing/claim` | 认领配对码，注册设备与公钥 |
| `GET/POST /connect-requests`, `POST /connect-requests/{id}/accept` | 连接请求与中继会话授权 |

### 端到端加密（Noise XX）

- 协议：`Noise_XX_25519_ChaChaPoly_SHA256`。
- 握手：三条消息，2 字节大端长度前缀的帧（手机端单帧上限 4096 字节）。
- 传输：4 字节大端长度前缀的 ChaCha20-Poly1305 帧（单帧上限 1 MiB），收发各自维护独立 nonce 计数器。
- 实现：Go `internal/e2ee`（配对主机密钥与 `/api/e2ee/handshake` 共用）与 Android `protocol/E2eeChannel.kt`（含自测）。Android 通道已在 AHP WebSocket 传输层接入。
- 主机传输：`/ws` 预读首帧判断是否为 Noise 初始化帧；是则作为响应方完成握手，之后 AHP 文本帧全部以 Base64 密文收发，否则按明文处理（强制加密开启时直接拒绝）。
- 强制加密：每台主机可通过桌面设置（`/api/e2ee/settings`，持久化到 `<数据目录>/e2ee.json`）或环境变量 `BAREZEN_REQUIRE_ENCRYPTION`（真值即强制，优先级高于持久化开关）拒绝明文 WebSocket；配对接口与 `/config.json` 会返回 `requireEncryption`。更详细的帧格式、Base64 封装与密钥存储见 `docs/e2ee.md`。

## 数据目录

### 服务端数据目录

`BAREZEN_DATA_DIR`（默认 `data`，相对于进程工作目录）：

| 文件 | 内容 |
| --- | --- |
| `users.json` | 账号记录（`email`、`name`、`passwordHash`、`plan`、`disabled`、`verified`、`createdAt`） |
| `sessions.json` | Hub 会话、顺序、下一个会话 ID 与事件序号 |
| `pairing.json` | 已配对设备注册表 |
| `resets.json` / `verify.json` | 一次性密码重置与邮箱验证令牌 |
| `telemetry.jsonl` | 追加写入的遥测批次（仅白名单计数，不含聊天内容） |
| `telemetry-off` | 管理开关写入的标记文件；存在时阻止遥测写入 |
| `version.json` | 最新应用版本/下载元数据（`/api/version`） |
| `push-devices.json` | 已注册的推送设备 |
| `push.jsonl` | 测试推送记录 |
| `attachments/` | 附件存储的本地默认目录（配置 S3 后内容写入对象存储） |
| `e2ee.json` | 主机 Noise 静态私钥与强制加密开关（`0600`） |
| `workspace/` | 默认 hub 工作区（资源读写与 ACP 智能体 cwd），除非设置了 `BAREZEN_WORKSPACE_DIR` |

不持久化的内容（仅内存）：登录令牌（`/api/auth/login`、`/api/auth/refresh` 会轮换；重启后需重新登录）、配对码、连接请求。`telemetry.jsonl`、`users.json`、`sessions.json` 等 JSON 文件均以原子写入或 `0600` 权限追加写入。

### Android 数据

所有状态保存在名为 `link_prefs` 的 Android `SharedPreferences` 中：

- `link_state_snapshot` — 会话、轮次、草稿、队列与界面状态的 JSON 快照。
- `auth_token`、`device_id`、`installation_id`、`paired_hosts`。
- 设置标记，如 `telemetry_enabled`、通知开关与外观设置。

## 环境变量

### 服务端（`go/cmd/server`）

| 变量 | 默认值 | 用途 |
| --- | --- | --- |
| `BAREZEN_DATA_DIR` | `data` | 数据目录（见上） |
| `BAREZEN_WORKSPACE_DIR` | `<数据目录>/workspace` | AHP 资源与 ACP 智能体 cwd 的工作区根目录 |
| `BAREZEN_REQUIRE_AUTH` | 未设置（允许匿名 `/ws`） | 任何非空且非 `0`/`false`/`no`/`off` 的值，要求 `/ws` 携带有效 Bearer 令牌 |
| `BAREZEN_REQUIRE_ENCRYPTION` | 未设置 | 真值时强制 `/ws` 使用 Noise XX 加密，拒绝明文连接；优先于 `e2ee.json` 中的持久化开关 |
| `BAREZEN_ADMIN_TOKEN` | `admin-test-token` | `/api/admin/*` 与管理登录的 Bearer 令牌 |
| `BAREZEN_TLS_CERT` | 未设置 | PEM 证书；与私钥一起启用 HTTPS/WSS |
| `BAREZEN_TLS_KEY` | 未设置 | PEM 私钥 |
| `BAREZEN_REDIS_ADDR` | 未设置（仅进程内） | 启用 Redis 水平扩展总线：`barezen:events` 广播、在线键 `barezen:presence:<email>:<instanceID>`、会话路由键 `barezen:route:session:<sessionID>` |
| `BAREZEN_S3_ENDPOINT` | 未设置 | S3 兼容对象存储地址；与 Bucket/Key/Secret 一起将附件存储切到 S3（path-style HTTP + Signature V4） |
| `BAREZEN_S3_BUCKET` | 未设置 | 附件存储使用的 S3 bucket |
| `BAREZEN_S3_KEY` / `BAREZEN_S3_SECRET` | 未设置 | S3 访问密钥与密钥（Access Key / Secret Key） |
| `BAREZEN_S3_REGION` | `us-east-1` | S3 签名区域 |
| `BAREZEN_ACP_CMD` | 未设置（模拟回合） | ACP 智能体进程的 shell 命令 |
| `BAREZEN_ACP_AUTO_APPROVE` | 关闭 | 自动批准 ACP 工具权限请求（`1`/`true`/`yes`/`on`） |
| `BAREZEN_REVIEW_PRS` / `BAREZEN_PRS` | 未设置 | `/api/review/prs` 返回的 JSON PR 列表 |

**优雅关闭**：服务端收到 `SIGTERM`/`SIGINT` 后停止接收新连接，在超时时间内等待进行中的回合结束，关闭存储并输出摘要日志；systemd 单元配置 `KillSignal=SIGTERM`、`TimeoutStopSec=30`。

### Android 构建

只需标准 Gradle/Android 环境；服务端地址编译进应用（`AuthClient.DEFAULT_BASE_URL`、`PairingClient.DEFAULT_BASE_URL`、`LinkStore.DEFAULT_SERVER_URL` 均指向 `158.101.5.132:8787`）。

## 部署拓扑

生产环境在 `158.101.5.132:8787` 运行服务端二进制（明文 HTTP/WS）：

```
Android 应用  --HTTP/WS-->  158.101.5.132:8787  （tnt-server）
                                  |
                                  +-- ACP 智能体子进程（可选）
                                  +-- data/  （用户、会话、配对、遥测、E2EE、附件）
```

TLS/WSS 终止、Cloudflare DNS 与系统服务见 `docs/https-deployment.md`。构建与部署步骤见 `docs/runbook.md`。
