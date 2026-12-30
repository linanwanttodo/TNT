# Air 解包产物 vs 当前实现：文件数 / 行数对照

> 数据来源：`~/桌面/air/phone-jadx`、`~/桌面/air/plugin-jadx/ahp`、`~/桌面/air/air_app`；
> 本仓库 `app/androidApp`、`go/`。统计时间 2026-12-28。

## 1. 总量

| 对象 | 文件数 | 行数 | 说明 |
| --- | --- | --- | --- |
| Air 手机端（`phone-jadx/sources/cloud/**`，Air 自有） | 126 java | 12,131 | 其中 90 个是 `*Exception` 错误分类类，实际逻辑类 36 个 |
| Air 手机端全量解包（`phone-jadx/sources`） | 12,661 java | — | 其余是 Jetpack / Koin / OkHttp / Firebase 等第三方 |
| Air 插件 AHP（`plugin-jadx/ahp`） | 1,344 java | 59,157 | 1,129 个 `com.microsoft.agenthostprotocol.generated`（371 个 `$$serializer`、107 个 `*Action`、其余 DTO/Reducer）+ 215 个宿主逻辑类 `com.intellij.air.mobile.ahp` |
| `air_app` 重建版 UI 基线 | 22 kt | — | 与我们 Android 同源 |
| **我们 Android**（`app/androidApp/src`） | 49 kt | 21,673 | 含 8 个带 Exception 的类 |
| **我们 Go**（`go/`） | 83 非测试 go + 57 测试 go | 21,162 | `internal/hub` 16 文件 / 8,935 行 |
| 我们的字符串资源 | `values/strings.xml` 1,847 条 | — | Air 1392 条 key 全部覆盖 |
| 我们的图标资源 | `res/drawable` 970 个 xml | — | Air `air_app` 基线 965 个 |

## 2. 手机端文件对照（Air 126 → 我们 49）

| Air 包 | 文件数 | 我们对应 | 状态 |
| --- | --- | --- | --- |
| `mobile/`（Application / Activity / R） | 4 | `App.kt`、`MainActivity.kt` | ✅ |
| `clients/*`（53，其中 51 个是一类异常） | 53 | `protocol/*.kt` 17 个：`AhpLive`、`AuthClient`、`PairingClient`、`E2eeChannel`、`AttachmentUploader`、`AutomationsClient`、`BalanceClient`、`FeedbackClient`、`SearchClient`、`TelemetryClient`、`TerminalClient`、`TerminalBuffer`、`VcsClient`、`VoiceTranscriber`、`Clients`、`Protocol`、`Wire` | 🟡 协议类齐全；异常分类只有 8 个，Air 的 90 个错误类型未逐一映射 |
| `services/*`（31） | 31 | `LinkStore.kt`（会话动作、确认、输入、配对）+ `AhpLive.kt` | 🟡 |
| `pages/*`（12）与 `screens/*`（7） | 19 | `ui/screens/*` 10 个 + `ui/Sheets.kt` | ✅ 页面/弹层一一对应 |
| `store/*`（10） | 10 | `store/` 6 个：`LinkStore`、`LinkState`、`LocalPersistence`、`TurnCache`、`QueueFlushWorker`、`DemoData` | 🟡 持久化粒度比 Air 粗（单快照 vs 25 个 JSON） |
| `activity/*`（FCM、语音、后台） | 3 | `push/` 2 个 + `NotifyManager.kt` + `protocol/VoiceTranscriber.kt` | 🟡 语音没有前台录音服务 |
| `messagequeue/OutgoingMessageWorker` | 1 | `store/QueueFlushWorker.kt` | ✅ |
| `components/terminal/GhosttyVt` | 1 | `protocol/TerminalBuffer.kt` + `TerminalScreen.kt` | 🟡 简化 VT 解析 |
| `auth/service/*` | 2 | `protocol/AuthClient.kt` | ✅ |
| `logging/RedactedThrowable` | 1 | — | ❌ 未实现 |
| `screens/connectors/*`（2） | 2 | — | ❌ 判定为非产品功能，不做 |
| `components/*`、`app/di/*` | 2 | — | 结构差异（无需对应） |

## 3. 插件 AHP 文件对照（Air 1,344 → 我们 Go）

| Air 部分 | 类数 | 我们对应 | 状态 |
| --- | --- | --- | --- |
| `generated/*Action`（服务端→客户端事件 DTO） | 107 | `internal/hub` 的 `protocol.EventMessage` 调用（覆盖全部 106 个 `ActionType` 字面量） | ✅ 106/106 |
| `generated/*`（DTO / Serializer / Reducer） | 1,022 | `internal/hub/wire.go`（278 行）+ `internal/protocol/protocol.go` | 🟡 只建模了用到的 DTO 字段 |
| `AirAhpMethod` / `AirAhpCommands`（26 个方法） | 2 | `hub.handle()` 的 switch + `internal/protocol` 常量 | 🟡 20/26（缺 6 个 IDE 宿主专属） |
| `AirAhpServer` / `AirAhpConnection` / `AirAhpServerSequence` | — | `hub.go`（WebSocket、serverSeq、replay） | ✅ |
| `AirAhpSessionControls`（cancelPrompt/respondApproval/respondElicitation/setRead/reopen/markDone/rename/setPreference/setDraftPlan/stopAsyncTask/update） | — | `dispatch()` 里的 13+ 动作 | ✅ |
| `AirAhpTerminals`、`AirAhpRunningTerminals`、`AirAhpTaskTerminals` | — | `cmd/server/terminal.go` + `termpty` | ✅ 广播 11 个 `terminal/*` 事件 |
| `AirAhpActionRouter` | — | `dispatch()` 路由 | ✅ |
| `AirAhpAgentIcons*` / `AirAhpIconPng` | — | —（图标随桌面端一并删除） | ❌ |
| `AirAhpSkills*` / `AirAhpSkillSources` | 6 | — | ❌ 未实现 |
| `AirAhpFileLinks*` / `AirAhpIssueLinks` | 5 | — | ❌ 未实现 |
| `AirAhpCatalogue*` / `AirAhpProject*` | 9 | 服务端 `/api/vcs/*` 替代 | 🟡 |
| `AirAhpChatStream` / `AirAhpReplayBuffer` / `AirAhpEchoQueue` | — | `hub` 的 deltas 合并与 eventLog | ✅ |

## 4. 协议项计数

| 项 | Air 数量 | 我们 | 备注 |
| --- | --- | --- | --- |
| AHP 方法 | 26 | 20 | 缺 `createTerminal`、`resolveSessionConfig`、`sessionConfigCompletions`、`completions`、`invokeChangesetOperation`、`x-air-ij/openProject`、`x-air-ij/attentionSeen`（其中 7 个属 IDE 宿主）；另有自建 `searchSessions` |
| AHP 动作/事件字面量 | 106 | 106 | `comm -23` 无差异 |
| 客户端动作 | 11 | 13 | `setRead`、`setPreference`（兼容 `configure`）、`markDone`、`reopen`、`setDraftPlan`、`stopAsyncTask` 等已补 |
| ACP 方法 | 7 | 6 | `initialize`、`session/new|load|prompt|cancel`、`session/set_config_option`、`_session/steering` |
| ACP `session/update` 判别值 | 12 | 12 | `user_message_chunk` / `plan` / `plan_update` 等已映射 |
| link-pair 端点 | 8 + WS | 8 + WS | 含 `push-token`、`host-events` |
| 字符串 key | 1,392 | 1,847（含 Air 全部） | 0 缺失 |
| 图标 drawable | 965 | 970 | 数量持平 |

## 5. 缺口与补齐情况（第二轮）

| 缺口 | 处理 | 状态 |
| --- | --- | --- |
| 异常分类（Air 90 个 `*Exception`） | 新增 `app/androidApp/.../protocol/LinkErrors.kt`：`LinkError` 枚举 90 项，wire 名与 Air 类名一一对应，含 `retryable` 标记；`LinkErrors.classify(httpStatus, rpcCode, message)` 做映射 | ✅ |
| Skills（Air `AirAhpSkills*` 6 类） | 新增 `go/internal/hub/skills.go`：扫描 `.tnt/skills`、`.continue/skills`、`.claude/skills` 下的 `SKILL.md`，`initialize` 配置返回 `skills`，`skillList` 动作可单独取 | ✅ |
| File links / Issue links（Air 5 类） | 新增 `ExtractFileLinks` / `ExtractIssueLinks`，回合结束时随 `chat/turnComplete` 返回 `fileLinks`、`issueLinks` | ✅ |
| Agent 图标（Air `AirAhpAgentIcons*`） | 随桌面端一并删除，由插件侧按需补 | ⏸ |
| 会话历史粒度（Air 25 个 JSON） | `TurnCache` 写 `filesDir/turn_cache/<id>.json`；`LocalPersistence` 现在还会按文件写 `filesDir/state/session_drafts.json` 与 `outgoing_messages.json`（与 Air 同名），快照仍保留作兜底 | ✅ |
| VT 终端（Air GhosttyVt） | `TerminalBuffer.kt` 增强：OSC 标题、备用屏幕、DECSTBM 滚动区域、宽字符（CJK/全角两列占位）、OSC 8 超链接（`TermStyle.link`）、DCS/Sixel 吞字符不落屏 | ✅（图像渲染本身不做） |
| 手机端消费 terminal/* | `TntStore` 处理 `terminal/claimed`、`terminal/titleChanged`、`terminal/exited`、`terminal/cleared`（data/input/resized 由终端页自身 WS 承担） | ✅ |
| 命名 `Link` → `Tnt` | 全部 `Link*` 类/函数/变量与文件改名（`TntStore`、`TntState`、`TntSheet`、`TntDialog`、`TntIcons`、`TntErrors`、`TntMessagingService` 等）；Go 侧 `linkstore` → `tntstore`、文档/注释里的 `TNT` → `TNT` | ✅ |
