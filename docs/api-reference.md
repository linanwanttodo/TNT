# TNT API 参考

> 本文档从 `go/` 源码逐路由、逐方法整理，覆盖：
>
> - 服务端（`go/cmd/server`，默认 `127.0.0.1:8787`）的全部 HTTP 接口与 WebSocket 入口
> - 桌面宿主（`go/cmd/desktop`）与 `go/webapp-react` 前端已移除，其原接口章节不再列出；宿主侧改由独立的 VS Code 插件通过 ACP 连接服务端
> - AHP（Agent Host Protocol，JSON-RPC 2.0 over WebSocket）的全部方法、动作类型与广播事件
> - 鉴权要求、请求限制与错误码
>
> 协议基础：AHP 使用 WebSocket 文本帧承载 JSON-RPC 2.0，协议版本 `1.0.0`。

---

## 0. 通用约定

### 0.1 默认监听与启动参数

**服务端**（`cmd/server`）

| 参数 | 默认值 | 说明 |
| --- | --- | --- |
| `-addr` | `127.0.0.1:8787` | 监听地址；配置 `BAREZEN_TLS_CERT` 与 `BAREZEN_TLS_KEY` 时启用 HTTPS/WSS |

**桌面宿主**（`cmd/desktop`，已移除）

| 参数 / 环境变量 | 默认值 | 说明 |
| --- | --- | --- |
| `-addr` | `127.0.0.1:8788` | 本地监听地址 |
| `-server` | `http://127.0.0.1:8787` | 上游服务端地址；`/ws` 会优先代理到上游，不可达时回退到本地 Hub |
| `-open-browser` | `false` | 启动后自动打开默认浏览器 |
| `BAREZEN_WORKSPACE` | 当前工作目录 | 桌面端工作区根目录 |

**优雅关闭**：服务端监听 `SIGTERM`/`SIGINT`，收到信号后拒绝新的 WebSocket 升级并停止 HTTP 监听，最多等待 25 秒让进行中的回合自然结束（超时则取消活跃回合），随后关闭剩余客户端连接、Hub 与存储并输出汇总日志；systemd 单元使用 `KillSignal=SIGTERM` 与 `TimeoutStopSec=30`。

### 0.2 HTTP 响应格式

- 成功响应：`Content-Type: application/json`，直接返回 JSON 对象（少数接口返回数组）。
- 错误响应：统一为 `{"error": "错误说明"}`（服务端 `writeErr`）。
- 例外：`/api/telemetry/batch` 的非 POST 请求返回纯文本 `405 method not allowed`；附件下载返回文件流。
- 请求体上限：
  - 服务端普通 JSON：1 MiB（常量 `maxJSONBodyBytes`），超限返回 `413`，错误 `{"error":"请求体过大"}`。
  - 服务端遥测上报：8 MiB（`maxTelemetryBodyBytes`）。
- 服务端部分接口使用严格 JSON 解析（`DisallowUnknownFields`）：携带未知字段返回 `400 {"error":"包含未知字段"}`，非法 JSON 返回 `400 {"error":"invalid body"}`。
- 服务端鉴权见各接口标注与 [0.3](#03-服务端鉴权模型)。

### 0.3 服务端鉴权模型

服务端并存四种鉴权方式，**多数业务接口默认不校验登录态**；下表以实际中间件为准：

| 类型 | 规则 |
| --- | --- |
| 用户 Bearer 令牌 | `Authorization: Bearer <token>`；令牌由 `/api/auth/register`、`/api/auth/login`、`/api/auth/refresh`、OAuth 设备令牌兑换签发，保存在服务端内存 `tokens` 映射中。仅 `/api/me`、`/api/usage`、`/api/quota` 强制要求，且禁用账号返回 `403`。 |
| 可选令牌（`authorizeWS`） | `/ws` 与 `/api/search`：若携带 `?token=` 或 `Authorization: Bearer`，必须有效且账号未禁用，否则 `401`；未携带时仅当环境变量 `BAREZEN_REQUIRE_AUTH` 为真值时拒绝，否则允许匿名。 |
| 管理员令牌 | `/api/admin/*`（`/api/admin/login` 除外）要求 `Authorization: Bearer <adminToken>`；`adminToken` 取 `BAREZEN_ADMIN_TOKEN`，未设置时默认 `admin-test-token`。错误返回 `401 {"error":"unauthorized"}`。 |
| 公共限流（非鉴权） | `protectPublic` 只做按 IP 限流，不作身份校验。应用于 `/api/auth/register|login|logout|refresh|forgot|reset|verify-email`、`/api/telemetry/batch`、`/ws`、`/api/oauth/device/*`、全部 `/link-pair/v0/*`。 |

公共限流规则：

- 默认每 IP 每分钟 `300` 次请求；可通过 `BAREZEN_RATE_LIMIT` 覆盖。
- 突发容量为 `ceil(perMinute / 6)`，上限 60。
- 超限返回 `429`，响应头带 `Retry-After: <秒>`，响应体 `{"error":"请求过于频繁，请稍后再试"}`。

其余接口（`/api/feedback`、`/api/devices/register`、`/api/vcs/*`、`/api/repos*`、`/api/review/*`、`/api/automations*`、`/api/attachments/*`、`/api/e2ee/handshake`、`/api/version`、`/api/telemetry/status`、`/health`）没有登录鉴权，其中部分也没有限流。

### 0.4 环境变量

| 变量 | 作用域 | 说明 |
| --- | --- | --- |
| `BAREZEN_DATA_DIR` | 服务端 | 数据目录，默认 `data`（用户、会话、附件、自动化等） |
| `BAREZEN_WORKSPACE_DIR` | 服务端 Hub | AHP 资源读写与回合快照的工作区目录，默认 `<data>/workspace` |
| `BAREZEN_WORKSPACE` | 服务端 VCS | 工作区根目录；缺省为当前目录 |
| `BAREZEN_REQUIRE_AUTH` | 服务端 | 真值（非空且非 `0/false/no/off`）时禁止匿名连接 `/ws` 与匿名调用 `/api/search` |
| `BAREZEN_REQUIRE_ENCRYPTION` | 服务端 / Hub | 真值（非空且非 `0/false/no/off`）时强制 `/ws` 使用 Noise XX 端到端加密，拒绝明文首帧；优先级高于 `e2ee.json` 中的持久化开关，不会被运行时设置关闭。详见 `docs/e2ee.md` |
| `BAREZEN_S3_ENDPOINT` / `BAREZEN_S3_BUCKET` / `BAREZEN_S3_KEY` / `BAREZEN_S3_SECRET` | 服务端 | S3 兼容附件对象存储配置（path-style HTTP + Signature V4）；四项任一缺失时记录告警并回退本地文件系统 |
| `BAREZEN_S3_REGION` | 服务端 | S3 签名区域，默认 `us-east-1` |
| `BAREZEN_RATE_LIMIT` | 服务端 | 公共接口每 IP 每分钟请求数，默认 300 |
| `BAREZEN_S3_ENDPOINT` / `BAREZEN_S3_BUCKET` / `BAREZEN_S3_KEY` / `BAREZEN_S3_SECRET` | 服务端 Hub | 四项齐全时附件改存 S3 兼容对象存储（path-style + AWS Signature V4，可选 `BAREZEN_S3_REGION`，默认 `us-east-1`），对象键为 `attachments/<会话ID>/<sha256>.<ext>`；未配置或缺少任一项时回退本地 `<BAREZEN_DATA_DIR>/attachments` |
| `BAREZEN_REDIS_ADDR` | 服务端 Hub | 配置后启用 Redis 水平扩展模式（`host:port` 或 `redis://` 地址）：实例间通过 `barezen:events` 频道共享广播，在线状态写入 `barezen:presence:<邮箱>:<实例ID>`，会话路由写入 `barezen:route:session:<会话ID>`；未配置时保持单进程内存行为 |
| `BAREZEN_TLS_CERT` / `BAREZEN_TLS_KEY` | 服务端 | 同时配置时启用 HTTPS/WSS |
| `BAREZEN_ADMIN_TOKEN` | 服务端 | 管理后台令牌，默认 `admin-test-token` |
| `BAREZEN_SECRET_KEY` | 服务端 | 仓库连接访问令牌的加密密钥（AES-GCM，缺失时保存 token 会失败） |
| `BAREZEN_PUBLIC_URL` | 服务端 | 邮件链接中的外部地址前缀 |
| `BAREZEN_REVIEW_PRS`（兼容 `BAREZEN_PRS`） | 服务端 | `/api/review/prs` 的静态 PR 列表 JSON 来源 |
| `BAREZEN_ACP_CMD` / `BAREZEN_ACP_AUTO_APPROVE` | Hub | 指定 ACP 提供方命令行；是否自动批准工具权限 |
| `BAREZEN_SMTP_HOST/PORT/USER/PASS/FROM` | 服务端 | SMTP 配置；未配置时邮件仅写日志（`log` 模式） |

---

## 1. 服务端 HTTP API（`cmd/server`）

基础地址默认 `http://127.0.0.1:8787`。下表「鉴权」列含义：

- `无`：无身份校验
- `限流`：仅公共限流（`protectPublic`）
- `Bearer`：用户登录令牌
- `可选令牌`：`authorizeWS` 规则
- `管理员`：`Authorization: Bearer <BAREZEN_ADMIN_TOKEN>`

### 1.1 健康检查与静态页面

#### `GET /health`

无鉴权、无限流。返回服务存活信息。

```json
{"ok": true, "service": "tnt-server", "version": "0.1.0"}
```

#### `GET /api/version`

无鉴权。返回当前发布版本信息（`versionInfo`）；非 GET 返回 `405`。

```json
{
  "version": "0.1.0",
  "channel": "stable",
  "downloadUrl": "https://example.com/tnt.apk",
  "notes": "修复若干问题",
  "forceUpdate": false,
  "platforms": {"android": "https://example.com/app.apk"},
  "updatedAt": 1798348800
}
```

#### `GET /api/telemetry/status`

无鉴权。返回遥测开关状态；非 GET 返回 `405`。

```json
{"enabled": true, "accepted": true}
```

#### 静态 Web 页面

| 路径 | 说明 |
| --- | --- |
| `GET /app/` | 302 重定向到 `/login.html` |
| `GET /oauth/device` | 设备授权确认页（`webapp/dist/site/device.html`），登录后确认设备码 |
| `GET /` 及其它非 API 路径 | 从 `webapp/dist/site` 提供静态文件，未命中时回退 `index.html` |
| `GET /admin`、`/admin/` | 返回内嵌管理后台 HTML；`/admin/` 会重定向到 `/admin` |

服务端 Web 路由不会接管 `/api/`、`/ws`、`/link-pair`、`/health`（直接 404）。

#### `GET /admin`

返回内嵌管理后台页面（HTML，`Cache-Control: no-store`）。若路径不是精确 `/admin` 则 302 到 `/admin`。

---

### 1.2 账号与认证

#### `POST /api/auth/register`

限流。严格 JSON 请求体：

| 字段 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| `email` | string | 是 | 合法邮箱，服务端转小写 |
| `password` | string | 是 | 至少 8 个 Unicode 字符 |
| `name` | string | 否 | 为空时取邮箱 `@` 前部分 |

成功响应 `200`：

```json
{
  "token": "b1f0...64位hex",
  "user": {
    "email": "alice@example.com",
    "name": "alice",
    "plan": "Free",
    "disabled": false,
    "verified": false,
    "createdAt": 1798348800
  }
}
```

错误：`400 邮箱格式不正确`、`400 密码至少 8 位`、`409 该邮箱已注册`、`405 method not allowed`、`413 请求体过大`、`400 包含未知字段`、`400 invalid body`。

#### `POST /api/auth/login`

限流。严格 JSON：`{"email": "...", "password": "..."}`。

成功响应与注册相同（新令牌 + `user`）。

错误：`400 邮箱格式不正确`、`400 密码至少 8 位`、`401 邮箱或密码不正确`、`403 该账号已被禁用`、`405`。

#### `POST /api/auth/logout`

限流。令牌可来自 `Authorization: Bearer`，或 JSON 请求体 `{"token":"..."}`。

```json
{"ok": true}
```

错误：`401 unauthorized`（缺少令牌或令牌不存在）、`405`。

#### `POST /api/auth/refresh`

限流。令牌来源同上。成功时作废旧令牌并签发新令牌：

```json
{
  "token": "9d7c...",
  "user": {
    "email": "alice@example.com",
    "name": "alice",
    "plan": "Free",
    "disabled": false,
    "verified": false,
    "createdAt": 1798348800
  }
}
```

错误：`401 unauthorized`（缺令牌、令牌无效或账号被禁用）、`405`。

#### `POST /api/auth/forgot`

限流。严格 JSON：`{"email": "..."}`。无论邮箱是否注册均返回：

```json
{"ok": true}
```

已注册时生成 30 分钟有效的重置令牌并尝试发送邮件（`/app/?reset=<token>`）。错误：`400 邮箱格式不正确`、`405`、`500 failed to record reset token`。

#### `POST /api/auth/reset`

限流。严格 JSON：

| 字段 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| `token` | string | 是 | 重置令牌，一次性消费 |
| `password` | string | 是 | 新密码（≥8 字符） |
| `newPassword` | string | 否 | `password` 为空时的别名 |
| `email` | string | 否 | 若提供则校验格式 |

成功 `{"ok": true}`，并吊销该用户全部现有登录令牌。

错误：`400 邮箱格式不正确`、`400 密码至少 8 位`、`400 invalid or expired token`、`405`、`500 failed to persist users`。

#### `POST /api/auth/verify-email`

限流。严格 JSON：`{"token":"..."}`。令牌 24 小时内有效，一次性消费。

```json
{
  "ok": true,
  "verified": true,
  "user": {
    "email": "alice@example.com",
    "name": "alice",
    "plan": "Free",
    "disabled": false,
    "verified": true,
    "createdAt": 1798348800
  }
}
```

错误：`400 invalid or expired token`、`405`、`500 failed to persist users`。

#### `GET /api/me`

需要 Bearer。任意方法均可命中（未校验方法）。响应同时包含 `user` 对象与平铺字段：

```json
{
  "user": {"email": "alice@example.com", "name": "alice", "plan": "Free", "disabled": false, "verified": true, "createdAt": 1798348800},
  "email": "alice@example.com",
  "name": "alice",
  "plan": "Free",
  "verified": true
}
```

错误：`401 unauthorized`、`403 该账号已被禁用`。

#### `GET /api/usage`

需要 Bearer。按当前账号绑定的安装 ID 汇总遥测用量（单价 3.8 元/百万 token）。

```json
{
  "tokens": {"total": 12000, "input": 8000, "output": 4000, "cacheRead": 0},
  "cost": 0.05,
  "days": [{"label": "2026-12-27", "tokens": 12000, "cost": 0.05}],
  "models": [{"name": "claude-opus-5-5", "tokens": 12000, "cost": 0.05}]
}
```

错误：`401 unauthorized`、`403 该账号已被禁用`。

#### `GET /api/quota`

需要 Bearer。返回当日套餐配额与用量。

```json
{
  "plan": "Free",
  "limit": 100000,
  "used": 12000,
  "remaining": 88000,
  "date": "2026-12-27",
  "resetAt": 1798416000,
  "exceeded": false
}
```

套餐上限：`Free` 100,000 / 日，`Pro` 1,000,000 / 日，`Team` 5,000,000 / 日。错误：`401 unauthorized`、`403 该账号已被禁用`。

---

### 1.3 OAuth2 设备授权（CLI / 插件登录）

三个端点均为限流 + 严格 JSON（请求体为空时 `/api/oauth/device/code` 允许无 body）。

#### `POST /api/oauth/device/code`

| 字段 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| `client_id` | string | 否 | 客户端标识 |
| `client_name` | string | 否 | 客户端名称 |
| `scope` | string | 否 | 授权范围（当前仅记录） |

成功响应：

```json
{
  "device_code": "a3f1...64位hex",
  "user_code": "ABCD-EFGH",
  "verification_uri": "http://127.0.0.1:8787/oauth/device",
  "verification_uri_complete": "http://127.0.0.1:8787/oauth/device?user_code=ABCD-EFGH",
  "expires_in": 600,
  "interval": 5
}
```

错误：`405`、`500 store unavailable`、`500 store error`、`500 failed to save device code`。

#### `POST /api/oauth/device/approve`

网页确认页 `/oauth/device` 提交此接口。请求头带 `Authorization: Bearer <会话令牌>` 时直接按该会话确认，`email`/`password` 可省略；否则校验账号密码。

| 字段 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| `user_code` | string | 是 | 用户码，忽略大小写与 `-`/空格 |
| `email` | string | 否 | 已注册账号邮箱（无会话令牌时必填） |
| `password` | string | 否 | 账号密码（无会话令牌时必填） |

成功响应：

```json
{
  "ok": true,
  "user": {"email": "alice@example.com", "name": "alice", "plan": "Free", "disabled": false, "verified": true, "createdAt": 1798348800}
}
```

错误：`400 邮箱格式不正确`、`400 密码至少 8 位`、`400 缺少用户码`、`400 授权码不存在或已过期`、`401 邮箱或密码不正确`、`403 该账号已被禁用`、`409 该授权码已被使用`、`405`、`500`。

#### `POST /api/oauth/device/token`

客户端轮询兑换令牌。

| 字段 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| `device_code` | string | 是 | 设备码（`grant_type=refresh_token` 时不需要） |
| `grant_type` | string | 否 | RFC 8628 字段；`refresh_token` 表示续期 |
| `refresh_token` | string | 否 | 续期用的刷新令牌，轮换后旧值立即失效 |
| `client_id` | string | 否 | 当前忽略 |

成功响应（`refresh_token` 与设备码流程相同）：

```json
{
  "access_token": "4c1e...48位hex",
  "token": "4c1e...48位hex",
  "refresh_token": "9b2d...48位hex",
  "expires_in": 2592000,
  "token_type": "Bearer",
  "user": {"email": "alice@example.com", "name": "alice", "plan": "Free", "disabled": false, "verified": true, "createdAt": 1798348800}
}
```

轮询中的 `400` JSON 错误信息（`error` 字段直接为以下字符串之一）：

| `error` | 含义 |
| --- | --- |
| `invalid_request` | 缺少 `device_code` |
| `invalid_grant` | 设备码不存在或已被兑换 |
| `expired_token` | 设备码已过期 |
| `authorization_pending` | 用户尚未批准 |
| `slow_down` | 轮询间隔小于 5 秒 |
| `access_denied` | 授权被拒绝或账号被禁用 |

其它错误：`405`、`500 store unavailable/store error`。

---

### 1.4 遥测、反馈与设备推送注册

#### `POST /api/telemetry/batch`

限流，不要求登录。请求体上限 8 MiB，非严格解析；服务端按白名单清洗后存储。

顶层允许字段：

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `installationId` | string | 安装实例 ID |
| `clientVersion` | string | 客户端版本 |
| `os` | string | 操作系统 |
| `day` | string | 日期 `YYYY-MM-DD` |
| `entries` | array | 条目数组 |

`entries[]` 仅保留：`agentId`、`modelId`、`requests`、`tokensIn`、`tokensOut`、`day`、`os`；其余字段丢弃。

示例请求：

```json
{
  "installationId": "inst-123",
  "clientVersion": "1.261220.1",
  "os": "android",
  "day": "2026-12-27",
  "entries": [
    {"agentId": "claude-code", "modelId": "claude-opus-5-5", "requests": 3, "tokensIn": 8000, "tokensOut": 4000, "day": "2026-12-27"}
  ]
}
```

遥测被管理员关闭时：

```json
{"ok": false, "disabled": true}
```

正常响应：

```json
{"ok": true}
```

错误：非 POST 返回纯文本 `405 method not allowed`；超限 `413 {"error":"请求体过大"}`；无效 JSON `400 {"error":"invalid body"}`。

#### `POST /api/feedback`

无鉴权、无限流，非严格 JSON，1 MiB 上限。

| 字段 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| `comment` | string | 是 | 反馈内容（去空白后非空） |
| `email` / `name` | string | 否 | 用户信息 |
| `appVersion` / `os` / `device` | string | 否 | 环境信息 |

成功：`{"ok": true}`。

错误：`405`、`400 comment required`、`400 invalid body`、`413`、`500 storage unavailable/storage failed`。

#### `POST /api/devices/register`

无鉴权、无限流，非严格 JSON 解码。

| 字段 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| `token` | string | 是 | 推送令牌；为空时使用 `pushToken` |
| `deviceId` | string | 否 | 设备 ID |
| `displayName` | string | 否 | 设备名称 |
| `platform` | string | 否 | 平台 |
| `lastSeen` | int64 | 否 | 最后活跃时间；为 0 时使用 `lastActiveAt` |

成功响应（设备令牌会回显在 `device.token`，文档示例中省略）：

```json
{
  "ok": true,
  "device": {
    "deviceId": "dev-01",
    "displayName": "Pixel 9",
    "platform": "android",
    "lastSeen": 1798348800
  }
}
```

错误：`405`、`400 invalid body`、`400 token required`。

---

### 1.5 设备配对与连接请求（`/link-pair/v0`）

所有端点均限流、无登录鉴权。

#### `GET /link-pair/v0/machines`

返回固定模拟的机器列表：

```json
{
  "machines": [
    {
      "machineId": "machine-local",
      "name": "linan",
      "platform": "linux",
      "online": true,
      "ides": [
        {"ideInstanceId": "ide-1", "name": "TNT Host", "projects": ["demo"]}
      ]
    }
  ]
}
```

#### `POST /link-pair/v0/pairing`

创建配对码。请求体可省略，可带 `{"hostId":"...","deviceId":"..."}`（当前忽略）。配对码 5 分钟有效、6 位字符（去除易混淆字符）。

```json
{
  "code": "K7M2QX",
  "expiresAt": "2026-12-27T06:05:00Z",
  "expiresInSeconds": 300,
  "relayUrl": "ws://127.0.0.1:8787/ws",
  "qrPayload": "tnt://pair?code=K7M2QX&host=127.0.0.1%3A8787"
}
```

#### `GET /link-pair/v0/pairing?code=<code>`

查询配对码状态。状态可能为 `pending`、`scanned`、`paired`、`expired`。

```json
{
  "code": "K7M2QX",
  "status": "pending",
  "expiresAt": "2026-12-27T06:05:00Z",
  "expiresInSeconds": 184,
  "hostPublicKey": "base64...",
  "e2ee": {
    "protocol": "Noise_XX_25519_ChaChaPoly_SHA256",
    "hostPublicKey": "base64..."
  },
  "pairing": {
    "code": "K7M2QX",
    "status": "pending",
    "expiresAt": "2026-12-27T06:05:00Z",
    "hostPublicKey": "base64..."
  }
}
```

已配对时额外包含 `deviceId`，且 `expiresInSeconds` 为 0。

错误：`400 code required`、`404 pairing code not found`、`405`。

#### `POST /link-pair/v0/pairing/claim`

认领配对码。请求体（非严格解析）：

| 字段 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| `code` | string | 是 | 配对码 |
| `scanOnly` | bool | 否 | 仅扫码、不登记设备 |
| `deviceId` | string | 否 | 指定设备 ID；不传则自动生成 `dev-<hex>` |
| `displayName` | string | 否 | 设备名称；缺省回退 `model`，再缺省 `Device` |
| `platform` | string | 否 | 平台；缺省 `unknown` |
| `publicKey` | string | 否 | 设备公钥（base64 形式，服务端会校验格式） |
| `installationKey` | string | 否 | 安装密钥（会触发登记设备） |
| `model` | string | 否 | 型号，作为 `displayName` 的回退值 |

行为：
- 若 `scanOnly=true`，或所有设备信息字段均为空，则仅把状态改为 `scanned`，响应为状态对象 + `"ok": true`，不含 `device`。
- 否则校验公钥、登记设备、状态改为 `paired`，并注册到推送设备表。

成功响应示例：

```json
{
  "code": "K7M2QX",
  "status": "paired",
  "expiresAt": "2026-12-27T06:05:00Z",
  "expiresInSeconds": 0,
  "hostPublicKey": "base64...",
  "e2ee": {"protocol": "Noise_XX_25519_ChaChaPoly_SHA256", "hostPublicKey": "base64..."},
  "pairing": {"code": "K7M2QX", "status": "paired", "expiresAt": "2026-12-27T06:05:00Z", "hostPublicKey": "base64...", "deviceId": "dev-3f9a1c2b4d"},
  "deviceId": "dev-3f9a1c2b4d",
  "ok": true,
  "device": {
    "id": "dev-3f9a1c2b4d",
    "deviceId": "dev-3f9a1c2b4d",
    "displayName": "Pixel 9",
    "platform": "android",
    "pairedAt": 1798349100,
    "lastSeen": 1798349100,
    "revoked": false,
    "publicKey": "base64..."
  }
}
```

错误：`400 invalid public key`、`404 pairing code not found`、`409 pairing code already paired` / `device id already exists`、`410`（配对码过期，响应为状态对象 + `error` 字段）、`405`、`500 failed to pair device`。

#### `GET /link-pair/v0/devices`

可选查询参数 `includeRevoked=true` 或 `1`。

```json
{
  "devices": [
    {"id": "dev-01", "deviceId": "dev-01", "displayName": "Pixel 9", "platform": "android", "pairedAt": 1798349100, "lastSeen": 1798349100, "revoked": false}
  ],
  "total": 1
}
```

错误：`405`。

#### `DELETE /link-pair/v0/devices/{deviceId}`

吊销设备并将其 `pending` 连接请求标记为 `revoked`。设备 ID 需 URL 转义。

```json
{
  "ok": true,
  "device": {"id": "dev-01", "deviceId": "dev-01", "displayName": "Pixel 9", "platform": "android", "pairedAt": 1798349100, "lastSeen": 1798349100, "revoked": true}
}
```

错误：`400 device id required`、`404 device not found`、`405`、`500`。

#### `GET /link-pair/v0/connect-requests`

查询参数：`deviceId`（可选过滤）、`status`（可选过滤，如 `pending`/`accepted`/`revoked`）。

```json
{
  "requests": [
    {
      "requestId": "req-9b3c...",
      "id": "req-9b3c...",
      "deviceId": "dev-01",
      "machineId": "machine-local",
      "ideInstanceId": "ide-1",
      "protocol": "ahp",
      "status": "pending",
      "createdAt": 1798349200
    }
  ],
  "total": 1
}
```

#### `POST /link-pair/v0/connect-requests`

创建设备连接请求。

| 字段 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| `deviceId` | string | 是 | 已配对设备 ID |
| `machineId` | string | 否 | 缺省 `machine-local` |
| `ideInstanceId` | string | 否 | 缺省 `ide-1` |
| `sessionId` | string | 否 | 目标会话 |
| `protocol` | string | 否 | 缺省 `ahp` |

成功直接返回连接请求对象（不包裹 `requests`），示例同上一节。同时刷新设备 `lastSeen`。

错误：`404 device not found`、`403 device revoked`、`405`、`400 invalid body`、`500`。

#### `POST /link-pair/v0/connect-requests/{requestId}/accept`

接受连接请求，生成中继会话授权。

| 字段 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| `sessionId` | string | 否 | 覆盖请求上的 `sessionId` |

成功响应示例：

```json
{
  "requestId": "req-9b3c...",
  "id": "req-9b3c...",
  "deviceId": "dev-01",
  "machineId": "machine-local",
  "ideInstanceId": "ide-1",
  "sessionId": "s-1",
  "protocol": "ahp",
  "status": "accepted",
  "createdAt": 1798349200,
  "acceptedAt": 1798349300,
  "relaySession": {
    "sid": "sid-5d1e...",
    "relayUrl": "ws://127.0.0.1:8787/ws",
    "token": "64位hex",
    "expiresAt": 1801951300000,
    "protocol": "ahp"
  }
}
```

说明：已接受的请求再次调用会幂等返回同一对象；中继会话 TTL 1 小时，`expiresAt` 为毫秒时间戳。

错误：`400 request id required`、`404 connect request not found`、`403 device not found/device revoked`、`409 connect request already handled`、`405`、`500`。

---

### 1.6 E2EE 演示

#### `GET /api/e2ee/handshake?message=<text>`

无鉴权。`message` 缺省为 `tnt e2ee echo`，长度上限 256 字节。执行一次 Noise XX 握手与加密回声。

`/ws` 上的 Noise XX 握手帧格式、Base64 传输封装与主机密钥存储见 `docs/e2ee.md`；开启强制加密后 `/ws` 拒绝明文连接（关闭码 `1008`，原因 `e2ee required`）。

```json
{
  "ok": true,
  "protocol": "Noise_XX_25519_ChaChaPoly_SHA256",
  "echo": "hello",
  "initiatorPublicKey": "base64...",
  "responderPublicKey": "base64...",
  "handshakeMessages": 3,
  "handshakeBytes": 96,
  "ciphertextBytes": 21,
  "initiatorSendNonce": 1,
  "responderSendNonce": 1
}
```

错误：`400 message too long`、`405`、`500 e2ee handshake failed`。

---

### 1.7 会话搜索

#### `GET /api/search?q=<query>&limit=<n>`

可选令牌（`authorizeWS`）。在会话标题与轮次文本中搜索；`limit` 可选、正整数，用于截断结果。

空查询响应：

```json
{"query": "", "items": []}
```

命中示例（`SearchResult`）：

```json
{
  "query": "payment",
  "items": [
    {
      "id": "s-3",
      "title": "Fix payment flow bug",
      "repo": "petclinic",
      "status": "running",
      "agent": "claude-code",
      "model": "claude-opus-5-5",
      "updatedAt": 1798348800000,
      "snippet": "…payment flow…",
      "matches": 2
    }
  ]
}
```

错误：`401 unauthorized`（可选令牌规则）、`405`、`503 server not ready`。

---

### 1.8 附件下载

#### `GET|HEAD /api/attachments/{id}`

无鉴权（`Authorization` 头仅被忽略）。`id` 必须是 64 位小写十六进制 SHA-256，否则直接 `404`。响应为文件内容流，支持 `Range` 与 `HEAD`。

响应头：

```
Content-Type: <附件 MIME>
X-Content-Type-Options: nosniff
Content-Disposition: inline; filename*=UTF-8''<URL 编码文件名>
```

错误：`404 attachment not found`、`405`、`503 server not ready`。

附件在 `sendMessage` 时上传，限制见 [3.4.1](#341-sendmessage--startturn--prompt--sendprompt)。附件内容默认存储在 `BAREZEN_DATA_DIR/attachments/` 本地文件系统；配置 `BAREZEN_S3_ENDPOINT`、`BAREZEN_S3_BUCKET`、`BAREZEN_S3_KEY`、`BAREZEN_S3_SECRET`（可选 `BAREZEN_S3_REGION`，默认 `us-east-1`）后改为读写 S3 兼容对象存储（path-style HTTP + Signature V4 签名）；配置不完整时回退本地存储，下载接口行为不变。

附件二进制默认保存在本地 `<BAREZEN_DATA_DIR>/attachments/<会话ID>/<sha256>.<ext>`；配置 `BAREZEN_S3_*` 后由存储适配器改用 S3 兼容对象存储，下载接口仍从当前存储适配器读取并保持相同响应行为。

---

### 1.9 自动化任务

自动化接口无登录鉴权（不由 `requireAdmin` 包装）。

数据模型：

```json
{
  "id": "auto-abc123",
  "name": "每日巡检",
  "prompt": "检查仓库并总结变更",
  "repo": "demo",
  "cron": "@every 1h",
  "enabled": true,
  "lastRun": 1798348800000,
  "nextRun": 1798352400000,
  "createdAt": 1798348800000,
  "updatedAt": 1798348800000
}
```

`cron` 支持 `@every <duration>`（如 `@every 15m`、`@every 1h`）或标准五字段（分 时 日 月 星期）表达式。

#### `GET /api/automations`

返回 `{"automations": [ ... ]}`，空列表返回 `[]`。错误：`405`。

#### `POST /api/automations`

请求体字段：

| 字段 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| `prompt` | string | 是 | 执行提示词 |
| `cron` | string | 是 | 调度表达式 |
| `name` | string | 否 | 缺省取 prompt 前 48 字符 |
| `repo` | string | 否 | 缺省 `demo` |
| `enabled` | bool | 否 | 缺省 `true` |

成功返回 `201`：

```json
{"automation": {"id": "auto-abc123", "name": "每日巡检", "prompt": "检查仓库并总结变更", "repo": "demo", "cron": "@every 1h", "enabled": true, "nextRun": 1798352400000, "createdAt": 1798348800000, "updatedAt": 1798348800000}}
```

错误：`400 invalid body`、`400 prompt is required`、`400` + cron 解析错误（如 `cron expression must have 5 fields, got N`、`cron expression never matches`）、`405`。

#### `GET /api/automations/{id}`

返回 `{"automation": {...}}`。错误：`404 automation not found`、`405`。

#### `PATCH|PUT /api/automations/{id}`

部分更新，字段均为可选：`name`、`prompt`、`repo`、`cron`、`enabled`。

```json
{"automation": {"id": "auto-abc123", "enabled": false, "nextRun": 0}}
```

错误：`404 automation not found`、`400 invalid body`、`400 name cannot be empty` / `prompt cannot be empty` / cron 错误、`405`。

#### `DELETE /api/automations/{id}`

```json
{"ok": true}
```

错误：`404 automation not found`、`405`。

#### `POST /api/automations/{id}/run`

立即以 `trigger: "manual"` 执行一次。成功返回：

```json
{
  "run": {
    "id": "run-abc123",
    "automationId": "auto-abc123",
    "sessionId": "s-12",
    "trigger": "manual",
    "status": "ok",
    "startedAt": 1798348800000,
    "finishedAt": 1798348801200
  }
}
```

执行失败时返回 `500`：

```json
{
  "run": {"id": "run-abc123", "automationId": "auto-abc123", "trigger": "manual", "status": "error", "error": "dispatcher not configured", "startedAt": 1798348800000, "finishedAt": 1798348800001},
  "error": "dispatcher not configured"
}
```

错误：`404 automation not found`、`405`。

#### `GET /api/automations/{id}/runs`

按时间从旧到新返回运行记录：`{"runs": [ ... ]}`。错误：`404 automation not found`、`405`。

---

### 1.10 版本控制、仓库连接与评审

#### `GET /api/vcs/status`

无鉴权。返回工作区 Git 状态；非仓库时 `isRepo: false`。

```json
{
  "workspace": "/home/lin/All_projects/Javaproject/TNT",
  "isRepo": true,
  "branch": "master",
  "files": [
    {"path": "go/cmd/server/main.go", "status": "M", "staged": false, "additions": 3, "deletions": 1}
  ]
}
```

#### `GET /api/vcs/diff?path=<relativePath>`

无鉴权。`path` 为空时返回全部差异。

```json
{"path": "go/cmd/server/main.go", "diff": "diff --git ..."}
```

#### `POST /api/repos/connect`

无鉴权。保存 GitHub 仓库连接；仅支持 `provider: "github"`。若带 `token`，需要配置 `BAREZEN_SECRET_KEY` 才能加密存储。

| 字段 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| `provider` | string | 是 | 仅 `github`（大小写不敏感） |
| `owner` | string | 是 | 仓库所有者 |
| `name` | string | 是 | 仓库名 |
| `token` | string | 否 | 访问令牌，仅加密存储，不回传 |

```json
{
  "ok": true,
  "repo": {
    "id": "repo-1",
    "provider": "github",
    "owner": "linanwanttodo",
    "name": "tnt",
    "hasToken": true,
    "createdAt": 1798348800,
    "updatedAt": 1798348800
  }
}
```

错误：`400 invalid body`、`400 仅支持 github 仓库连接`、`400 缺少有效的 owner 或 name`、`500 服务端未配置 BAREZEN_SECRET_KEY，无法加密访问令牌`、`500 令牌加密失败`、`500 保存仓库连接失败`、`405`。

#### `GET /api/repos`

```json
{"repos": [{"id": "repo-1", "provider": "github", "owner": "linanwanttodo", "name": "tnt", "hasToken": true, "createdAt": 1798348800}]}
```

#### `DELETE /api/repos?id=<id>` 或 `DELETE /api/repos?provider=github&owner=<owner>&name=<name>`

```json
{"ok": true}
```

错误：`400 缺少仓库连接 id 或 owner/name`、`404 repo connection not found`、`405`。

#### `GET /api/repos/{id}`

```json
{"repo": {"id": "repo-1", "provider": "github", "owner": "linanwanttodo", "name": "tnt", "hasToken": true, "createdAt": 1798348800}}
```

错误：`404 not found`、`404 repo connection not found`、`405`。

#### `DELETE /api/repos/{id}`

```json
{"ok": true}
```

错误：`404 not found`、`404 repo connection not found`、`405`。

#### `GET /api/review/prs`

无鉴权。汇总 `BAREZEN_REVIEW_PRS`/`BAREZEN_PRS` 环境变量提供的静态 PR 与已连接仓库的 GitHub 开放 PR。

- 默认返回 PR 数组：`[{"number": 42, "title": "...", "repository": "owner/name", "headSha": "...", ...}]`
- `?meta=1` 或 `?envelope=1` 返回包装对象：

```json
{
  "prs": [{"number": 42, "title": "Add pairing", "repository": "owner/name", "author": "lin", "branch": "feat/x", "state": "open", "url": "https://github.com/owner/name/pull/42", "headSha": "abc1234", "draft": false}],
  "available": true,
  "reason": ""
}
```

响应头：`X-TNT-Review-Available: true|false`，`X-TNT-Review-Flag: ok|no_token|github_error`。

错误：`405`。

#### `GET /api/review/checks?pr=<number>`

无鉴权。`pr` 必须为正整数。

```json
{
  "pr": 42,
  "checks": [
    {"pr": 42, "repository": "owner/name", "name": "build", "status": "completed", "conclusion": "success", "url": "https://github.com/owner/name/runs/1"}
  ],
  "available": true,
  "reason": ""
}
```

错误：`400 缺少有效的 pr 参数`、`405`。

---

### 1.11 管理后台

除 `POST /api/admin/login` 外，所有 `/api/admin/*` 都需要 `Authorization: Bearer <BAREZEN_ADMIN_TOKEN>`（默认 `admin-test-token`）；未授权返回 `401 {"error":"unauthorized"}`。

#### `POST /api/admin/login`

请求体：`{"token": "..."}` 或 `{"password": "..."}`。

成功：`{"ok": true, "token": "admin-test-token"}`。

错误：`400 invalid body`、`401 invalid admin token`、`405`。

#### `GET /api/admin/users?q=<keyword>`

按邮箱/名称/套餐子串过滤，按创建时间倒序。

```json
{
  "users": [
    {"email": "alice@example.com", "name": "alice", "plan": "Free", "disabled": false, "verified": true, "createdAt": 1798348800}
  ],
  "total": 1
}
```

错误：`405`。

#### `POST /api/admin/users/disable`

请求体：`{"email": "...", "disabled": true|false}`；省略 `disabled` 时切换当前状态。

```json
{"ok": true, "user": {"email": "alice@example.com", "name": "alice", "plan": "Free", "disabled": true, "verified": true, "createdAt": 1798348800}}
```

错误：`400 invalid body`、`400 email required`、`404 user not found`、`500 failed to persist users`、`405`。

#### `POST /api/admin/users/plan`

请求体：`{"email": "...", "plan": "free|pro|team"}`。

```json
{
  "ok": true,
  "user": {"email": "alice@example.com", "name": "alice", "plan": "Team", "disabled": false, "verified": true, "createdAt": 1798348800},
  "quota": {"plan": "Team", "limit": 5000000, "used": 12000, "remaining": 4988000, "date": "2026-12-27", "resetAt": 1798416000, "exceeded": false}
}
```

错误：`400 invalid body`、`400 email required`、`400 invalid plan: must be free, pro or team`、`404 user not found`、`500 failed to persist users`、`405`。

#### `DELETE /api/admin/users/{email}`

删除用户并吊销其所有登录令牌。邮箱需 URL 转义。

```json
{"ok": true, "email": "alice@example.com"}
```

错误：`400 email required`、`404 user not found`、`500 failed to persist users`、`405`。

#### `GET /api/admin/telemetry/summary`

```json
{
  "enabled": true,
  "totals": {"batches": 4, "entries": 20, "requests": 12, "tokensIn": 9000, "tokensOut": 4500, "installations": 2},
  "byAgent": [{"agentId": "claude-code", "count": 12, "requests": 12, "tokensIn": 9000, "tokensOut": 4500}],
  "byModel": [{"modelId": "claude-opus-5-5", "count": 12, "requests": 12, "tokensIn": 9000, "tokensOut": 4500}],
  "byOS": [{"os": "android", "count": 20, "requests": 12, "tokensIn": 9000, "tokensOut": 4500}],
  "byDay": [{"day": "2026-12-27", "count": 20, "requests": 12, "tokensIn": 9000, "tokensOut": 4500}]
}
```

错误：`405`。

#### `GET /api/admin/telemetry/timeseries`

```json
{
  "series": [{"day": "2026-12-27", "entries": 20, "requests": 12, "tokensIn": 9000, "tokensOut": 4500, "tokens": 13500}],
  "topAgents": [{"agentId": "claude-code", "count": 12, "requests": 12, "tokensIn": 9000, "tokensOut": 4500, "tokens": 13500}],
  "topModels": [{"modelId": "claude-opus-5-5", "count": 12, "requests": 12, "tokensIn": 9000, "tokensOut": 4500, "tokens": 13500}],
  "osSplit": [{"os": "android", "count": 20, "requests": 12, "tokensIn": 9000, "tokensOut": 4500, "tokens": 13500}],
  "sessions": {"active": 1, "total": 4},
  "installations": 2
}
```

错误：`405`。

#### `POST /api/admin/telemetry/toggle`

请求体可省略。支持 `{"enabled": true}` 或 `{"off": true}`；均省略时切换开关。关闭遥测会创建 `data/telemetry-off` 标记文件。

```json
{"ok": true, "enabled": true}
```

错误：`400 invalid body`、`405`、`500 failed to toggle telemetry / failed to create data dir`。

#### `GET /api/admin/version`

返回 `versionInfo`，字段见 [1.1 `GET /api/version`](#get-apiversion)。

#### `POST /api/admin/version`

更新版本信息，请求体为 `versionInfo`；`version` 必填。

```json
{"ok": true, "version": {"version": "0.2.0", "channel": "stable", "downloadUrl": "https://example.com/app.apk", "notes": "新版本", "forceUpdate": false, "updatedAt": 1798348800}}
```

错误：`400 invalid body`、`400 version required`、`500 failed to save version`、`405`。

#### `GET /api/admin/push/devices`

```json
{"devices": [{"deviceId": "dev-01", "displayName": "Pixel 9", "platform": "android", "lastSeen": 1798349100}], "total": 1}
```

错误：`405`。

#### `GET /api/admin/push/queue`

```json
{
  "queue": [
    {"id": "push-1a2b3c4d", "deviceId": "all", "platform": "all", "title": "Task complete", "body": "The agent finished a turn (session s-1).", "event": "chat/turnComplete", "chatId": "s-1", "status": "queued", "createdAt": 1798348800}
  ],
  "total": 1
}
```

错误：`405`。

#### `POST /api/admin/push/dispatch`

请求体：`{"id": "push-..."}` 或 `{"ids": ["push-..."]}`；当前仅将队列记录标记为已派发，不实际调用 FCM/APNs。

```json
{"ok": true, "dispatched": 1, "remaining": 0}
```

错误：`400 invalid body`、`405`、`500 failed to dispatch push queue`。

#### `POST /api/admin/push/test`

向推送队列写入一条测试记录。

| 字段 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| `deviceId` | string | 否 | 缺省 `all` |
| `platform` | string | 否 | 缺省 `all` |
| `title` | string | 否 | 缺省 `TNT test` |
| `body` | string | 否 | 缺省 `Test notification from admin console`；为空时回退 `message` |
| `message` | string | 否 | `body` 的别名 |

```json
{
  "ok": true,
  "record": {"id": "push-1a2b3c4d", "deviceId": "all", "platform": "all", "title": "TNT test", "body": "Test notification from admin console", "status": "queued", "createdAt": 1798348800}
}
```

错误：`400 invalid body`、`405`、`500 failed to create data dir / failed to write push log`。

#### `GET /api/admin/metrics`

```json
{
  "totalUsers": 12,
  "activeSessions": 1,
  "totalSessions": 4,
  "telemetryBatches": 8,
  "pushesQueued": 2,
  "pushesDispatched": 1,
  "pushesPending": 1,
  "uptime": 3600,
  "uptimeSeconds": 3600
}
```

错误：`405`。

#### `POST /api/admin/mail/test`

严格 JSON：

| 字段 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| `to` | string | 是 | 收件邮箱；为空时回退 `email` |
| `subject` | string | 否 | 缺省 `TNT 测试邮件` |
| `body` | string | 否 | 缺省固定中文测试文案；为空时回退 `message` |
| `email` / `message` | string | 否 | 别名 |

```json
{"ok": true, "to": "alice@example.com", "mode": "log"}
```

`mode` 为 `smtp`（已配置 SMTP）或 `log`（未配置，仅记录日志）。

错误：`400 邮箱格式不正确`、`400 invalid body`、`400 包含未知字段`、`405`、`502 邮件发送失败: <原因>`。

---

## 3. AHP 协议（JSON-RPC 2.0 over WebSocket）

### 3.1 端点与鉴权

- 服务端：`ws://127.0.0.1:8787/ws`（TLS 下为 `wss://`）
- 桌面端：`ws://127.0.0.1:8788/ws`（上游可达时透明代理到服务端，否则使用本地 Hub）

服务端在 HTTP 升级阶段校验：

- `?token=<userToken>` 或 `Authorization: Bearer <userToken>`；
- 携带令牌时必须有效且账号未被禁用，否则 HTTP `401 {"error":"unauthorized"}`；
- 未携带令牌时，仅 `BAREZEN_REQUIRE_AUTH` 未开启才允许匿名连接；
- 通过账号令牌连接后，`initialize` 响应会带 `authenticated: true` 与 `email`，并在 `createSession` / `sendMessage` 时校验当日 token 配额。

桌面端本地 Hub 不做令牌校验；上游代理模式下由上游校验。

开启强制加密（`BAREZEN_REQUIRE_ENCRYPTION` 或主机 `requireEncryption` 设置）后，`/ws` 首帧必须为 Noise XX 握手消息，否则以关闭码 `1008` 拒绝（`e2ee required`）；握手与 Base64 密文帧格式见 `docs/e2ee.md`。

### 3.2 帧格式

**请求**：

```json
{"jsonrpc": "2.0", "id": 1, "method": "ping", "params": {}}
```

**成功响应**：

```json
{"jsonrpc": "2.0", "id": 1, "result": {}}
```

**错误响应**：

```json
{"jsonrpc": "2.0", "id": 1, "error": {"code": -32001, "message": "session not found"}}
```

**服务端事件（通知，无 `id`）**：

```json
{"jsonrpc": "2.0", "method": "chat/delta", "params": {"chat": "s-1", "turnId": "turn-1798348800000", "partId": "turn-1798348800000-part-1", "content": "Working"}}
```

限制与解析：

- `id` 必须为整数（`int64`）；可省略，但响应中不会带 `id`。
- 单条消息超过 256 KiB 时返回错误 `-32600`，消息 `"payload too large"`；例外：`params.action.attachments` 非空的上传请求允许更大负载。
- 读取硬上限 32 MiB，超出会关闭连接。
- 非法 JSON 返回 `{"jsonrpc":"2.0","error":{"code":-32700,"message":"invalid json"}}`（无 `id`）。
- 未知方法返回 `{"jsonrpc":"2.0","id":<id>,"error":{"code":-32601,"message":"Method not found: <name>"}}`。

### 3.3 频道常量

| 常量 | 值 | 用途 |
| --- | --- | --- |
| `ChannelRoot` | `ahp-root://` | 根频道 |
| `ChannelSession` | `ahp-session:/` | 会话频道前缀，后接 session ID |
| `ChannelChat` | `ahp-chat:/` | 聊天频道前缀，后接 chat/session ID |
| `ChannelTerminal` | `ahp-terminal:/` | 终端频道前缀（预留） |
| `ChannelChanges` | `ahp-changeset:/` | 变更集频道前缀（预留） |

`subscribe` / `fetchTurns` / `dispatchAction` 中的 chat/session ID 从 `ahp-chat:/<id>` 或 `ahp-session:/<id>` 中截取；`fetchTurns` 也接受裸 ID。

### 3.4 RPC 方法

#### 3.4.1 方法总览

| 方法 | 说明 |
| --- | --- |
| `initialize` | 握手，返回协议版本、服务信息与认证状态 |
| `reconnect` | 断线重连，按 `serverSeq` 补发事件 |
| `authenticate` | 校验账号令牌（服务端 Hub） |
| `ping` | 心跳 |
| `listSessions` | 查询顶层会话或指定父会话的子会话 |
| `searchSessions` | 搜索会话标题与回合文本 |
| `createSession` | 创建会话（可选子会话） |
| `disposeSession` | 删除会话及其子会话 |
| `subscribe` | 订阅频道，可返回初始回合快照 |
| `unsubscribe` | 取消订阅 |
| `fetchTurns` | 拉取指定会话的全部回合 |
| `resourceRead` | 读取工作区文件 |
| `resourceWrite` | 写入工作区文件（文本或 base64） |
| `resourceDelete` | 删除工作区文件 |
| `dispatchAction` | 向会话频道派发动作（发消息、取消、重命名、回退等） |

---

#### `initialize`

请求：

```json
{
  "jsonrpc": "2.0",
  "id": 1,
  "method": "initialize",
  "params": {
    "clientInfo": {"name": "tnt-android", "version": "1.261220.1"},
    "capabilities": {}
  }
}
```

`clientInfo` 与 `capabilities` 当前仅被忽略。匿名连接响应：

```json
{
  "jsonrpc": "2.0",
  "id": 1,
  "result": {
    "protocolVersion": "1.0.0",
    "serverInfo": {"name": "acp-link", "version": "0.1.0"},
    "snapshots": []
  }
}
```

通过账号令牌连接后额外包含：

```json
{
  "jsonrpc": "2.0",
  "id": 1,
  "result": {
    "protocolVersion": "1.0.0",
    "serverInfo": {"name": "acp-link", "version": "0.1.0"},
    "snapshots": [],
    "authenticated": true,
    "email": "alice@example.com"
  }
}
```

---

#### `reconnect`

按事件序号补发遗漏事件，并指出需要重新订阅的频道。

参数：

| 字段 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| `serverSeq` | int64 | 否 | 客户端已收到的最后事件序号；默认 0 |
| `channels` | string[] | 否 | 客户端当前订阅的频道 |
| `subscriptions` | string[] | 否 | `channels` 为空时的别名 |

请求示例：

```json
{
  "jsonrpc": "2.0",
  "id": 2,
  "method": "reconnect",
  "params": {
    "serverSeq": 10,
    "channels": ["ahp-root://", "ahp-chat:/s-1", "ahp-chat:/gone"]
  }
}
```

响应示例：

```json
{
  "jsonrpc": "2.0",
  "id": 2,
  "result": {
    "actions": [
      {"seq": 11, "channel": "ahp-chat:/s-1", "event": {"jsonrpc": "2.0", "method": "chat/delta", "params": {"chat": "s-1", "turnId": "turn-1", "partId": "p1", "content": "Hi"}}}
    ],
    "missing": ["ahp-chat:/gone"],
    "serverSeq": 11
  }
}
```

说明：

- 事件日志在内存中最多保留 500 条。
- 当 `serverSeq > 0` 且小于日志最早序号减 1（已出现断层），所有请求的频道都会进入 `missing`。
- 未知的会话/聊天频道进入 `missing`，客户端需要重新拉取或移除。

---

#### `authenticate`

仅服务端 Hub 配有令牌校验器时可用；桌面端本地 Hub 未配置校验器，任何令牌都会失败。

参数（二选一）：`token` 或 `accessToken`。

请求：

```json
{"jsonrpc": "2.0", "id": 3, "method": "authenticate", "params": {"token": "b1f0...64位hex"}}
```

成功响应：

```json
{"jsonrpc": "2.0", "id": 3, "result": {"authenticated": true}}
```

失败响应：

```json
{"jsonrpc": "2.0", "id": 3, "error": {"code": -32007, "message": "authentication required"}}
```

---

#### `ping`

参数可省略。请求：`{"jsonrpc": "2.0", "id": 4, "method": "ping"}`

响应：`{"jsonrpc": "2.0", "id": 4, "result": {}}`。

---

#### `listSessions`

参数：

| 字段 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| `parentChatId` | string | 否 | 父会话 ID；别名 `parentId`、`parent`、`chat`、`session`。提供时只返回该父会话的子会话 |

不传父 ID 时仅返回顶层会话（`parentChatId` 为空的会话）。

请求示例：

```json
{"jsonrpc": "2.0", "id": 5, "method": "listSessions", "params": {}}
```

响应：

```json
{
  "jsonrpc": "2.0",
  "id": 5,
  "result": {
    "items": [
      {
        "provider": "claude-code",
        "title": "New task",
        "status": "idle",
        "statusValue": 1,
        "activity": "idle",
        "resource": "ahp-session:/s-5",
        "sessionUuid": "s-5",
        "createdAt": "2026-12-27T05:00:00Z",
        "modifiedAt": "2026-12-27T05:00:00Z",
        "changes": {"additions": 0, "deletions": 0, "files": 0},
        "meta": {"repo": "demo", "model": "", "isArchived": false, "parentChatId": ""},
        "chats": [{"id": "s-5", "chatUuid": "s-5", "resource": "ahp-chat:/s-5", "title": "New task", "status": "idle", "statusValue": 1, "modifiedAt": "2026-12-27T05:00:00Z", "updatedAt": 1798347600000, "changes": {"additions": 0, "deletions": 0, "files": 0}, "turns": []}],
        "defaultChat": "ahp-chat:/s-5",
        "id": "s-5",
        "repo": "demo",
        "agent": "",
        "model": "",
        "updatedAt": 1798347600000,
        "turns": []
      }
    ]
  }
}
```

状态位掩码：`idle=1`、`error=2`、`in_progress=8`、`input_needed=24`；归档时额外 `| 64`。完整字段见 [3.7.1](#371-wiresession)。

---

#### `searchSessions`

参数：`q` 或 `query`（字符串）。

请求：

```json
{"jsonrpc": "2.0", "id": 6, "method": "searchSessions", "params": {"q": "payment"}}
```

响应：

```json
{
  "jsonrpc": "2.0",
  "id": 6,
  "result": {
    "query": "payment",
    "items": [
      {"id": "s-3", "title": "Fix payment flow bug", "repo": "petclinic", "status": "running", "agent": "claude-code", "model": "claude-opus-5-5", "updatedAt": 1798348800000, "snippet": "…payment flow…", "matches": 2}
    ]
  }
}
```

---

#### `createSession`

参数：

| 字段 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| `prompt` | string | 否 | 用作会话标题（截断至 48 字符 + `…`）；**不会自动发送消息** |
| `repo` | string | 否 | 仓库名，默认 `demo` |
| `agentId` | string | 否 | 智能体 ID；别名 `agent` |
| `modelId` | string | 否 | 模型 ID；别名 `model` |
| `parentChatId` | string | 否 | 父会话 ID；别名 `parentId`、`parent` |

智能体/模型会通过注册表校验并回退默认值。显式选择不可用提供方的会话在发送消息时会失败（见 `session/creationFailed`）。

请求：

```json
{
  "jsonrpc": "2.0",
  "id": 7,
  "method": "createSession",
  "params": {
    "prompt": "修复支付流程的 bug",
    "repo": "petclinic",
    "agentId": "claude-code",
    "modelId": "claude-opus-5-5"
  }
}
```

响应：

```json
{
  "jsonrpc": "2.0",
  "id": 7,
  "result": {
    "session": {
      "provider": "claude-code",
      "title": "修复支付流程的 bug",
      "status": "idle",
      "statusValue": 1,
      "activity": "idle",
      "resource": "ahp-session:/s-6",
      "sessionUuid": "s-6",
      "createdAt": "2026-12-27T05:10:00Z",
      "modifiedAt": "2026-12-27T05:10:00Z",
      "changes": {"additions": 0, "deletions": 0, "files": 0},
      "meta": {"repo": "petclinic", "model": "claude-opus-5-5", "isArchived": false, "parentChatId": ""},
      "chats": [{"id": "s-6", "chatUuid": "s-6", "resource": "ahp-chat:/s-6", "title": "修复支付流程的 bug", "status": "idle", "statusValue": 1, "modifiedAt": "2026-12-27T05:10:00Z", "updatedAt": 1798348200000, "changes": {"additions": 0, "deletions": 0, "files": 0}, "turns": []}],
      "defaultChat": "ahp-chat:/s-6",
      "id": "s-6",
      "repo": "petclinic",
      "agent": "claude-code",
      "model": "claude-opus-5-5",
      "updatedAt": 1798348200000,
      "turns": []
    }
  }
}
```

副作用：

- 顶层会话：广播 `sessionAdded` 与 `sessionSummaryChanged`。
- 子会话（带 `parentChatId`）：向父会话频道广播 `subagent/started`。

错误：
- `-32011` 配额超限（带 `data`：`plan/limit/used/remaining/date/resetAt`）
- `-32001 parent session not found`

---

#### `disposeSession`

参数：`session` 或 `sessionId`。

请求：`{"jsonrpc": "2.0", "id": 8, "method": "disposeSession", "params": {"session": "s-6"}}`

响应：`{"jsonrpc": "2.0", "id": 8, "result": {}}`

副作用：删除子会话、取消运行中的回合、清理待输入状态，并对每个被删会话广播 `sessionRemoved`。

错误：`-32600 missing session`、`-32001 session not found`。

---

#### `subscribe`

参数：`channel`（字符串）。

请求：

```json
{"jsonrpc": "2.0", "id": 9, "method": "subscribe", "params": {"channel": "ahp-chat:/s-1"}}
```

响应（频道对应会话不存在时为空对象）：

```json
{"jsonrpc": "2.0", "id": 9, "result": {}}
```

存在时附带初始回合快照：

```json
{
  "jsonrpc": "2.0",
  "id": 9,
  "result": {
    "snapshot": {
      "turns": [
        {"id": "s-1-t1", "role": "user", "text": "你好", "createdAt": 1798348000000, "startedAt": "2026-12-27T04:26:40Z", "message": {"text": "你好", "origin": {"kind": "user"}}, "responseParts": [], "state": "completed"}
      ],
      "turnsNextCursor": ""
    }
  }
}
```

说明：订阅集合记录在连接上，但当前 `broadcast` 会把所有事件推送给所有已连接客户端，不按订阅过滤。

---

#### `unsubscribe`

请求：`{"jsonrpc": "2.0", "id": 10, "method": "unsubscribe", "params": {"channel": "ahp-chat:/s-1"}}`

响应：`{"jsonrpc": "2.0", "id": 10, "result": {}}`

---

#### `fetchTurns`

参数：`channel`，可为频道地址（`ahp-chat:/s-1`、`ahp-session:/s-1`）或裸会话 ID。

请求：`{"jsonrpc": "2.0", "id": 11, "method": "fetchTurns", "params": {"channel": "ahp-chat:/s-1"}}`

响应：

```json
{
  "jsonrpc": "2.0",
  "id": 11,
  "result": {
    "turns": [
      {"id": "s-1-t1", "role": "user", "text": "Describe...", "createdAt": 1798348000000, "startedAt": "2026-12-27T04:26:40Z", "message": {"text": "Describe...", "origin": {"kind": "user"}}, "responseParts": [], "state": "completed"},
      {"id": "s-1-t2", "role": "assistant", "text": "I'm ready...", "createdAt": 1798348030000, "startedAt": "2026-12-27T04:27:10Z", "message": {"text": "", "origin": {"kind": "agent"}}, "responseParts": [{"kind": "markdown", "id": "s-1-t2-part-1", "content": "I'm ready..."}], "state": "completed"}
    ],
    "turnsNextCursor": ""
  }
}
```

错误：`-32008 unknown channel`。

---

#### `resourceRead`

参数（三选一）：`path`、`resource`、`uri`。路径必须位于工作区内（拒绝绝对路径与 `..`）。

请求：`{"jsonrpc": "2.0", "id": 12, "method": "resourceRead", "params": {"path": "README.md"}}`

响应：

```json
{"jsonrpc": "2.0", "id": 12, "result": {"path": "README.md", "content": "# TNT\n", "size": 15}}
```

错误：`-32009 path must stay inside workspace`、`-32008 read failed`（文件不存在）、`-32603 read failed`。

---

#### `resourceWrite`

参数：

| 字段 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| `path` / `resource` / `uri` | string | 是 | 工作区内相对路径 |
| `content` | string | 否 | 文件内容 |
| `encoding` | string | 否 | 为 `base64` 时先 base64 解码 `content` |

请求：

```json
{"jsonrpc": "2.0", "id": 13, "method": "resourceWrite", "params": {"path": "notes/a.txt", "content": "aGVsbG8=", "encoding": "base64"}}
```

响应：

```json
{"jsonrpc": "2.0", "id": 13, "result": {"path": "notes/a.txt", "size": 5, "written": true}}
```

自动创建父目录。错误：`-32009 path must stay inside workspace`、`-32600 invalid base64 content`、`-32603 mkdir failed/write failed`。

---

#### `resourceDelete`

参数：`path` / `resource` / `uri`。

请求：`{"jsonrpc": "2.0", "id": 14, "method": "resourceDelete", "params": {"path": "notes/a.txt"}}`

响应：`{"jsonrpc": "2.0", "id": 14, "result": {"path": "notes/a.txt", "deleted": true}}`

错误：`-32009`、`-32008 not found`、`-32603 delete failed`。

---

#### `dispatchAction`

参数：

| 字段 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| `channel` | string | 否 | 会话/聊天频道，如 `ahp-chat:/s-1` |
| `session` | string | 否 | 无 `channel` 时的会话 ID |
| `action` | object | 是 | 动作对象，`type`（别名 `kind`）区分动作类型 |

位置：`chatID` 优先取 `channel` 的后缀，否则取 `params.session`。

请求外框：

```json
{
  "jsonrpc": "2.0",
  "id": 15,
  "method": "dispatchAction",
  "params": {
    "channel": "ahp-chat:/s-1",
    "action": {"type": "sendMessage", "text": "你好"}
  }
}
```

**动作类型一览**

| `action.type` | 说明 |
| --- | --- |
| `sendMessage` / `startTurn` / `prompt` / `sendPrompt` | 发送消息并启动回合 |
| `stopTurn` / `cancelTurn` / `cancel` | 取消当前回合 |
| `rename` | 重命名会话 |
| `setArchived` / `setListedArchived` | 设置归档状态 |
| `completeInput` | 完成输入请求 |
| `requestInput` | 发起输入请求 |
| `confirm` | 确认/拒绝工具调用 |
| `rewind` | 回退到回合检查点 |
| 其他未知类型 | 直接返回空结果 `{}` |

##### 3.4.1.1 `sendMessage` / `startTurn` / `prompt` / `sendPrompt`

`action` 字段：

| 字段 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| `text` | string | 否 | 消息文本；为空时使用 `message` |
| `message` | string | 否 | `text` 的别名 |
| `attachments` | array | 否 | 附件列表，结构见下 |

附件项：

| 字段 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| `name` | string | 否 | 文件名，缺省 `<sha256>.<ext>` |
| `mime` / `mimeType` | string | 是 | 仅支持 `image/png`、`image/jpeg`、`image/gif`、`image/webp`、`text/plain`、`application/pdf` |
| `dataBase64` / `data` | string | 是 | base64 编码内容 |

限制：单个附件 ≤ 5 MB，单次请求附件合计 ≤ 20 MB。

请求：

```json
{
  "jsonrpc": "2.0",
  "id": 15,
  "method": "dispatchAction",
  "params": {
    "channel": "ahp-chat:/s-1",
    "action": {
      "type": "sendMessage",
      "text": "帮我看看这个报错",
      "attachments": [
        {"name": "error.png", "mime": "image/png", "dataBase64": "iVBORw0KGgo..."}
      ]
    }
  }
}
```

成功响应（先于回合事件返回）：

```json
{
  "jsonrpc": "2.0",
  "id": 15,
  "result": {
    "attachments": [
      {"id": "<64位sha256>", "name": "error.png", "mime": "image/png", "size": 12034, "sha256": "<64位sha256>", "url": "/api/attachments/<64位sha256>"}
    ]
  }
}
```

无附件时 `attachments` 为 `null`。若 `chatID` 为空或既无文本又无附件，返回 `{}`（不报错）。

副作用：追加用户回合、会话状态置 `running`，广播 `chat/turnStarted`，随后运行回合（模拟或 ACP），产生 `chat/delta` 等事件。回合完成后追加助手回合并广播 `chat/turnComplete`。

错误：`-32600 invalid attachments ...`（MIME/大小/base64 错误）、`-32008 unknown session`、`-32004 turn already in progress`、`-32011` 配额超限、`-32603 failed to store attachments`。

##### 3.4.1.2 `stopTurn` / `cancelTurn` / `cancel`

取消当前回合（`action.turnId` 可选，用于在无活动运行时填充事件里的 `turnId`）。

```json
{"jsonrpc": "2.0", "id": 16, "method": "dispatchAction", "params": {"channel": "ahp-chat:/s-1", "action": {"type": "cancel"}}}
```

响应：`{"jsonrpc": "2.0", "id": 16, "result": {}}`

副作用：会话状态置 `idle`，广播 `chat/turnCancelled`（`duration` 当前为 0）。

##### 3.4.1.3 `rename`

`action`：`title`（别名 `name`）。

```json
{"jsonrpc": "2.0", "id": 17, "method": "dispatchAction", "params": {"channel": "ahp-chat:/s-1", "action": {"type": "rename", "title": "支付修复"}}}
```

响应：`{"jsonrpc": "2.0", "id": 17, "result": {"title": "支付修复"}}`

副作用：广播 `session/titleChanged`。错误：`-32600 missing title`、`-32001 session not found`。

##### 3.4.1.4 `setArchived` / `setListedArchived`

`action`：`isArchived`（bool）或 `archived`（bool）；缺失时视为 `false`。

```json
{"jsonrpc": "2.0", "id": 18, "method": "dispatchAction", "params": {"channel": "ahp-chat:/s-1", "action": {"type": "setArchived", "isArchived": true}}}
```

响应：`{"jsonrpc": "2.0", "id": 18, "result": {"isArchived": true}}`

副作用：广播 `session/isArchivedChanged`。错误：`-32600 missing session`、`-32001 session not found`。

##### 3.4.1.5 `requestInput`

`action` 字段：`requestId`（可选，缺省用 `request.id`，仍为空则生成 `input-<毫秒>`），`request`（object，可选）。

```json
{
  "jsonrpc": "2.0",
  "id": 19,
  "method": "dispatchAction",
  "params": {
    "channel": "ahp-chat:/s-1",
    "action": {
      "type": "requestInput",
      "requestId": "q-1",
      "request": {"title": "选择分支", "questions": [{"id": "q", "prompt": "使用哪个分支？"}]}
    }
  }
}
```

响应：`{"jsonrpc": "2.0", "id": 19, "result": {"requestId": "q-1"}}`

副作用：会话状态置 `waiting_for_input`，广播 `chat/inputRequested`。错误：`-32008 unknown session`、`-32001 session not found`。

##### 3.4.1.6 `completeInput`

`action` 字段：`requestId`（可选，缺省取 `request.id`，再缺省取挂起请求的 ID）、`response`（string，缺省 `"answered"`）、`answers`（object，可选）。

```json
{
  "jsonrpc": "2.0",
  "id": 20,
  "method": "dispatchAction",
  "params": {
    "channel": "ahp-chat:/s-1",
    "action": {"type": "completeInput", "requestId": "q-1", "response": "answered", "answers": {"q": "main"}}
  }
}
```

响应：`{"jsonrpc": "2.0", "id": 20, "result": {}}`

副作用：清除挂起输入；若会话状态为 `waiting_for_input` 则改回 `idle`；广播 `chat/inputCompleted`。错误：`-32008 unknown session`、`-32001 session not found`。

##### 3.4.1.7 `confirm`

`action` 字段：

| 字段 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| `turnId` | string | 否 | 回合 ID |
| `toolCallId` | string | 否 | 工具调用 ID |
| `approved` | bool | 否 | 是否批准；缺省时参考 `confirmed` |
| `confirmed` | string | 否 | `approved`/`approve`/`confirmed` 视为批准，其余视为拒绝 |

```json
{
  "jsonrpc": "2.0",
  "id": 21,
  "method": "dispatchAction",
  "params": {"channel": "ahp-chat:/s-1", "action": {"type": "confirm", "turnId": "turn-1", "toolCallId": "tc-1", "approved": true}}
}
```

响应：`{"jsonrpc": "2.0", "id": 21, "result": {"approved": true}}`

副作用：广播 `chat/toolCallConfirmed`。错误：`-32008 unknown session`、`-32001 session not found`。

##### 3.4.1.8 `rewind`

`action` 字段：`turnId`（或 `checkpointId`），指向检查点的回合 ID 或 `runTurnId`。

```json
{
  "jsonrpc": "2.0",
  "id": 22,
  "method": "dispatchAction",
  "params": {"channel": "ahp-chat:/s-1", "action": {"type": "rewind", "turnId": "s-1-t2"}}
}
```

成功响应：

```json
{
  "jsonrpc": "2.0",
  "id": 22,
  "result": {
    "rewound": true,
    "turnId": "s-1-t2",
    "checkpoint": {
      "chat": "s-1",
      "turnId": "s-1-t2",
      "runTurnId": "turn-1798348800000",
      "commit": "abc1234",
      "snapshot": "data/checkpoints/s-1/s-1-t2",
      "createdAt": 1798348805000
    }
  }
}
```

副作用：优先 `git reset --hard <commit>`（若有合法提交号）并用快照恢复工作区；截断该回合之后的对话；状态置 `idle`；广播 `chat/turnRewound`。

错误：`-32600 missing chat or turnId`、`-32001 session not found`、`-32004 turn already in progress`、`-32008 checkpoint not found`。

---

### 3.5 服务端广播事件

事件为 JSON-RPC 通知（无 `id`）。当前实现中，事件会发送给所有已连接客户端；`reconnect` 的 `channel` 归属按以下规则计算：

1. `params.chat` 非空 → `ahp-chat:/<chat>`
2. 否则 `params.session` 非空 → `ahp-session:/<session>`
3. 否则 → `ahp-root://`

#### 事件总览

| 事件 `method` | 说明 |
| --- | --- |
| `sessionAdded` | 新顶层会话创建 |
| `sessionSummaryChanged` | 会话摘要变化（与 `sessionAdded` 同时发出） |
| `sessionRemoved` | 会话被删除 |
| `session/titleChanged` | 会话重命名 |
| `session/isArchivedChanged` | 归档状态变化 |
| `session/creationFailed` | 显式选择的提供方不可用 |
| `chat/turnStarted` | 回合开始 |
| `chat/delta` | 助手文本流式增量 |
| `chat/reasoning` | 推理内容增量 |
| `chat/toolCallStart` | 工具调用开始 |
| `chat/toolCallComplete` | 工具调用完成 |
| `chat/toolCallAuthRequired` | 工具调用需要授权 |
| `chat/toolCallConfirmed` | 工具调用授权结果 |
| `chat/turnComplete` | 回合完成 |
| `chat/turnCancelled` | 回合取消 |
| `chat/turnRewound` | 会话已回退到检查点 |
| `chat/error` | 回合执行错误 |
| `chat/inputRequested` | 请求用户输入 |
| `chat/inputCompleted` | 用户输入完成 |
| `subagent/started` | 子会话创建 |
| `subagent/updated` | 子会话状态更新 |
| `subagent/finished` | 子会话回合结束 |

#### `sessionAdded` / `sessionSummaryChanged`

```json
{
  "jsonrpc": "2.0",
  "method": "sessionAdded",
  "params": {
    "channel": "ahp-root://",
    "session": { "...": "wireSession，字段见 3.7.1" },
    "summary": { "...": "同上，当前与 session 相同" }
  }
}
```

#### `sessionRemoved`

```json
{"jsonrpc": "2.0", "method": "sessionRemoved", "params": {"session": "s-6"}}
```

#### `session/titleChanged`

```json
{"jsonrpc": "2.0", "method": "session/titleChanged", "params": {"session": "s-1", "chat": "s-1", "title": "支付修复"}}
```

#### `session/isArchivedChanged`

```json
{"jsonrpc": "2.0", "method": "session/isArchivedChanged", "params": {"session": "s-1", "chat": "s-1", "isArchived": true}}
```

#### `session/creationFailed`

```json
{
  "jsonrpc": "2.0",
  "method": "session/creationFailed",
  "params": {
    "session": "s-1",
    "chat": "s-1",
    "turnId": "turn-1798348800000",
    "agent": "claude-code",
    "message": "provider \"claude-code\" is not available: binary \"claude-code-acp\" not found in PATH",
    "error": {
      "code": "provider_unavailable",
      "message": "provider \"claude-code\" is not available: binary \"claude-code-acp\" not found in PATH"
    }
  }
}
```

#### `chat/turnStarted`

```json
{
  "jsonrpc": "2.0",
  "method": "chat/turnStarted",
  "params": {
    "chat": "s-1",
    "turnId": "turn-1798348800000",
    "startedAt": 1798348800000,
    "message": {
      "text": "你好",
      "attachments": [
        {"id": "<sha256>", "name": "error.png", "mime": "image/png", "size": 12034, "sha256": "<sha256>", "url": "/api/attachments/<sha256>", "createdAt": 1798348800000}
      ]
    }
  }
}
```

无附件时 `message` 仅包含 `text`。

#### `chat/delta`

```json
{
  "jsonrpc": "2.0",
  "method": "chat/delta",
  "params": {
    "chat": "s-1",
    "turnId": "turn-1798348800000",
    "partId": "turn-1798348800000-part-1",
    "content": "Working"
  }
}
```

#### `chat/reasoning`

```json
{
  "jsonrpc": "2.0",
  "method": "chat/reasoning",
  "params": {
    "chat": "s-1",
    "turnId": "turn-1798348800000",
    "partId": "turn-1798348800000-reasoning-1",
    "content": "Let me check the repository first..."
  }
}
```

#### `chat/toolCallStart`

模拟回合：

```json
{
  "jsonrpc": "2.0",
  "method": "chat/toolCallStart",
  "params": {
    "chat": "s-1",
    "turnId": "turn-1798348800000",
    "toolCallId": "turn-1798348800000-tc1",
    "toolName": "terminal",
    "displayName": "Run command"
  }
}
```

ACP 提供方还会额外携带 `title`、`status`、`content`（可选）。

#### `chat/toolCallComplete`

模拟回合：

```json
{
  "jsonrpc": "2.0",
  "method": "chat/toolCallComplete",
  "params": {
    "chat": "s-1",
    "turnId": "turn-1798348800000",
    "toolCallId": "turn-1798348800000-tc1",
    "result": {"title": "ls -la", "output": "app/ server/ go/ README.md"}
  }
}
```

ACP 提供方 `result` 包含 `title`、`status`、`toolName`，可选 `content`。

#### `chat/toolCallAuthRequired`

```json
{
  "jsonrpc": "2.0",
  "method": "chat/toolCallAuthRequired",
  "params": {
    "chat": "s-1",
    "turnId": "turn-1798348800000",
    "toolCallId": "tc-1",
    "auth": {
      "toolName": "terminal",
      "title": "Run command",
      "autoApproved": false,
      "optionId": "allow"
    }
  }
}
```

#### `chat/toolCallConfirmed`

```json
{
  "jsonrpc": "2.0",
  "method": "chat/toolCallConfirmed",
  "params": {"chat": "s-1", "turnId": "turn-1798348800000", "toolCallId": "tc-1", "approved": true}
}
```

#### `chat/turnComplete`

```json
{
  "jsonrpc": "2.0",
  "method": "chat/turnComplete",
  "params": {
    "chat": "s-1",
    "turnId": "turn-1798348800000",
    "turn": "s-1-t4",
    "duration": 1200,
    "changes": [
      {
        "path": "src/main.go",
        "status": "modified",
        "additions": 3,
        "deletions": 1,
        "diff": "diff --git a/src/main.go b/src/main.go\n..."
      }
    ]
  }
}
```

仅有文件改动时才带 `changes`。`duration` 为毫秒；模拟回复为 0，ACP 回合为实际耗时。

#### `chat/turnCancelled`

```json
{"jsonrpc": "2.0", "method": "chat/turnCancelled", "params": {"chat": "s-1", "turnId": "turn-1798348800000", "duration": 0}}
```

#### `chat/turnRewound`

```json
{
  "jsonrpc": "2.0",
  "method": "chat/turnRewound",
  "params": {
    "chat": "s-1",
    "turnId": "s-1-t2",
    "checkpoint": {"chat": "s-1", "turnId": "s-1-t2", "runTurnId": "turn-1798348800000", "commit": "abc1234", "snapshot": "data/checkpoints/s-1/s-1-t2", "createdAt": 1798348805000},
    "turns": [{"id": "s-1-t1", "role": "user", "text": "...", "createdAt": 1798348000000, "startedAt": "2026-12-27T04:26:40Z", "message": {"text": "...", "origin": {"kind": "user"}}, "responseParts": [], "state": "completed"}]
  }
}
```

#### `chat/error`

```json
{
  "jsonrpc": "2.0",
  "method": "chat/error",
  "params": {
    "chat": "s-1",
    "turnId": "turn-1798348800000",
    "duration": 1798348800500,
    "part": {"message": "acp initialize: exit status 1"}
  }
}
```

随后仍会发送 `chat/turnComplete` 收尾。

#### `chat/inputRequested`

```json
{
  "jsonrpc": "2.0",
  "method": "chat/inputRequested",
  "params": {
    "chat": "s-1",
    "requestId": "q-1",
    "request": {"id": "q-1", "title": "选择分支", "questions": [{"id": "q", "prompt": "使用哪个分支？"}]}
  }
}
```

#### `chat/inputCompleted`

```json
{
  "jsonrpc": "2.0",
  "method": "chat/inputCompleted",
  "params": {"chat": "s-1", "requestId": "q-1", "response": "answered", "answers": {"q": "main"}}
}
```

#### `subagent/started` / `subagent/updated` / `subagent/finished`

携带父会话标识、子会话摘要与完整子会话：

```json
{
  "jsonrpc": "2.0",
  "method": "subagent/updated",
  "params": {
    "chat": "s-1",
    "parentChatId": "s-1",
    "subagent": {
      "id": "s-7",
      "parentChatId": "s-1",
      "title": "子任务",
      "status": "running",
      "agent": "claude-code",
      "model": "claude-opus-5-5",
      "repo": "demo",
      "updatedAt": 1798348810000
    },
    "session": {"...": "wireSession，字段见 3.7.1"}
  }
}
```

`subagent/started` 额外带 `"sessionId": "s-7"`。

---

### 3.6 错误码

| 常量 | 数值 | HTTP / JSON-RPC 含义 |
| --- | --- | --- |
| `ErrParseError` | `-32700` | JSON 解析失败（消息 `invalid json`） |
| `ErrInvalidRequest` | `-32600` | 请求非法（如 `payload too large`、缺少参数、附件非法） |
| `ErrMethodNotFound` | `-32601` | 未知方法（消息 `Method not found: <method>`） |
| `ErrInternalError` | `-32603` | 服务端内部错误（IO 失败等） |
| `ErrSessionNotFound` | `-32001` | 会话不存在（别名 `ErrChannelGone`） |
| `ErrProviderNotFound` | `-32002` | 提供方不存在（已定义，当前未使用） |
| `ErrSessionExists` | `-32003` | 会话已存在（已定义，当前未使用） |
| `ErrTurnInProgress` | `-32004` | 当前会话已有回合在运行 |
| `ErrUnsupportedProto` | `-32005` | 不支持的协议版本（已定义，当前未使用） |
| `ErrAuthRequired` | `-32007` | 需要认证（服务端 `authenticate` 失败） |
| `ErrNotFound` | `-32008` | 资源/频道/检查点不存在（别名 `ErrChannelUnknown`） |
| `ErrPermissionDenied` | `-32009` | 路径越出工作区或无权访问 |
| `ErrAlreadyExists` | `-32010` | 资源已存在（已定义，当前未使用） |
| `ErrQuotaExceeded` | `-32011` | 当日 token 配额已用尽，`error.data` 包含 `plan/limit/used/remaining/date/resetAt` |

配额错误示例：

```json
{
  "jsonrpc": "2.0",
  "id": 15,
  "error": {
    "code": -32011,
    "message": "daily token quota exceeded: used 100000 of 100000 tokens for Free plan",
    "data": {
      "plan": "Free",
      "limit": 100000,
      "used": 100000,
      "remaining": 0,
      "date": "2026-12-27",
      "resetAt": 1798416000
    }
  }
}
```

---

### 3.7 数据结构（wire DTO）

#### 3.7.1 `wireSession`

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `provider` | string | 智能体提供方 ID（内部字段 `agent`） |
| `title` | string | 会话标题 |
| `status` | string | `idle` / `running` / `waiting_for_input` / `failed` 等 |
| `statusValue` | int | 位掩码：`idle=1`、`error=2`、`in_progress=8`、`input_needed=24`，归档附加 64 |
| `activity` | string | 当前活动（与 `status` 相同） |
| `resource` | string | `ahp-session:/<id>` |
| `sessionUuid` | string | 会话 ID |
| `createdAt` / `modifiedAt` | string | RFC3339 时间 |
| `changes` | object | `{additions, deletions, files}`，当前恒为 0 |
| `meta` | object | `{repo, model, isArchived, parentChatId}` |
| `chats` | `wireChatSummary[]` | 会话包含的聊天（当前单个默认聊天） |
| `defaultChat` | string | `ahp-chat:/<id>` |
| `id` | string | 旧版兼容字段：会话 ID |
| `parentChatId` | string? | 旧版兼容：父会话 ID |
| `repo` | string | 旧版兼容：仓库名 |
| `agent` | string | 旧版兼容：智能体 ID |
| `model` | string | 旧版兼容：模型 ID |
| `isArchived` | bool? | 旧版兼容：归档状态 |
| `updatedAt` | int64 | 旧版兼容：更新时间（毫秒） |
| `turns` | `wireTurn[]` | 旧版兼容：会话全部回合 |

#### 3.7.2 `wireChatSummary`

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `id` / `chatUuid` | string | 会话 ID |
| `resource` | string | `ahp-chat:/<id>` |
| `title` | string | 标题 |
| `status` / `statusValue` | string / int | 状态与状态位掩码 |
| `modifiedAt` | string | RFC3339 |
| `updatedAt` | int64 | 毫秒时间戳 |
| `changes` | object | `{additions, deletions, files}` |
| `turns` | `wireTurn[]` | 回合列表 |

#### 3.7.3 `wireTurn`

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `id` | string | 回合 ID，如 `s-1-t2` |
| `role` | string | `user` 或 `assistant` |
| `text` | string | 旧版兼容：回合文本 |
| `createdAt` | int64 | 毫秒时间戳 |
| `attachments` | `wireAttachment[]`? | 旧版兼容：附件列表 |
| `startedAt` | string | RFC3339 时间 |
| `duration` | int64? | 耗时（毫秒，当前落库回合不填充） |
| `message` | object | `{text, origin: {kind: "user"|"agent"}, attachments?}` |
| `responseParts` | `wireResponsePart[]` | 响应片段列表 |
| `usage` | object? | `{inputTokens, outputTokens, cacheReadTokens, model}`（当前未填充） |
| `state` | string | 当前固定 `completed` |
| `runTurnId` | string? | 产生该助手回合的运行 ID（用于 `/api/changes/revert`） |
| `changes` | `Change[]`? | 该回合改动的文件与统一差异 |

`wireResponsePart`：

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `kind` | string | `markdown` 或 `toolCall` |
| `id` | string? | 片段 ID，如 `<turnId>-part-1` |
| `content` | string? | 文本内容 |
| `toolCall` | object? | `{toolCallId, toolName, displayName, status, invocationMessage}` |

`wireAttachment`：

```json
{"id": "<sha256>", "name": "a.png", "mime": "image/png", "size": 1234, "sha256": "<sha256>", "url": "/api/attachments/<sha256>"}
```

#### 3.7.4 `Change`

```json
{
  "path": "src/main.go",
  "status": "modified",
  "additions": 3,
  "deletions": 1,
  "diff": "diff --git a/src/main.go b/src/main.go\n@@ -1,3 +1,5 @@\n..."
}
```

`status` 取值包括 `added`、`deleted`、`modified` 等。

#### 3.7.5 `Checkpoint`

```json
{
  "chat": "s-1",
  "turnId": "s-1-t2",
  "runTurnId": "turn-1798348800000",
  "commit": "abc1234",
  "snapshot": "data/checkpoints/s-1/s-1-t2",
  "createdAt": 1798348805000
}
```

#### 3.7.6 `SearchResult`

```json
{
  "id": "s-3",
  "title": "Fix payment flow bug",
  "repo": "petclinic",
  "status": "running",
  "agent": "claude-code",
  "model": "claude-opus-5-5",
  "isArchived": false,
  "updatedAt": 1798348800000,
  "snippet": "…payment flow…",
  "matches": 2
}
```

#### 3.7.7 `AgentInfo` / `AgentModel`

```json
{
  "id": "claude-code",
  "name": "Claude Code",
  "description": "Anthropic's coding agent",
  "provider": "anthropic",
  "models": [
    {"id": "claude-opus-5-5", "name": "Claude Opus 5.5", "provider": "Anthropic", "description": "Most capable model for complex work", "isDefault": true}
  ]
}
```

#### 3.7.8 `Provider` / `Model`

```json
{
  "id": "claude-code",
  "name": "Claude Code",
  "description": "Anthropic's coding agent",
  "vendor": "anthropic",
  "binary": "claude-code-acp",
  "args": [],
  "models": [{"id": "claude-opus-5-5", "name": "Claude Opus 5.5", "provider": "Anthropic", "isDefault": true}],
  "available": true,
  "path": "/usr/local/bin/claude-code-acp"
}
```

---

## 4. HTTP 状态码汇总

### 4.1 服务端

| 状态码 | 典型场景 |
| --- | --- |
| `200` | 成功 |
| `201` | `POST /api/automations` 创建成功 |
| `302` | `/app/`、`/admin/` 等重定向 |
| `400` | 参数/请求体无效、附件非法、配额/套餐值非法、非法授权码 |
| `401` | 缺少/无效用户令牌、管理员令牌错误、OAuth 密码错误 |
| `403` | 账号被禁用、配对设备已被吊销 |
| `404` | 资源不存在、配对码/设备/连接请求/仓库不存在 |
| `405` | 方法不允许 |
| `409` | 邮箱已注册、配对码已配对、设备 ID 已存在、授权码已使用 |
| `410` | 配对码已过期 |
| `413` | 请求体超过 1 MiB / 8 MiB |
| `429` | 公共限流超限（带 `Retry-After`） |
| `500` | 存储/加密/内部失败 |
| `502` | 管理测试邮件发送失败 |
| `503` | Hub 未就绪（`/api/search`、附件下载） |
