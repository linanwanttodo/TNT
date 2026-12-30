package com.barezen.tnt.protocol

// 线协议数据结构：AHP/ACP JSON-RPC 消息、TntPair 中继、HTTP 接口与附件上传等序列化模型。

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonArray

// 线协议结构提取自 APK 的 kotlinx.serialization 描述符。
// 字段名称与可选性严格遵循描述符，以保证与自托管 TNT 中继/主机的消息兼容。

/** AHP 初始化请求参数：通道、协议版本、客户端信息与初始订阅。 */
@Serializable
data class AhpInitializeParams(
    val channel: String,
    val protocolVersions: List<Int> = listOf(1),
    val clientId: String = "",
    val clientInfo: JsonObject? = null,
    val initialSubscriptions: List<String> = emptyList(),
    val locale: String? = null,
    val capabilities: JsonObject? = null,
    @SerialName("_meta") val meta: JsonObject? = null,
)

/** 服务端/客户端实现信息：名称、版本与标题。 */
@Serializable
data class AhpImplementation(
    val name: String,
    val version: String? = null,
    val title: String? = null,
)

/** AHP 初始化响应：协议版本、服务器序号、状态快照与能力信息。 */
@Serializable
data class AhpInitializeResult(
    val protocolVersion: Int = 1,
    val serverSeq: Long = 0,
    val snapshots: JsonObject? = null,
    val serverInfo: AhpImplementation? = null,
    val defaultDirectory: String? = null,
    val completionTriggerCharacters: List<String> = emptyList(),
    val terminalCommandPrefix: String? = null,
    @SerialName("_meta") val meta: JsonObject? = null,
)

/** 模型信息：ID、提供方、上下文窗口、令牌上限与能力标记。 */
@Serializable
data class AhpModelInfo(
    val id: String,
    val provider: String? = null,
    val name: String = "",
    val maxContextWindow: Int? = null,
    val maxOutputTokens: Int? = null,
    val maxPromptTokens: Int? = null,
    val supportsVision: Boolean? = null,
    val policyState: JsonElement? = null,
    val configSchema: JsonElement? = null,
    @SerialName("_meta") val meta: JsonObject? = null,
)

/** 智能体信息：提供方、显示名、描述、模型列表与能力配置。 */
@Serializable
data class AhpAgentInfo(
    val provider: String,
    val displayName: String = "",
    val description: String = "",
    val models: List<AhpModelInfo> = emptyList(),
    val protectedResources: List<JsonElement> = emptyList(),
    val customizations: List<JsonElement> = emptyList(),
    val capabilities: JsonObject? = null,
)

/** 项目信息：项目 ID、显示名、类型、来源角色、分支与能力。 */
@Serializable
data class AhpProject(
    val projectId: String,
    val displayName: String? = null,
    val kind: String = "",
    val sourceRole: String = "",
    val parentProjectId: String? = null,
    val branch: String? = null,
    val available: Boolean = true,
    val capabilities: List<String> = emptyList(),
    val iconHint: String? = null,
    val selected: Boolean? = null,
)

/** 项目目录：项目列表包装。 */
@Serializable
data class AhpProjectCatalogue(val projects: List<AhpProject> = emptyList())

/** 根状态快照：智能体、活动会话、终端与配置。 */
@Serializable
data class AhpRootState(
    val agents: List<AhpAgentInfo> = emptyList(),
    val activeSessions: List<String> = emptyList(),
    val terminals: List<String> = emptyList(),
    val config: JsonObject? = null,
    @SerialName("_meta") val meta: JsonObject? = null,
)

/** 会话状态：提供方、标题、状态、聊天列表、项目、配置与输入需求。 */
@Serializable
data class AhpSessionState(
    val provider: String = "",
    val title: String = "",
    val status: String = "",
    val lifecycle: String = "",
    val activeClients: List<String> = emptyList(),
    val chats: List<JsonElement> = emptyList(),
    val activity: String? = null,
    val origin: String? = null,
    val project: AhpProject? = null,
    val workingDirectories: List<String> = emptyList(),
    val annotations: JsonObject? = null,
    val creationError: JsonObject? = null,
    val serverTools: List<JsonElement> = emptyList(),
    val defaultChat: String? = null,
    val config: JsonObject? = null,
    val customizations: List<JsonElement> = emptyList(),
    val changesets: List<JsonElement> = emptyList(),
    val inputNeeded: List<JsonElement> = emptyList(),
    @SerialName("_meta") val meta: JsonObject? = null,
)

/** 会话摘要：资源 URI、标题、状态、时间戳、项目与聊天列表。 */
@Serializable
data class AhpSessionSummary(
    val resource: String = "",
    val provider: String = "",
    val title: String = "",
    val status: String = "",
    val createdAt: Long = 0,
    val modifiedAt: Long = 0,
    val activity: String? = null,
    val origin: String? = null,
    val project: AhpProject? = null,
    val workingDirectories: List<String> = emptyList(),
    val annotations: JsonObject? = null,
    val changes: JsonObject? = null,
    val chats: List<JsonElement> = emptyList(),
    val defaultChat: String? = null,
    @SerialName("_meta") val meta: JsonObject? = null,
)

/** 聊天状态：资源、标题、轮次、活动回合、排队消息与草稿。 */
@Serializable
data class AhpChatState(
    val resource: String = "",
    val title: String = "",
    val status: String = "",
    val modifiedAt: Long = 0,
    val turns: List<AhpTurn> = emptyList(),
    val turnsNextCursor: String? = null,
    val activity: String? = null,
    val origin: String? = null,
    val interactivity: String? = null,
    val workingDirectories: List<String> = emptyList(),
    val activeTurn: AhpActiveTurn? = null,
    val steeringMessage: JsonElement? = null,
    val queuedMessages: List<AhpPendingMessage> = emptyList(),
    val draft: JsonElement? = null,
    val backgroundWork: List<JsonElement> = emptyList(),
    val changesets: List<JsonElement> = emptyList(),
    @SerialName("_meta") val meta: JsonObject? = null,
)

/** 聊天消息：文本、来源、附件、模型与智能体选择。 */
@Serializable
data class AhpMessage(
    val text: String = "",
    val origin: String = "",
    val attachments: List<AhpContentRef> = emptyList(),
    val model: AhpModelSelection? = null,
    val agent: AhpAgentSelection? = null,
    @SerialName("_meta") val meta: JsonObject? = null,
)

/** 模型选择：模型 ID 与配置。 */
@Serializable
data class AhpModelSelection(val id: String, val config: JsonObject? = null)

/** 智能体选择：智能体 URI。 */
@Serializable
data class AhpAgentSelection(val uri: String = "")

/** 内容引用：URI、大小提示、内容类型与随机数。 */
@Serializable
data class AhpContentRef(
    val uri: String,
    val sizeHint: Long? = null,
    val contentType: String? = null,
    val nonce: String? = null,
)

/** 待处理/排队消息：ID 与消息体。 */
@Serializable
data class AhpPendingMessage(val id: String = "", val message: AhpMessage = AhpMessage())

/** 对话轮次：ID、用户消息、响应片段、状态、耗时与用量。 */
@Serializable
data class AhpTurn(
    val id: String = "",
    val message: AhpMessage? = null,
    val responseParts: List<JsonElement> = emptyList(),
    val state: String = "",
    val startedAt: Long? = null,
    val duration: Long? = null,
    val usage: JsonObject? = null,
)

/** 进行中的回合：ID、开始时间、消息、响应片段与用量。 */
@Serializable
data class AhpActiveTurn(
    val id: String = "",
    val startedAt: Long = 0,
    val message: AhpMessage = AhpMessage(),
    val responseParts: List<JsonElement> = emptyList(),
    val usage: JsonObject? = null,
)

/** 工具确认选项：ID、标签、类型与分组。 */
@Serializable
data class AhpConfirmationOption(
    val id: String = "",
    val label: String = "",
    val kind: String = "",
    val group: String? = null,
)

/** 聊天输入请求：ID、提示信息、链接、问题列表与回答。 */
@Serializable
data class AhpChatInputRequest(
    val id: String = "",
    val message: String? = null,
    val url: String? = null,
    val questions: List<JsonElement> = emptyList(),
    val answers: JsonObject? = null,
)

/** 输入问题选项：ID、标签、描述与是否推荐。 */
@Serializable
data class AhpChatInputOption(
    val id: String = "",
    val label: String = "",
    val description: String? = null,
    val recommended: Boolean? = null,
)

/** 工具调用：名称、调用消息、状态、内容、编辑项、确认与认证信息。 */
@Serializable
data class AhpToolCall(
    val toolCallId: String = "",
    val toolName: String = "",
    val displayName: String = "",
    val invocationMessage: String = "",
    val confirmed: Boolean? = null,
    val status: String? = null,
    val intention: String? = null,
    val contributor: String? = null,
    val toolInput: JsonElement? = null,
    val content: List<JsonElement> = emptyList(),
    val success: Boolean? = null,
    val pastTenseMessage: String? = null,
    val reason: String? = null,
    val reasonMessage: String? = null,
    val selectedOption: String? = null,
    val options: List<AhpConfirmationOption> = emptyList(),
    val confirmationTitle: String? = null,
    val riskAssessment: JsonElement? = null,
    val edits: List<JsonElement> = emptyList(),
    val editable: Boolean? = null,
    val auth: JsonObject? = null,
    @SerialName("_meta") val meta: JsonObject? = null,
)

/** 动作信封：通道、动作内容、服务器序号、来源与拒绝原因。 */
@Serializable
data class AhpActionEnvelopeWire(
    val channel: String = "",
    val action: JsonElement,
    val serverSeq: Long = 0,
    val origin: AhpActionOrigin? = null,
    val rejectionReason: String? = null,
)

/** 动作来源：客户端 ID 与客户端序号。 */
@Serializable
data class AhpActionOrigin(val clientId: String = "", val clientSeq: Long = 0)

/** 派发动作参数：通道、客户端序号与动作。 */
@Serializable
data class AhpDispatchActionParams(
    val channel: String,
    val clientSeq: Long,
    val action: JsonElement,
)

/** 订阅参数：通道、投递方式、视图与元数据。 */
@Serializable
data class AhpSubscribeParams(
    val channel: String,
    val delivery: String? = null,
    val view: String? = null,
    @SerialName("_meta") val meta: JsonObject? = null,
)

/** 重连参数：通道、客户端 ID、已见序号与订阅列表。 */
@Serializable
data class AhpReconnectParams(
    val channel: String,
    val clientId: String,
    val lastSeenServerSeq: Long = 0,
    val subscriptions: List<AhpSubscribeParams> = emptyList(),
    @SerialName("_meta") val meta: JsonObject? = null,
)

/** 错误信息：错误类型、消息、堆栈与元数据。 */
@Serializable
data class AhpErrorInfo(
    val errorType: String = "",
    val message: String = "",
    val stack: String? = null,
    @SerialName("_meta") val meta: JsonObject? = null,
)

// --- TntPair 线协议（手机 <-> 云端配对 / 端到端加密中继） ---

/** 连接请求体：IDE 实例、设备 ID 与协议。 */
@Serializable
data class WireConnectRequestRequest(
    val ideInstanceId: String,
    val deviceId: String,
    val protocol: String = "ahp",
)

/** 连接请求响应：请求 ID、机器、IDE 实例与中继会话授权。 */
@Serializable
data class WireConnectRequestResponse(
    val requestId: String,
    val machineId: String,
    val ideInstanceId: String,
    val relaySession: WireRelaySessionGrant? = null,
)

/** 中继会话授权：会话 ID、中继地址、令牌、过期时间与协议。 */
@Serializable
data class WireRelaySessionGrant(
    val sid: String,
    val relayUrl: String,
    val token: String,
    val expiresAt: Long,
    val protocol: String,
)

/** 机器信息：ID、显示名、IDE 实例、系统与最后在线时间。 */
@Serializable
data class WireMachine(
    val machineId: String,
    val displayName: String = "",
    val ides: List<WireIdeInstance> = emptyList(),
    val os: String? = null,
    val lastSeenAt: Long? = null,
)

/** IDE 实例：ID、项目列表、能力、协议、在线状态与版本信息。 */
@Serializable
data class WireIdeInstance(
    val ideInstanceId: String,
    val projects: List<WireProject> = emptyList(),
    val capabilities: List<String> = emptyList(),
    val protocols: List<String> = emptyList(),
    val online: Boolean = false,
    val productCode: String? = null,
    val ideVersion: String? = null,
    val lastSeenAt: Long? = null,
)

/** 项目简要信息：项目 ID 与显示名。 */
@Serializable
data class WireProject(val projectId: String, val displayName: String? = null)

/** 注册设备请求：安装键、平台、显示名、型号与指纹。 */
@Serializable
data class WireRegisterDeviceRequest(
    val installationKey: String,
    val platform: String,
    val displayName: String = "",
    val model: String = "",
    val clientFingerprintId: String? = null,
)

/** 注册设备响应：设备 ID。 */
@Serializable
data class WireRegisterDeviceResponse(val deviceId: String)

/** 认证令牌。 */
@Serializable
data class WireAuth(val token: String)

/** 确认响应：令牌刷新提前量、服务器时间与重连退避。 */
@Serializable
data class WireAck(
    val authRefreshBeforeSeconds: Int = 0,
    val serverTime: Long = 0,
    val reconnectBackoff: WireBackoff? = null,
)

/** 重连退避参数：基础与最大毫秒数。 */
@Serializable
data class WireBackoff(val baseMs: Long = 1000, val maxMs: Long = 30000)

/** 关注/提醒事件：事件 ID、机器、IDE、会话、类型与时间。 */
@Serializable
data class WireAttention(
    val eventId: String,
    val machineId: String,
    val ideInstanceId: String,
    val sessionId: String,
    val kind: String? = null,
    val occurredAt: Long = 0,
)

/** 推送令牌请求。 */
@Serializable
data class WirePushTokenRequest(val token: String)

/** 通用事件信封：类型与负载。 */
@Serializable
data class WireEnvelope(val type: String? = null, val payload: JsonElement? = null)

// --- ACP 线协议类型 ---

/** 可用命令：名称、描述、输入提示与元数据。 */
@Serializable
data class WireAvailableCommand(
    val name: String,
    val description: String? = null,
    val input: WireCommandInput? = null,
    @SerialName("_meta") val meta: JsonObject? = null,
)

/** 命令输入提示。 */
@Serializable
data class WireCommandInput(val hint: String? = null)

/** 会话附件文件：文件名、MIME 与字节数。 */
@Serializable
data class SessionFile(val name: String, val mimeType: String, val byteSize: Long? = null)

/** 会话图片引用：键、MIME 与字节数。 */
@Serializable
data class SessionImageRef(val key: String, val mimeType: String, val byteSize: Long? = null)

/** 会话计划条目：内容、优先级与状态。 */
@Serializable
data class SessionPlanEntry(val content: String, val priority: String = "medium", val status: String = "pending")

/** 工具调用位置：路径与行号。 */
@Serializable
data class SessionToolCallLocation(val path: String, val line: Int? = null)

/** 工具调用内容资源引用：URI、大小提示、类型与随机数。 */
@Serializable
data class SessionToolCallContentResource(
    val uri: String,
    val sizeHint: Long? = null,
    val contentType: String? = null,
    val nonce: String? = null,
)

/** 文件侧内容：URI 与文本内容。 */
@Serializable
data class SessionToolCallContentFileSide(val uri: String, val content: String? = null)

/** 文件编辑：修改前后内容与 diff。 */
@Serializable
data class SessionToolCallFileEdit(val before: SessionToolCallContentFileSide? = null, val after: SessionToolCallContentFileSide? = null, val diff: String? = null)

// --- HTTP 数据传输对象 ---

/** 任务 DTO：ID、名称、所有者、共享标记、仓库状态与创建时间。 */
@Serializable
data class WireTask(
    val id: String,
    val name: String,
    val owner: String = "",
    val shared: Boolean = false,
    val repositoryState: JsonObject? = null,
    val createdAt: Long = 0,
)

/** 任务列表 DTO：条目与总数。 */
@Serializable
data class WireTaskList(val items: List<WireTask> = emptyList(), val total: Int = 0)

/** 会话 V2 DTO：会话 ID、名称、所有者、状态、更新时间等。 */
@Serializable
data class WireSessionV2(
    val sessionId: String,
    val sessionName: String = "",
    val ownerId: String = "",
    val status: String = "",
    val updatedAt: Long = 0,
    val agentType: String? = null,
    val launchedFrom: String? = null,
    val taskId: String? = null,
)

/** 附件上传信息：ID、URI、名称与上传地址。 */
@Serializable
data class WireAttachmentUploadInfo(
    val id: String,
    val uri: String,
    val name: String,
    val uploadUrl: String,
)

/** 反馈回执：永久链接与关联议题。 */
@Serializable
data class WireFeedbackReceipt(val permalink: String = "", val issue: JsonObject? = null)

/** 语音转写结果：文本。 */
@Serializable
data class WireTranscription(val text: String = "")

/** HTTP 错误响应：错误码与消息。 */
@Serializable
data class WireHttpError(val error: String? = null, val message: String? = null)
