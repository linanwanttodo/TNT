# Air 产物对照审计（2026-12-28）

> 对照对象：`~/桌面/air/phone-jadx`（手机 APK 反编译 12661 个 Java 文件）、
> `~/桌面/air/plugin-jadx/ahp`（Air AHP 插件 1344 个 Java 文件）、
> `~/桌面/air/air_app`（重建的 Compose 基线）、`~/桌面/air/notes/*`（协议笔记）。
> 对照本仓库：`app/androidApp`（手机端）+ `go/`（服务端）。
> 结论口径：✅ 已完整搬运 / 🟡 部分 / ❌ 未搬运（或判定不适用）。

## 0. 一句话结论

- 手机端 UI 与文案是全的（1392 个 Air 字符串 key 全部存在，路由/弹层 100% 对应）。
- 协议「主干」是通的：AHP 15 个方法、ACP 5 个方法、link-pair 6 个端点、
  19 个服务端事件，真实链路可跑。
- 但 Air 的 **AHP 事件全集是 106 个动作类型**，我们服务端只发射 19 个，
  Android 侧声明了 72 个但只处理 17 个 → 事件面只搬了约 1/5。
- Air 插件侧 26 个 AHP 方法里我们实现了 15 个，缺 12 个（其中 10 个是 IDE
  宿主专属：终端/补全/changeset/项目打开）。

## 1. 对照资产

| 资产 | 规模 | 用途 |
| --- | --- | --- |
| `phone-jadx/sources` | 12661 Java（Air 自有 `cloud/jetbrains/air/**` 133 个） | 手机端行为、字符串、存储键 |
| `plugin-jadx/ahp/sources` | 1344 Java（`com/microsoft/agenthostprotocol/**` 1129 个） | AHP 协议 DTO / 命令 / 事件 |
| `air_app` | 22 个 Kotlin 文件 + 948 XML 图标 | 重建版 UI 基准 |
| `notes/` | protocol-strings.txt（83）、dto-schemas.txt（1160）、ui-map.txt（607） | 已抽取协议名、DTO、UI 字符串 |

## 2. AHP 方法（26 → 15）

Air 侧完整清单（`AirAhpMethod` + `AhpCommands` 内的字面量）：

`initialize`、`ping`、`reconnect`、`subscribe`、`unsubscribe`、`createSession`、
`disposeSession`、`listSessions`、`fetchTurns`、`dispatchAction`、`resourceRead`、
`resourceWrite`、`resourceDelete`、`resourceRequest`、`resourceList`、`resourceCopy`、
`resourceMove`、`authenticate`、`createTerminal`、`disposeTerminal`、
`resolveSessionConfig`、`sessionConfigCompletions`、`completions`、
`invokeChangesetOperation`、`x-air-ij/openProject`、`x-air-ij/attentionSeen`。

| 状态 | 方法 |
| --- | --- |
| ✅ 已实现 | `initialize`、`ping`、`reconnect`、`subscribe`、`unsubscribe`、`createSession`、`disposeSession`、`listSessions`、`fetchTurns`、`dispatchAction`、`resourceRead`、`resourceWrite`、`resourceDelete`、`authenticate`（服务端另有自建 `searchSessions`） |
| ❌ 未实现 | `disposeTerminal`、`resourceRequest`、`resourceList`、`resourceCopy`、`resourceMove`、`createTerminal`、`resolveSessionConfig`、`sessionConfigCompletions`、`completions`、`invokeChangesetOperation`、`x-air-ij/openProject`、`x-air-ij/attentionSeen` |

分类：
- 服务端可作为中继补齐：`disposeTerminal`、`resourceRequest`（2 个）。
- IDE 宿主专属（我们不自建 IDE 时无意义）：`resourceList/Copy/Move`、
  `createTerminal`、`resolveSessionConfig`、`sessionConfigCompletions`、
  `completions`、`invokeChangesetOperation`、`x-air-ij/openProject`、
  `x-air-ij/attentionSeen`（10 个）。
- 注意：Android `Protocol.kt` 的 `AhpMethods` 里声明了 `controlSession`、
  `openProject`、`disposeTerminal`、`resourceRequest`，但服务端并未处理——
  **客户端有常量、服务端无实现**，属于单向声明，需在调用前补实现或删掉。

## 3. AHP 事件（106 → 19）

Air 的 `ActionType`（`com.microsoft.agenthostprotocol.generated.ActionType`）
共 106 个字面量，按族分布：

| 族 | Air 数量 | 我们已发射 | 说明 |
| --- | --- | --- | --- |
| `chat/*` | 37 | 12 | 缺 `chat/responsePart`、`chat/toolCallReady`、`chat/toolCallContentChanged`、`chat/toolCallResultConfirmed`、`chat/inputAnswerChanged`、`chat/turnResume`、`chat/usage`、`chat/truncated`、`chat/backgroundWorkSet/Removed`、`chat/pendingMessageSet/Removed`、`chat/queuedMessagesReordered` 等 |
| `session/*` | 30 | 3 | 缺 `session/ready`、`session/chatAdded/Removed/Updated`、`session/inputNeededSet/Removed`、`session/configChanged`、`session/changesetsChanged`、`session/isReadChanged`、`session/metaChanged`、`session/activeClientSet/Removed`、`session/workingDirectorySet/Removed`、`session/mcpServer*`、`session/customization*`、`session/defaultChatChanged` |
| `terminal/*` | 11 | 0 | 全部未发射（终端未接） |
| `changeset/*` | 8 | 0 | 全部未发射（diff/changeset 未接） |
| `automation/*` + `automationRun/*` | 4 + 5 | 0 | 全部未发射（automations 页面用的是 REST，非 AHP 事件） |
| `annotations/*` | 5 | 0 | 未实现 |
| `canvas/*` + `resourceWatch/*` | 1 + 1 | 0 | 未实现 |
| `root/*` | 4 | 3 | 缺 `root/agentsChanged`、`root/configChanged`、`root/terminalsChanged` |

已发射的 19 个：`chat/delta`、`chat/error`、`chat/inputCompleted`、`chat/inputRequested`、
`chat/reasoning`、`chat/toolCallAuthRequired`、`chat/toolCallComplete`、
`chat/toolCallConfirmed`、`chat/toolCallStart`、`chat/turnCancelled`、`chat/turnComplete`、
`chat/turnRewound`（自建）、`chat/turnStarted`、`session/creationFailed`、
`session/isArchivedChanged`、`session/titleChanged`、`sessionAdded`、`sessionRemoved`、
`sessionSummaryChanged`。

Android 侧声明了 72 个事件名（`AhpEvents.ALL`），但 `LinkStore` 实际处理 17 个
（`chat/delta`、`chat/error`、`chat/inputCompleted`、`chat/inputRequested`、
`chat/responsePart`、`chat/toolCallAuthRequired`、`chat/toolCallAuthResolved`、
`chat/toolCallComplete`、`chat/toolCallStart`、`chat/turnCancelled`、`chat/turnComplete`、
`chat/turnStarted`、`chat/usage`、`session/inputNeededRemoved`、`session/inputNeededSet`、
`session/isArchivedChanged`、`session/titleChanged`）。

⚠️ **收发错位 3 处**（Android 在等、服务端从不发；或反之）：
- Android 处理 `chat/responsePart`、`chat/toolCallAuthResolved`、`chat/usage`，
  服务端不发射这三个。
- 服务端发射 `chat/reasoning`、`chat/toolCallConfirmed`、`chat/turnRewound`，
  Android 未处理（`chat/reasoning` 只在 `AhpEvents.ALL` 声明里出现，没消费逻辑）。

## 4. 客户端动作（dispatchAction）

| 服务端支持（8） | Air 侧对应（`AirAhpSessionControls`） |
| --- | --- |
| `sendMessage`/`startTurn`/`prompt`/`sendPrompt` | `update`（setPreference / setDraftPlan） |
| `stopTurn`/`cancelTurn`/`cancel` | `cancelPrompt` |
| `rename` | `rename` |
| `setArchived`/`setListedArchived` | `markDone` / `reopen` |
| `completeInput` | `respondElicitation` |
| `requestInput` | —（服务端发起，客户端应答） |
| `confirm` | `respondApproval` |
| `rewind`（自建） | — |

未实现：`setRead`（已读）、`setPreference`（会话偏好：模型/模式/effort）、
`setDraftPlan`、`stopAsyncTask`、`markDone/reopen`（部分由 setArchived 承担）。

## 5. ACP（服务端 `go/internal/acp` vs Air 笔记）

| Air ACP | 我们 | 状态 |
| --- | --- | --- |
| `initialize` | ✅ | 已实现，含 capabilities |
| `session/new` / `session/load` | ✅ | 已实现（Air 用 load） |
| `session/prompt` | ✅ | 流式更新 + 权限请求 |
| `session/cancel` | ✅ | `session/cancel` 通知 |
| `session/set_config_option` | ❌ | 未实现（切换模型/模式） |
| `_session/steering` | ❌ | 未实现（中途引导） |
| `session/update` 判别值 | 🟡 | 支持 `agent_message_chunk`、`agent_thought_chunk`、`tool_call`、`tool_call_update`、`turn_end`；缺 `user_message_chunk`、`plan`、`plan_update`、`available_commands_update`、`config_option_update`、`current_mode_update`、`session_info_update` |
| 权限/终端/文件反向请求 | ✅ | 支持 `session/request_permission`、`fs/read_text_file`、`fs/write_text_file`、`terminal/create|output|wait_for_exit|kill|release` |

## 6. link-pair REST（AirPair）

| Air 端点 | 我们 |
| --- | --- |
| `GET /v0/machines` | ✅（返回占位列表，非真实主机） |
| `POST /v0/devices` | ✅ |
| `DELETE /v0/devices/{id}` | ✅ |
| `PUT|DELETE /v0/devices/{id}/push-token` | ❌ 没有独立端点（推送注册走 `/api/devices/register`） |
| `GET /v0/pairing?code=` | ✅ |
| `POST /v0/pairing` | ✅ |
| `POST /v0/pairing/claim` | ✅ |
| `POST /v0/connect-requests` | ✅ |
| host-events WebSocket（auth/presence/attention/connection-request update） | ❌ 未实现 |

## 7. 手机端 UI 与文案

| 项 | Air | 我们 | 状态 |
| --- | --- | --- | --- |
| 路由 | Home(Cloud/Remote)、Project、Chat、Search、Settings、NotificationSettings、ManageHosts | 全部对应；另有 Automations、Feedback、FileViewer、Terminal | ✅（多出 4 个） |
| 弹层/对话框 | Configure、ListOptions、AttachmentSource、TaskMenu、TaskDetails、ToolDetail、Queue、QueueMessageActions、Pairing、EnvironmentPicker、ModelDetails、Rename、Confirm | 全部对应；另有 RemoteAdd、Projects、ReviewDetail、SessionUsage、HomeMenu、BalanceSettings | ✅ |
| 字符串 | 1392 个 key | 全部存在（0 缺失） | ✅ |
| 图标 | 948 个 XML 矢量 | 已按 Air 清单恢复（`res/drawable`） | 🟡 未逐项核对 |
| 三标签（云/远程/数据） | Cloud / Remote / Data | 对应 | ✅ |

## 8. 存储与设置（`notes/logic-protocol.md` §6）

Air 的持久化文件（`qi7.a`）：agent_favorites、agent_models、cloud_draft_picks、
factory_inbox_read_v2、favorite_people、ijair_installation、org_people、org_selection、
outgoing_messages、outgoing_message_pauses、preferences_*、remembered_org_user、
selected_agent、selected_environment_v2、selected_repo_v1、session_activity_previews、
session_draft_attachments、session_drafts、session_history_records、session_launches、
session_transcripts、task_project_names、task_project_sharing、task_sharing、
unsaved_session.marker。

我们：单一 `link_prefs` SharedPreferences 快照（`link_state_snapshot`）+ `auth_token` /
`device_id` / `installation_id` / `paired_hosts`。功能等价，但 **多设备会话历史、
出站队列（QueueManifest）、草稿附件恢复** 未按 Air 的文件粒度持久化；组织/工厂收件箱
相关键无对应功能（已判定不做）。

## 9. 优先补齐清单

**P0（影响主流程真实感）**
1. `chat/responsePart`、`chat/usage`、`chat/toolCallAuthResolved` 三处收发错位，
   二选一并统一（建议服务端补发，Android 已有消费逻辑）。
2. `chat/usage`、`chat/reasoning`、`chat/toolCallConfirmed`、`chat/turnRewound`
   在 Android 侧补上处理。
3. `session/ready`、`session/chatUpdated`、`session/inputNeededSet/Removed` 补发。
4. `session/set_config_option`、`_session/steering`（切换模型/中途引导）。
5. `dispatchAction` 补 `setRead`、`setPreference`、`markDone/reopen`。
6. `disposeTerminal`、`resourceRequest` 服务端补实现（或从 Android 常量删掉）。

**P1（完整性）**
7. `user_message_chunk`、`plan`、`plan_update`、`available_commands_update`、
   `config_option_update`、`current_mode_update`、`session_info_update` 映射。
8. `changeset/*` 事件族（对话内 diff 实时更新）。
9. `terminal/*` 事件族（手机端 TerminalScreen 已有，但服务端不发事件）。
10. 推送令牌端点 `/v0/devices/{id}/push-token` 与 host-events WS。

**P2（按需）**
11. `annotations/*`、`canvas/*`、`automation*` 事件。
12. `session/mcpServer*`、`customization*`、`workingDirectory*`。
13. IDE 宿主专属 AHP 方法（`resourceList/Copy/Move` 等）：若将来由 VS Code 插件
    充当宿主，则由插件侧实现，不在本仓库服务端做。

## 10. 复核方式

- 协议名：`rg -o 'constructorimpl\("[^"]+"' plugin-jadx/.../ActionType.java`
- 方法名：`rg -o 'public static final String [A-Z_]+ = "[^"]+"' .../AirAhpMethod.java`
- 字符串：`notes/strings-en.txt` 键集合与本仓库 `values/strings.xml` 键集合做 `comm -23`（结果为空）。


## 11. 补齐记录（2026-12-28 第二次提交）

包名：`com.barezen.link` → `com.barezen.tnt`（Android namespace/applicationId/源码包路径、
KMP `shared`/`core` 的包路径、iOS bundle id、Go module `github.com/barezen/link` →
`github.com/barezen/tnt`）；应用名 `TNT` → `TNT`。

服务端（`go/internal/hub`、`go/internal/acp`、`cmd/server`）新增：

| 项 | 内容 |
| --- | --- |
| 事件 | `chat/responsePart`、`chat/usage`、`chat/toolCallAuthResolved`、`chat/truncated`、`session/ready`、`session/chatAdded`、`session/inputNeededSet`、`session/inputNeededRemoved`、`session/activityChanged`、`session/isReadChanged`、`session/metaChanged`、`session/configChanged`、`session/changesetsChanged`、`changeset/fileSet`、`changeset/statusChanged`、`root/agentsChanged`、`terminal/cleared`、`automation/*`（createRequested/set/updateRequested/removed）、`automationRun/*`（lifecycleChanged/sessionSet） |
| 动作 | `setRead` / `markRead` / `markUnread`、`setPreference`（并兼容 `configure`）、`markDone`、`reopen`、`setDraftPlan`、`stopAsyncTask` |
| 方法 | `disposeTerminal`、`resourceRequest`、`resourceList`、`resourceCopy`、`resourceMove` |
| ACP | `session/set_config_option`、`_session/steering`；`session/update` 新增 `user_message_chunk`、`plan`、`plan_update`、`available_commands_update`、`config_option_update`、`current_mode_update`、`session_info_update` 映射；回合开始前按会话偏好下发配置 |
| link-pair | `PUT/DELETE /link-pair/v0/devices/{id}/push-token`、`/link-pair/v0/host-events` WebSocket（auth→ack、machineUpdated、connectionRequestUpdate 广播） |

手机端（`app/androidApp`）新增事件处理：`chat/reasoning`、`chat/toolCallConfirmed`、
`chat/turnRewound`、`chat/truncated`、`session/isReadChanged`、`session/ready` 等；
新增 AHP 方法：`setRead`、`setPreference`、`markDone`、`reopen`；打开会话时自动上报已读。

验证：`go build ./...`、`go test ./... -count=1`、`scripts/smoke.sh`（12/12）、
`./gradlew :app:androidApp:assembleDebug` 均通过。

第三批（同一提交内继续补齐）：

| 项 | 内容 |
| --- | --- |
| 终端事件 | `/ws/terminal` 接入广播：`terminal/claimed`、`terminal/cwdChanged`、`terminal/titleChanged`、`terminal/commandDetectionAvailable`、`terminal/data`、`terminal/input`、`terminal/resized`、`terminal/commandExecuted`、`terminal/commandFinished`、`terminal/exited`、`terminal/cleared` |
| 队列与后台任务 | `queueMessage`/`setPendingMessage`、`removePendingMessage`、`reorderQueue`、`setBackgroundWork`/`removeBackgroundWork` 动作与 `chat/pendingMessageSet|Removed`、`chat/queuedMessagesReordered`、`chat/backgroundWorkSet|Removed` 事件 |
| 会话字段 | `session/workingDirectorySet|Removed|Replaced`、`session/customizationUpdated|Removed|Toggled|Changed`、`session/mcpServerStateChanged|Start|Stop|BackgroundRequested`、`session/defaultChatChanged`、`session/activeClientSet|Removed` |
| 批注与画布 | `annotations/set|updated|removed|entrySet|entryRemoved`、`canvas/stateChanged`、`resourceWatch/changed`（资源写入后广播） |
| 根状态 | `initialize` 返回 `config` 并广播 `root/configChanged`、`root/terminalsChanged` |

仍未补齐（属于 IDE 宿主专属，等 VS Code 插件接管后由插件侧实现）：
`createTerminal`、`completions`、`resolveSessionConfig`、`sessionConfigCompletions`、
`invokeChangesetOperation`、`x-air-ij/openProject`、`x-air-ij/attentionSeen`、`x-air-icon/*`。

## 12. 审批与输入表单对齐（2026-12-28 第三轮）

- 审批：服务端下发的 `auth` 带 `toolCallId`、`toolName`、`title`、`confirmationTitle`（按工具类型生成
  Run command? / Make edits? / Run MCP tool? / Read file? / Approve plan）、`autoApproved`、`optionId`、
  `options`（ACP 权限选项映射为 `ConfirmationOption{id,label,kind:approve|deny,acpKind}`，缺省 approve/deny）、
  `editable`；`confirm` 支持 `selectedOptionId`、`reason`、`reasonMessage`、`editedToolInput`、`userSuggestion`，
  并按 `deny` 前缀推断拒绝。
- 手机端审批卡片：显示 `Tool input`、`Edit <file>` 列表（`edits`），`editable` 时允许修改工具入参并上报
  `editedToolInput`。
- 输入请求表单：`InputQuestion` 支持 `optionItems`（含 description/recommended）、`allowFreeformInput`、
  `defaultValue`、`min`/`max`、必填校验；界面支持单选/多选、布尔、文本与多问题分步（上一题 / 下一题 / 提交）。
- 队列：`QueuedMessage` 与持久化结构带 Air 的 `status/attemptCount/nextAttemptAt/lastError/...` 字段，
  `QueueFlushWorker` 按指数退避重试。
