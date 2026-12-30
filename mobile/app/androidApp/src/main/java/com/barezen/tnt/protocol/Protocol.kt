package com.barezen.tnt.protocol

// 协议常量定义：ACP/AHP 方法名、事件名、路径常量、JSON 配置和 JSON-RPC 工具函数。

import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.intOrNull
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put

/** ACP（Agent Client Protocol）在 TNT 主机与智能体进程之间使用的 JSON-RPC 方法名。 */
object AcpMethods {
    const val INITIALIZE = "initialize"
    const val AUTHENTICATE = "authenticate"
    const val AUTHENTICATE_LINK_NOT_REQUIRED = "authenticate/linkNotRequired"
    const val SESSION_CREATE = "session/create"
    const val SESSION_LOAD = "session/load"
    const val SESSION_PROMPT = "session/prompt"
    const val SESSION_CANCEL = "session/cancel"
    const val SESSION_RENAME = "session/rename"
    const val SESSION_UPDATE = "session/update"
    const val SESSION_SET_CONFIG_OPTION = "session/set_config_option"
    const val SESSION_SET_MODE = "session/set_mode"

    const val CHAT_TOOL_CALL_AUTH_REQUIRED = "chat/toolCallAuthRequired"
    const val CHAT_TOOL_CALL_APPROVE = "chat/toolCallApprove"
    const val CHAT_INPUT_ANSWER = "chat/inputAnswer"

    const val TERMINAL_CLAIM = "terminal/claim"
    const val TERMINAL_INPUT = "terminal/input"
    const val TERMINAL_RESIZE = "terminal/resize"
    const val TERMINAL_RELEASE = "terminal/release"

    const val RESOURCE_READ = "resource/read"
    const val RESOURCE_WRITE = "resource/write"
    const val RESOURCE_DELETE = "resource/delete"

    const val MODEL_LIST = "model/list"
    const val AGENT_LIST = "agent/list"
    const val COMMAND_LIST = "command/list"
    const val SKILL_LIST = "skill/list"
}

/** AHP（TNT Host Protocol）在已认证通道上使用的 JSON-RPC 方法名。 */
object AhpMethods {
    const val INITIALIZE = "initialize"
    const val SUBSCRIBE = "subscribe"
    const val UNSUBSCRIBE = "unsubscribe"
    const val RECONNECT = "reconnect"
    const val PING = "ping"
    const val CREATE_SESSION = "createSession"
    const val DISPOSE_SESSION = "disposeSession"
    const val CONTROL_SESSION = "controlSession"
    const val LIST_SESSIONS = "listSessions"
    const val FETCH_TURNS = "fetchTurns"
    const val DISPATCH_ACTION = "dispatchAction"
    const val OPEN_PROJECT = "openProject"
    const val DISPOSE_TERMINAL = "disposeTerminal"
    const val RESOURCE_READ = "resourceRead"
    const val RESOURCE_WRITE = "resourceWrite"
    const val RESOURCE_DELETE = "resourceDelete"
    const val RESOURCE_REQUEST = "resourceRequest"
}

/** 服务端发往客户端的 AHP 状态事件名，保持原样以兼容自托管中继。 */
object AhpEvents {
    val ALL: List<String> = listOf(
        "root/agentsChanged",
        "root/activeSessionsChanged",
        "root/configChanged",
        "root/sessionAdded",
        "root/sessionRemoved",
        "root/sessionSummaryChanged",
        "root/terminalsChanged",
        "session/activityChanged",
        "session/chatAdded",
        "session/chatRemoved",
        "session/chatUpdated",
        "session/chatsReordered",
        "session/configChanged",
        "session/creationFailed",
        "session/customizationRemoved",
        "session/customizationToggled",
        "session/customizationUpdated",
        "session/customizationsChanged",
        "session/defaultChatChanged",
        "session/inputNeededRemoved",
        "session/inputNeededSet",
        "session/isArchivedChanged",
        "session/isReadChanged",
        "session/metaChanged",
        "session/ready",
        "session/titleChanged",
        "session/changesetsChanged",
        "chat/activityChanged",
        "chat/delta",
        "chat/reasoning",
        "chat/responsePart",
        "chat/turnStarted",
        "chat/turnComplete",
        "chat/turnCancelled",
        "chat/error",
        "chat/truncated",
        "chat/turnsLoaded",
        "chat/toolCallStart",
        "chat/toolCallReady",
        "chat/toolCallAuthRequired",
        "chat/toolCallAuthResolved",
        "chat/toolCallContentChanged",
        "chat/toolCallComplete",
        "chat/toolCallConfirmed",
        "chat/toolCallResultConfirmed",
        "chat/inputRequested",
        "chat/inputAnswerChanged",
        "chat/inputCompleted",
        "chat/pendingMessageSet",
        "chat/pendingMessageRemoved",
        "chat/queuedMessagesReordered",
        "chat/changesetsChanged",
        "chat/backgroundWorkSet",
        "chat/backgroundWorkRemoved",
        "chat/isArchivedChanged",
        "chat/isReadChanged",
        "terminal/claimed",
        "terminal/data",
        "terminal/input",
        "terminal/resized",
        "terminal/commandDetectionAvailable",
        "terminal/commandExecuted",
        "terminal/commandFinished",
        "terminal/cwdChanged",
        "terminal/titleChanged",
        "terminal/cleared",
        "terminal/exited",
        "changeset/cleared",
        "changeset/contentChanged",
        "changeset/fileSet",
        "changeset/fileRemoved",
        "changeset/statusChanged",
    )
}

/** ACP 智能体发送的 `session/update` 事件判别值。 */
object AcpSessionUpdate {
    val ALL: List<String> = listOf(
        "user_message_chunk",
        "agent_message_chunk",
        "agent_thought_chunk",
        "tool_call",
        "tool_call_update",
        "plan",
        "plan_update",
        "available_commands_update",
        "current_mode_update",
        "config_option_update",
        "session_info_update",
        "usage_update",
        "ijtnt/agents_update",
    )
}

/** TntPair 中继接口路径常量。 */
object TntPairPaths {
    const val V0 = "/v0"
    const val DEVICES = "/v0/devices"
    const val MACHINES = "/v0/machines"
    const val CONNECT_REQUESTS = "/v0/connect-requests"
    const val PUSH_TOKEN = "/v0/push-token"
    const val AUTH = "/v0/auth"
    const val WEB_TOPICS_PREFIX = "/topics/"
}

/** HTTP API 路径与环境基础地址常量。 */
object HttpApis {
    const val AGENT_SPAWNER = "/agent-spawner"
    const val TASKS = "/v1/tasks"
    const val TASK_DRAFT = "/v1/tasks/draft"
    const val TASK_BY_ID = "/v1/tasks/{id}"
    const val TASK_NAME = "/v1/tasks/{id}/name"
    const val TASK_SHARE_USERS = "/v1/tasks/{id}/share/users"
    const val TASK_SHARE_PROJECTS = "/v1/tasks/{id}/share/projects"
    const val TASK_SESSIONS = "/v1/tasks/{id}/sessions"
    const val TASK_SESSION_DRAFT = "/v1/tasks/{id}/sessions/draft"
    const val TASK_SESSION_BY_ID = "/v1/tasks/{id}/sessions/{sessionId}"
    const val TASK_SESSION_LAUNCH = "/v1/tasks/{id}/sessions/{sessionId}/launch"
    const val SESSIONS = "/v1/sessions"
    const val SESSION_BY_ID = "/v2/sessions/{id}"
    const val SESSION_STATUS = "/sessions/{id}/status"
    const val SESSION_RESUME = "/sessions/{id}/resume"
    const val SESSION_NAME = "/sessions/{id}/name"
    const val SESSION_HISTORY = "/sessions/{id}/history"
    const val SESSION_ATTACHMENTS = "/sessions/{id}/attachments"
    const val SESSION_ARTIFACTS = "/sessions/{id}/artifacts"
    const val SESSION_ARTIFACT_DOWNLOAD = "/sessions/{id}/artifacts/download"
    const val FEEDBACK_UPLOAD = "https://uploads.jetbrains.com"
    const val TRANSCRIPTION = "/transcription"

    val PRODUCTION_BASE_URLS: List<String> = listOf(
        "https://api.jetbrains.ai",
        "https://api.jetbrains.cloud",
        "https://link.jetbrains.cloud",
    )
    val STAGING_BASE_URLS: List<String> = listOf(
        "https://api.stgn.jetbrains.ai",
        "https://api.stgn.jetbrains.cloud",
        "https://link.stgn.jetbrains.cloud",
    )
    val PREPROD_BASE_URLS: List<String> = listOf(
        "https://api.preprod.jetbrains.ai",
        "https://api.preprod.jetbrains.cloud",
        "https://link.preprod.jetbrains.cloud",
    )
    const val OAUTH_BASE = "https://oauth.account.jetbrains.com"
    const val ACCOUNT_PROFILE = "https://account.jetbrains.com/profile-details"
    const val OAUTH_REDIRECT = "com.barezen.tnt://oauth2redirect"
    const val REPO_CONNECTION_REDIRECT = "com.barezen.tnt://repo-connections/callback"
    const val APP_LINK_BASE = "https://linkm.labs.jb.gg/mobile_redir"
}

/** 协议层共用的宽松 JSON 序列化配置。 */
val TntJson: Json = Json {
    ignoreUnknownKeys = true
    encodeDefaults = false
    explicitNulls = false
    isLenient = true
    coerceInputValues = true
}

/** JSON-RPC 2.0 消息构建与解析辅助。 */
object JsonRpc {
    const val VERSION = "2.0"

    /** 构造 JSON-RPC 请求消息。 */
    fun request(id: Long, method: String, params: JsonElement? = null): JsonObject = buildJsonObject {
        put("jsonrpc", VERSION)
        put("id", id)
        put("method", method)
        if (params != null && params !is JsonNull) put("params", params)
    }

    /** 构造 JSON-RPC 通知消息。 */
    fun notification(method: String, params: JsonElement? = null): JsonObject = buildJsonObject {
        put("jsonrpc", VERSION)
        put("method", method)
        if (params != null && params !is JsonNull) put("params", params)
    }

    /** 构造 JSON-RPC 成功响应。 */
    fun result(id: Long, result: JsonElement): JsonObject = buildJsonObject {
        put("jsonrpc", VERSION)
        put("id", id)
        put("result", result)
    }

    /** 构造 JSON-RPC 错误响应。 */
    fun error(id: Long?, code: Int, message: String, data: JsonElement? = null): JsonObject = buildJsonObject {
        put("jsonrpc", VERSION)
        if (id != null) put("id", id) else put("id", JsonNull)
        put("error", buildJsonObject {
            put("code", code)
            put("message", message)
            if (data != null) put("data", data)
        })
    }

    /** 将 JSON 对象编码为文本。 */
    fun encode(message: JsonObject): String = TntJson.encodeToString(JsonObject.serializer(), message)

    /** 将文本解码为 JSON 对象。 */
    fun decode(text: String): JsonObject = TntJson.parseToJsonElement(text).jsonObject

    // 提取消息 ID 与 method，并判断是否为错误响应。
    fun idOf(message: JsonObject): Long? = message["id"]?.jsonPrimitive?.takeIf { it !is JsonNull }?.content?.toLongOrNull()
    /** 提取消息的方法名。 */
    fun methodOf(message: JsonObject): String? = message["method"]?.jsonPrimitive?.content
    /** 判断消息是否为错误响应。 */
    fun isError(message: JsonObject): Boolean = message["error"] != null && message["error"] !is JsonNull
    /** 提取错误响应中的 message 字段。 */
    fun errorMessage(message: JsonObject): String? = message["error"]?.jsonObject?.get("message")?.jsonPrimitive?.content
    // 提取成功响应的 result 字段。
    fun resultOf(message: JsonObject): JsonElement? = message["result"]
}

/** ACP/AHP 使用的标准 JSON-RPC 错误码。 */
object RpcErrors {
    const val PARSE_ERROR = -32700
    const val INVALID_REQUEST = -32600
    const val METHOD_NOT_FOUND = -32601
    const val INVALID_PARAMS = -32602
    const val INTERNAL_ERROR = -32603
    const val AUTH_REQUIRED = -32001
    const val REQUEST_CANCELLED = -32800
    const val RESOURCE_NOT_FOUND = -32002
    const val PROTOCOL_VERSION_UNSUPPORTED = -32003
}

/** JSON-RPC 错误对象。 */
@Serializable
data class RpcError(val code: Int = 0, val message: String = "", val data: JsonElement? = null)
