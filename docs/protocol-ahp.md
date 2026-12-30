# AHP 协议表（从 `intellij.air.mobile.ahp.jar` 反推）

来源：`intellij.air.mobile.ahp.jar`（插件 `intellij.air.mobile.ahp`，2,257 个类）经 jadx 反编译到
`~/桌面/air/plugin-jadx/ahp/`。AHP = Agent Host Protocol，JSON-RPC 2.0 over WebSocket，命名空间 `agent-host-protocol`，协议版本 1.0.0。

## 1. 请求方法（`AirAhpMethod`）

| 常量 | 方法名 | 说明 |
| --- | --- | --- |
| INITIALIZE | `initialize` | 握手：协议版本、clientInfo、能力 |
| PING | `ping` | 心跳，参数 `{channel: root}` |
| RECONNECT | `reconnect` | 断线重连补发（actions / missing） |
| SUBSCRIBE | `subscribe` | 订阅频道（`root` / `session:<id>` / `chat:<id>`） |
| UNSUBSCRIBE | `unsubscribe` | 取消订阅 |
| DISPATCH_ACTION | `dispatchAction` | 向频道提交动作（见第 3 节） |
| CREATE_SESSION | `createSession` | 新建会话 |
| DISPOSE_SESSION | `disposeSession` | 释放会话 |
| LIST_SESSIONS | `listSessions` | 会话列表 |
| FETCH_TURNS | `fetchTurns` | 拉取某 chat 的回合 |
| RESOURCE_READ | `resourceRead` | 读文件/资源 |
| RESOURCE_REQUEST | `resourceRequest` | 请求资源 |
| RESOURCE_WRITE | `resourceWrite` | 写资源 |
| RESOURCE_DELETE | `resourceDelete` | 删资源 |
| DISPOSE_TERMINAL | `disposeTerminal` | 释放终端 |
| OPEN_PROJECT | `x-air-ij/openProject` | 插件扩展：打开项目 |
| ATTENTION_SEEN | `x-air-ij/attentionSeen` | 插件扩展：标记关注 |
| ACTION | `action` | 通用动作入口 |

`AhpCommands`（生成的调用助手）还有：
`resourceList`、`resourceCopy`、`resourceMove`、`authenticate`、`createTerminal`、
`resolveSessionConfig`、`sessionConfigCompletions`、`completions`、`invokeChangesetOperation`。

## 2. 频道与事件（服务端 → 客户端）

路径：`root`、`session/<sessionId>`、`chat/<chatId>`、`terminal/<terminalId>`、`changeset/<id>`、`canvas/<id>`、`automation/<id>`、`annotations/<id>`、`resource/<id>`、`agent/<id>`。

### root
`root/sessionAdded`、`root/sessionRemoved`、`root/sessionSummaryChanged`、`root/activeSessionsChanged`、
`root/agentsChanged`、`root/configChanged`、`root/terminalsChanged`、`x-air-icon/agentsChanged`、`x-air-ij/projectsChanged`

### session
`session/ready`、`session/creationFailed`、`session/metaChanged`、`session/titleChanged`、`session/isArchivedChanged`、
`session/isReadChanged`、`session/activityChanged`、`session/configChanged`、`session/inputNeededSet`、`session/inputNeededRemoved`、
`session/chatAdded`、`session/chatRemoved`、`session/chatUpdated`、`session/chatsReordered`、`session/defaultChatChanged`、
`session/activeClientSet`、`session/activeClientRemoved`、`session/changesetsChanged`、`session/serverToolsChanged`、
`session/workingDirectorySet`、`session/workingDirectoryRemoved`、`session/workingDirectoryReplaced`、
`session/customizationUpdated`、`session/customizationToggled`、`session/customizationRemoved`、`session/customizationsChanged`、
`session/mcpServerStartRequested`、`session/mcpServerStopRequested`、`session/mcpServerBackgroundRequested`、`session/mcpServerStateChanged`

### chat
`chat/turnStarted`、`chat/turnComplete`、`chat/turnCancelled`、`chat/turnResume`、
`chat/delta`、`chat/reasoning`、`chat/responsePart`、`chat/error`、`chat/truncated`、`chat/turnsLoaded`、
`chat/toolCallStart`、`chat/toolCallDelta`、`chat/toolCallReady`、`chat/toolCallContentChanged`、`chat/toolCallComplete`、
`chat/toolCallConfirmed`、`chat/toolCallResultConfirmed`、`chat/toolCallAuthRequired`、`chat/toolCallAuthResolved`、
`chat/inputRequested`、`chat/inputCompleted`、`chat/inputAnswerChanged`、`chat/usage`、
`chat/draftChanged`、`chat/isReadChanged`、`chat/isArchivedChanged`、`chat/activityChanged`、`chat/movableChanged`、`chat/pendingMessageSet`、`chat/pendingMessageRemoved`、`chat/queuedMessagesReordered`、`chat/changesetsChanged`、`chat/canvasesChanged`、`chat/backgroundWorkSet`、`chat/backgroundWorkRemoved`、`chat/workingDirectorySet`、`chat/workingDirectoryRemoved`

### terminal / changeset / canvas / automation / annotations
`terminal/claimed`、`terminal/data`、`terminal/input`、`terminal/resized`、`terminal/exited`、`terminal/cleared`、
`terminal/titleChanged`、`terminal/cwdChanged`、`terminal/commandDetectionAvailable`、`terminal/commandExecuted`、`terminal/commandFinished`

`changeset/fileSet`、`changeset/fileRemoved`、`changeset/contentChanged`、`changeset/filesReviewChanged`、`changeset/operationsChanged`、`changeset/statusChanged`、`changeset/operationStatusChanged`、`changeset/cleared`

`canvas/stateChanged`、`annotations/set`、`annotations/updated`、`annotations/removed`、`annotations/entrySet`、`annotations/entryRemoved`、
`automation/set`、`automation/removed`、`automation/createRequested`、`automation/updateRequested`、
`automationRun/lifecycleChanged`、`automationRun/sessionSet`、`automationRun/sessionRemoved`、`automationRun/primarySessionChanged`、`automationRun/cancelRequested`

## 3. 动作类型（`dispatchAction` 的 `action.type`）

- 对话：`sendMessage`、`cancel`、`completeInput`、`confirm`、`configure`、`rename`、`setArchived`、`setListedArchived`
- 文件/资源：`resourceRead`、`resourceWrite`、`resourceDelete`、`resourceRequest`、`resourceList`、`resourceCopy`、`resourceMove`
- 终端：`createTerminal`、`disposeTerminal`、`terminalInput`、`terminalResize`
- 变更集：`invokeChangesetOperation`
- 会话配置：`resolveSessionConfig`、`sessionConfigCompletions`、`completions`
- 插件扩展：`x-air-ij/openProject`、`x-air-ij/attentionSeen`

（动作的完整枚举见 `AirAhpActionRouter` 的 dispatch 分支；路由实现还处理 `PendingAttachments`、
`StoredAgain`、`PublishedPlan`、`FormAnswers` 等。）

## 4. 错误码（`AhpErrorCodes`）

| 常量 | 值 |
| --- | --- |
| SESSION_NOT_FOUND | -32001 |
| PROVIDER_NOT_FOUND | -32002 |
| SESSION_ALREADY_EXISTS | -32003 |
| TURN_IN_PROGRESS | -32004 |
| UNSUPPORTED_PROTOCOL_VERSION | -32005 |
| AUTH_REQUIRED | -32007 |
| NOT_FOUND | -32008 |
| PERMISSION_DENIED | -32009 |
| ALREADY_EXISTS | -32010 |

## 5. 下一步要抽的 DTO 字段

重点类（都在 `com/microsoft/agenthostprotocol/generated/`）：
`InitializeParams`、`CreateSessionParams`、`ListSessionsParams`、`FetchTurnsParams`、`SubscribeParams`、
`ActionEnvelope`、`Session`、`Chat`、`Turn`、`ResponsePart`、`ToolCall`、`Changeset`、`Usage`、`AgentInfo`、`Terminal`。

抽取方式：jadx 反编译结果里读 `@Serializable` 数据类的字段名（已是源码可读），逐个整理成 JSON schema 表，
再对照 `docs/dto-schemas.txt`（手机端已有笔记）合并。
