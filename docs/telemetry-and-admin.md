# 使用统计（遥测）与管理后台

## 1. 措辞（可直接用于应用与网站）

### 设置页开关（中文）
- 标题：**使用统计**
- 说明：**仅上传 Agent 名称、模型名称、Token 用量与系统类别，绝不上传会话或文件内容。**

### 设置页开关（English）
- Title: **Usage statistics**
- Description: **Send only agent names, model names, token usage and OS type — never chats or files.**

### 设置页说明块（中文）
> 为了帮助我们改进模型与 Agent 的兼容性和适配，TNT 可以匿名统计你使用的 Agent 与模型及其用量。上传内容仅包括：Agent 标识、模型名称、调用次数、Token 数量、客户端版本、设备系统类别与一个随机生成的匿名设备标识。我们**不会**上传任何会话标题、对话内容、提示词、回复、代码、文件、路径、终端输出或屏幕信息。所有统计数据全程加密传输、加密存储，仅用于聚合分析，不用于广告或出售给第三方。你可以随时在此关闭，关闭后不再上传任何统计数据。

### Settings block (English)
> To help us improve model and agent compatibility, TNT can anonymously count which agents and models you use and how much. Only these fields are uploaded: agent id, model name, request count, token count, client version, device OS type, and a randomly generated anonymous device id. We never upload session titles, conversation content, prompts, replies, code, files, paths, terminal output or screen content. All statistics are encrypted in transit and at rest, used only for aggregate analysis, never for ads or resale. You can turn this off anytime here.

### 登录页法律条文案（中文）
> 继续即表示你同意《服务条款》。TNT 将依据《隐私政策》处理个人数据。

### Login legal line (English)
> By continuing, you agree to the Terms of Service. TNT processes personal data according to the Privacy Policy.

## 2. 采集字段清单（写进实现，别多收）

| 字段 | 说明 | 是否必需 |
| --- | --- | --- |
| `installationId` | 随机 UUID，首次启动生成，可重置 | 是 |
| `clientVersion` | 应用版本号 | 是 |
| `os` | 系统类别（android / ios / windows / macos / linux）+ 主版本 | 是 |
| `agentId` | Agent 标识（如 `claude-code`） | 是 |
| `modelId` | 模型名称 | 是 |
| `requests` | 周期内调用次数 | 是 |
| `tokensIn` / `tokensOut` | Token 用量 | 是 |
| `day` | 统计日期（YYYY-MM-DD） | 是 |
| `telemetryEnabled` | 前端开关，关闭即不上报 | 是 |

禁止字段：会话标题、消息文本、提示词、代码、文件路径、终端输出、设备名、邮箱、IP（服务端可只保留区域化聚合）、任何屏幕内容。

## 3. 服务端接口（已实现）

- `POST /api/telemetry/batch`：批量上报，服务端只保留白名单字段（`installationId`、`clientVersion`、`os`、`day` 以及每条 `agentId`/`modelId`/`requests`/`tokensIn`/`tokensOut`/`day`/`os`），其余字段直接丢弃，追加写入 `telemetry.jsonl`。
- `GET /api/telemetry/status`：返回服务端是否接受上报（数据目录存在 `telemetry-off` 时关闭）。
- 开关关闭时手机端不调用任何上报接口；手机设置页已有「使用统计」开关，开启时按会话用量上报。
- 管理端可用 `POST /api/admin/telemetry/toggle`（`{"enabled":false}`）全局暂停上报。

## 4. 管理后台（已实现）

页面路径 `/admin`（`go/cmd/server/admin.html`），管理员凭据为 `BAREZEN_ADMIN_TOKEN`（默认开发值 `admin-test-token`），接口使用 `Authorization: Bearer <token>`，登录接口为 `POST /api/admin/login`。已实现的面板：

1. **用户管理**：`GET /api/admin/users` 列表/搜索，`POST /api/admin/users/disable` 启用/禁用，`DELETE /api/admin/users/{email}` 删除。
2. **推送**：`GET /api/admin/push/devices` 设备注册表（写入 `push-devices.json`），`POST /api/admin/push/test` 发送测试消息（记录到 `push.jsonl`）；尚未接入真实 FCM 投递。
3. **版本更新**：`GET/PUT /api/admin/version`（写入 `version.json`）以及公开接口 `GET /api/version`：版本号、下载地址、强制更新开关、更新说明。
4. **遥测统计**：`GET /api/admin/telemetry/summary`，按 Agent / 模型 / 平台 / 日聚合的用量看板；仅展示聚合数据，不展示原始批次或单个会话。
5. **遥测总开关**：`POST /api/admin/telemetry/toggle` 写入/删除 `telemetry-off`，全局暂停接收上报（灰度或隐私事件时使用）。
6. **邮箱**：注册后生成验证 token 并持久化到 `verify.json`，忘记密码生成重置 token（`resets.json`），接口为 `/api/auth/forgot`、`/api/auth/reset`、`/api/auth/verify-email`；真实邮件发送模板与退信记录尚未接入。

## 5. 测试账号

已在线上服务器注册：

- 邮箱：`test@barezen.link`
- 密码：`BareZen-Test-2026`
- 接口：`POST /api/auth/register`、`POST /api/auth/login`（返回 `token` + `user`），`GET /api/me`、`GET /api/usage` 需带 `Authorization: Bearer <token>`。
