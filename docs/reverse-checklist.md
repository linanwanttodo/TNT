# TNT 反向工程与功能对齐清单

> 目标：把手机端做到功能/协议 1:1，再做服务器端，最后做桌面端。
> 品牌统一为 TNT（代码里 `air` / `tnt` 命名已全部替换为 `link` / `barezen`）。
> 状态更新：2026-12-27（AHP、持久化、ACP runner、管理后台、配对、E2EE、自动化、VCS、通知、遥测均已落地，详见第六节）。

## 一、反向工程资产清单

| 资产 | 位置 | 版本/规模 | 说明 |
| --- | --- | --- | --- |
| 手机 APK（base + split） | `~/桌面/air/phone-apk/` | `1.261220.1`（versionCode 29936300） | base、arm64、en/es/zh、xxxhdpi 分片 |
| 手机 APK 反编译 | `~/桌面/air/phone-jadx/` | 12,661 Java 文件 | 应用自有 `cloud/jetbrains/air/**` 共 133 个；其余为 Jetpack/Koin/OkHttp/Firebase 等第三方 |
| 旧版反编译 | `~/桌面/air/app/` | `1.261202.1` | 只作为 diff 参照，不单独迁移 |
| 手机端产物分析 | `~/桌面/air/AIR-UI-REVERSE.md`、`strings-inventory.md`、`icons-raw.txt`、`tokens.json` | — | UI 逆向笔记 |
| 协议笔记 | `~/桌面/air/notes/` | logic-protocol.md / dto-schemas.txt / protocol-strings.txt / ui-map.txt / strings-en.txt / spec-*.md | AHP、ACP、AirPair REST、E2EE 等已整理 |
| 插件（桌面宿主） | `~/桌面/air/air-plugin/air-plugin/lib/modules/` | 266 个 jar | 关键 jar 已反编译整理：`intellij.air.mobile.ahp.jar` → `docs/protocol-ahp.md`、`docs/protocol-dto.md`；ACP / 配对 / 会话控制行为已按笔记落地 |

### 反编译/抽取状态

1. ✅ `intellij.air.mobile.ahp.jar` → AHP 方法名、参数 DTO、错误码：`docs/protocol-ahp.md`、`docs/protocol-dto.md`。
2. ✅ `intellij.air.mobile.jar`、`intellij.air.shared.mobile.jar`、`intellij.air.frontend.mobile.jar` → 配对、连接、会话/聊天状态机、桌面侧配对 UI：`docs/parity-audit.md` + 手机端 `store/LinkStore.kt`、`protocol/PairingClient.kt`。
3. ✅ `intellij.air.acp*.jar` → ACP 方法与 message 结构：`go/internal/acp`（`initialize`、`session/new|load|prompt|cancel`、`session/update`、权限、终端）。
4. 🟡 `intellij.air.aia.jar`、`intellij.aiagentextensions*.jar` → IDE 侧工具/扩展桥接：仅按需实现了 ACP 终端/权限桥，扩展面板未迁移。
5. ✅ 手机 `cloud/jetbrains/air/mobile/services/ijair/*` → 会话控制动作（rename / archive / stop / confirm / completeInput / configure / resourceRead）参数与语义已对齐。
6. ✅ 反向推出服务器接口面：AHP over WS、link-pair REST、认证、配额/用量、automations、VCS、feedback/telemetry 均在 `go/cmd/server` 实现（剩余项见第五节）。

## 二、协议面现状（对照 `protocol/` 与 `go/`）

| 协议 | 对方 | 现状 | 缺口 |
| --- | --- | --- | --- |
| AHP (JSON-RPC 2.0 over WS) | 服务器 / 宿主 | ✅ 服务端 `go/internal/hub` 与手机端 `protocol/AhpLive.kt` 均实现 `initialize`、`ping`、`reconnect`、`authenticate`、`subscribe`、`unsubscribe`、`listSessions`、`createSession`、`disposeSession`、`fetchTurns`、`dispatchAction`、`resourceRead/Write/Delete`；真实 WebSocket 测试见 `go/internal/hub/hub_e2e_test.go` | 请求超时/重试、帧大小限制、协议版本拒绝与能力协商细化；手机端未接 `refresh` 等错误分类 |
| 事件流 | 服务器 → 手机 | ✅ 手机端 `LinkStore` 已处理 `sessionAdded` / `sessionSummaryChanged` / `sessionRemoved`、`chat/turnStarted`、`chat/delta`、`chat/reasoning`、`chat/responsePart`、`chat/toolCallStart/Complete/AuthRequired/AuthResolved/Confirmed`、`chat/turnComplete`、`chat/turnCancelled`、`chat/error`、`chat/usage`、`chat/inputRequested/Completed`、`session/inputNeededSet/Removed`、`session/titleChanged`、`session/isArchivedChanged` | 无（事件集合已覆盖当前服务端输出） |
| ACP | Agent 进程（stdio） | ✅ 服务端 `go/internal/acp` + `hub/runner.go`：spawn、`initialize`、`session/new`、`session/load`、`session/prompt`、`session/cancel`、`session/update` 流式映射、权限请求（`BAREZEN_ACP_AUTO_APPROVE` 可自动批准）、终端；设置 `BAREZEN_ACP_CMD` 启用，否则走模拟 agent | 手机端按设计不直接 spawn ACP（由服务器托管） |
| AirPair REST（`/link-pair/v0/*`） | 服务器 | ✅ 实现 `/machines`、`/devices`（GET/POST/按 ID 删除或吊销）、`/pairing`（5 分钟配对码）、`/pairing/claim`、`/connect-requests`（创建/列表/接受并发放 relay grant）；设备持久化到 `pairing.json`；手机端 `PairingClient` + `LinkStore` 已接配对码轮询、设备注册与连接请求 | host-events WebSocket 鉴权与被踢（evicted）事件未接 |
| E2EE | 手机 ↔ 宿主 | 🟡 `Noise_XX_25519_ChaChaPoly_SHA256` 协议层已实现：Go `internal/e2ee`（配对响应含 `hostPublicKey`，设备注册/claim 校验 X25519 公钥，`/api/e2ee/handshake` 端到端自测） + Android `protocol/E2eeChannel.kt`（握手三消息、2 字节握手帧、4 字节传输帧、nonce 计数、self-test） | 尚未把 E2eeChannel 接入 AHP WebSocket 传输 |
| 认证 | 服务器 | ✅ `/api/auth/register|login|logout|refresh|forgot|reset|verify-email`、`/api/me`、`/api/usage`；手机端 `AuthClient` 已接登录/注册/`/api/me`，token 存 SharedPreferences，`/ws` 支持 Bearer 或 `?token=` 校验 | 手机端未接 logout/refresh/forgot/reset；错误分类（PermanentAuthFailure 等）未细化 |

## 三、功能模块清单（由反编译代码推出）与现状

状态：✅ 已实现（真实链路）/ 🟡 部分实现或仅界面 / ❌ 缺失

| 模块 | 反编译依据 | 现状 | 说明 |
| --- | --- | --- | --- |
| 会话列表/分组/搜索/筛选 | `ui-map.txt`、`screens/*` | ✅ | 列表走服务端 AHP；分组含 Date/Status/Unread/Project/None；筛选与搜索仍本地过滤 |
| 会话详情（对话流） | `ChatScreen` | ✅ | 真实事件流；pendingInput、plan、审批、变更/diff、usage 均已渲染 |
| 新建任务 | `screens/tasks/run/*`、`AgentSpawner*` | ✅ | 服务端会话，支持附件 |
| 任务附件 | `TaskAttachmentUploadException` 等 | ✅ | `AttachmentUploader`：内容 URI 读取 + base64，图片 MIME 白名单 / 4 MiB、其他 5 MiB、空文件拒绝；随 `sendMessage` 上传 |
| 语音输入 | `VoiceRecordingService`、`VoiceBar.kt` | 🟡 | SpeechRecognizer 实时部分转写；无前台录音服务/录音上传 |
| 会话控制动作 | `services/ijair/*` | ✅ | rename、archive、stop/cancel、confirm、completeInput、configure、resourceRead 走 AHP；控制超时/回滚未细分 |
| 停止/取消回合 | `stopTurn`/`cancelTurn` | ✅ | `AhpLive.stopTurn/cancel`，服务端 `actionCancel` |
| 草稿与队列 | `IjAirChatInputDrafts*`、`messagequeue/*` | 🟡 | 队列与草稿持久化到 SharedPreferences 快照，可编辑/重排/清空；无 WorkManager 离线重发 |
| 审批/输入请求 | `IjAirActionRejectedException`、`pendingInput` | ✅ | `chat/inputRequested`、`chat/toolCallAuthRequired` 接入并可 `confirm`/`completeInput`；缺多选、必填校验、多步表单 |
| 变更/diff 查看 | `clients/vcs/*`、`ComparisonLimit` | 🟡 | 对话内 `TurnChangesCard` / `TaskDetailsSheet` / `LinkDiffView` 可展示 diff；服务端 `/api/vcs/diff` 已实现；手机 Review 的独立 VCS 面板仍用 DemoData |
| PR/CI 评审页 | `Review` 标签 | 🟡 | 服务端 `/api/review/prs`（`BAREZEN_REVIEW_PRS`/`BAREZEN_PRS` JSON）与 `/api/vcs/status|diff` 已实现；手机端未接真实数据 |
| Token/成本统计 | `aimanagement`、`quota/*` | 🟡 | `chat/usage` 事件与 usage chip 已真实更新；服务端 `/api/usage` 已实现（按遥测聚合）；手机 Data 页仍为演示数据 |
| 主机/设备管理 | `ManageHosts`、配对 UI | ✅ | PairingClient + LinkStore，配对主机持久化 `paired_hosts`，支持忘记主机/重置设备 |
| 扫码配对 | `pages/session/connection`、`AirPair*Exception` | ✅ | 配对码生成/轮询、设备注册、claim、连接请求已接真实 REST；配对码 5 分钟过期 |
| E2EE 通道 | `clients/e2ee/*`、`utils/noise/*` | 🟡 | Noise XX 协议层 Go + Android 完成并带测试；未接入 AHP 传输 |
| 推送通知 | `activity/AirFcmService`、`BackgroundWorkService` | 🟡 | 本地通知 `NotifyManager`：审批/输入/完成/失败四通道 + 权限设置；FCM 接收与设备注册未做 |
| 后台保活/重连 | `BackgroundWorkService`、`OutgoingMessageWorker` | 🟡 | AHP 断线重连；无 WorkManager 或前台服务（manifest 已声明前台服务权限） |
| 自动化（automations） | `clients/automations/*` | 🟡 | 服务端 `/api/automations` CRUD、立即运行、运行记录、cron 调度与持久化已实现；手机端无页面/客户端 |
| 仓库连接（GitHub 等） | `services/repoconns/*` | 🟡 | 服务端 VCS 状态/diff 与 PR 列表接口已实现；OAuth 仓库连接未实现 |
| Connectors 授权 | `ConnectorAuthActivity` | ❌ | 非真实产品功能（反编译残留），不实现 |
| 终端（VT 仿真） | `components/terminal/GhosttyVt` | 🟡 | 桌面宿主 `/ws/terminal` 已提供交互 shell；手机端无终端面板 |
| 反馈/表单上传 | `clients/feedback/*` | 🟡 | 仅 UI 占位，无上传接口 |
| 鉴权/账号 | `auth/service/*`、`PermanentAuthFailure` | ✅ | 服务端真实注册/登录/登出/刷新/找回密码/邮箱验证；手机端登录/注册/me + token 持久化 |
| 本地持久化 | `store/*`、`utils/storage/codec/*` | ✅ | 手机 SharedPreferences 快照（会话、草稿、队列、设置、已配对主机）；服务端 `users.json`、`sessions.json`、`pairing.json`、`telemetry.jsonl` 等原子写入 |
| 日志脱敏 | `logging/RedactedThrowable` | ❌ | 无脱敏工具 |

## 四、执行顺序与完成情况（手机 → 服务器 → 桌面）

**阶段 A：手机端补齐协议（基本完成）**
1. ✅ `stopTurn` / `cancel` / `unsubscribe` / `reconnect` / `ping`、`disposeSession`。
2. ✅ 事件补齐：pendingInput、审批、plan、changes、usage、error。
3. ✅ 会话控制动作（rename/archive/stop/confirm/completeInput/configure/resourceRead）。
4. 🟡 草稿与队列持久化完成；离线自动重发（WorkManager）未做。
5. ✅ 真实登录注册与 token（`/api/auth/*`、`/api/me`、`/api/usage`）。

**阶段 B：手机端其余功能（部分完成）**
6. ✅ 附件上传（选择、base64 编码、大小/MIME 校验、错误提示）。
7. 🟡 语音转写（SpeechRecognizer），无前台录音服务。
8. ✅ 主机管理与扫码配对（link-pair REST → 配对/连接请求）。
9. 🟡 E2EE Noise XX 层完成，待接入传输。
10. 🟡 本地通知完成；FCM 与后台保活未做。
11. 🟡 对话内变更/diff 与 usage 已真实；Review/PR/CI 与 Data 页未接真实数据。

**阶段 C：服务器端（基本完成）**
12. ✅ AHP 方法集与错误码对齐（`go/internal/hub`，含资源读写/删除、重连日志、认证）。
13. ✅ 真实 ACP Agent 进程管理（`go/internal/acp` + `hub/runner.go`，stdio JSON-RPC）。
14. ✅ 持久化（用户、会话、设备、自动化、令牌、遥测）+ 配额/用量 API。
15. ✅ 认证、link-pair REST、E2EE 信令与握手、automations、VCS/PR 接口、管理后台、遥测。

**阶段 D：桌面端（完成）**
16. ✅ 插件协议抽取产出 `docs/protocol-ahp.md` 与 `docs/protocol-dto.md`。
17. ✅ Go 桌面宿主：配对二维码、AHP 代理/本地 hub、工作区文件树与 git 状态、WebSocket 终端。
18. ✅ 打包发布：`deploy/build-desktop.sh`、`package-desktop.sh`、systemd 单元、`dist/` 产物。

## 五、下一步立刻要做的事

1. 将 E2EE Noise 通道接入 AHP WebSocket（握手、密钥确认、密文帧收发）。
2. 手机端接入 `/api/automations`（列表/详情/运行/产物）与 `/api/vcs/*`、`/api/review/prs` 实时数据。
3. 手机端 FCM 推送注册与离线队列 Worker（WorkManager + 退避重发）。
4. 会话控制的超时/回滚与错误分类（AHP 请求超时、能力协商、协议版本拒绝）。
5. 剩余界面功能：反馈上传、手机终端面板、日志脱敏。

## 六、子任务完成记录（2026-12-27）

| 子任务 | 提交 | 状态 |
| --- | --- | --- |
| AHP hub 全集：资源、认证、重连、动作、持久化、ACP runner | `22ff784` | ✅ |
| 服务端管理后台与遥测看板 | `76d628b` | ✅ |
| 手机端完整 AHP 事件集与动作派发 | `85b4778` | ✅ |
| 手机端真实配对 API、附件上传、语音转写 | `da377af` | ✅ |
| 本地 SharedPreferences 快照持久化 | `4ff0c3f` | ✅ |
| Hub WebSocket 与服务端 API 端到端测试 | `6730a94` | ✅ |
| 本地通知（审批/输入/完成/失败） | `67124b3` | ✅ |
| 服务端 VCS status/diff 与 review PR 端点 | `4c6efed` | ✅ |
| WS 鉴权、登出/刷新令牌、TLS、HTTPS 文档 | `2115412` | ✅ |
| 真实配对流程与持久化设备注册表 | `26dc057` | ✅ |
| 自动化 API 与 cron 调度器 | `e60dd84` | ✅ |
| 账号找回、邮箱验证、遥测聚合用量 API | `36fc3f3` | ✅ |
| 真实 ACP JSON-RPC runner（含客户端能力） | `2ba3948` | ✅ |
| 桌面宿主打包脚本、浏览器启动、健康检查、配对二维码 | `95573eb` | ✅ |
| 手机端 parity 审计与 5 项 UX/校验补齐 | `a3d9a5a` | ✅ |
| E2EE Noise XX 握手、配对密钥交换、Android 通道 | `e509793` | 🟡 协议层完成，传输接入待办 |
