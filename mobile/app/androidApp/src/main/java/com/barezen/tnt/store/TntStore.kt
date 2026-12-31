package com.barezen.tnt.store

// 全局状态存储：管理应用状态、实时连接与事件处理、导航、认证、会话/消息/队列、语音输入、持久化、配对与辅助逻辑。

import android.content.Context
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import com.barezen.tnt.model.TntTab
import com.barezen.tnt.model.AppSettings
import com.barezen.tnt.model.Appearance
import com.barezen.tnt.model.Attachment
import com.barezen.tnt.model.AuthRequirement
import com.barezen.tnt.model.ChangedFile
import com.barezen.tnt.model.Chat
import com.barezen.tnt.model.CommitInfo
import com.barezen.tnt.model.ConfirmationOption
import com.barezen.tnt.model.DiffKind
import com.barezen.tnt.model.DiffLine
import com.barezen.tnt.model.InputKind
import com.barezen.tnt.model.InputQuestionOption
import com.barezen.tnt.model.InputQuestion
import com.barezen.tnt.model.InputRequest
import com.barezen.tnt.model.ListOptions
import com.barezen.tnt.model.NotificationPreferences
import com.barezen.tnt.model.PairedHost
import com.barezen.tnt.model.QueuedMessage
import com.barezen.tnt.model.ResponsePart
import com.barezen.tnt.model.Session
import com.barezen.tnt.model.Subagent
import com.barezen.tnt.model.SessionStatus
import com.barezen.tnt.model.SnackbarMessage
import com.barezen.tnt.model.TerminalSession
import com.barezen.tnt.model.systemLanguageCode
import com.barezen.tnt.model.TokenUsage
import com.barezen.tnt.model.ToolCall
import com.barezen.tnt.model.ToolContent
import com.barezen.tnt.model.ToolStatus
import com.barezen.tnt.model.Turn
import com.barezen.tnt.model.TurnState
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.io.File
import java.net.HttpURLConnection
import java.net.URL
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import com.barezen.tnt.protocol.AhpLiveClient
import com.barezen.tnt.protocol.AttachmentException
import com.barezen.tnt.protocol.AttachmentUploader
import com.barezen.tnt.protocol.OutgoingAttachment
import com.barezen.tnt.protocol.PairingClient
import com.barezen.tnt.protocol.PairingPhase
import com.barezen.tnt.protocol.RemoteSession
import com.barezen.tnt.protocol.SearchClient
import com.barezen.tnt.protocol.SearchResult
import com.barezen.tnt.protocol.parseRemoteSession
import com.barezen.tnt.protocol.parseTimestampMillis
import com.barezen.tnt.protocol.resourceUuid
import com.barezen.tnt.protocol.VoiceTranscriber
import com.barezen.tnt.protocol.VcsClient
import android.Manifest
import android.content.pm.PackageManager
import android.net.Uri
import android.os.Build
import androidx.core.content.ContextCompat
import com.barezen.tnt.model.DiscoveredHost

// 实时 AHP 服务端地址，供队列刷新 Worker 复用
internal const val DEFAULT_SERVER_URL = "wss://tnt.linanwanttodo.dpdns.org:8443/ws"
// 心跳间隔（毫秒）。
private const val PING_INTERVAL_MS = 20_000L
// 首次重连延迟。
private const val INITIAL_RECONNECT_MS = 1_000L
// 最大重连延迟。
private const val MAX_RECONNECT_MS = 30_000L

/** 应用状态中心：封装 Compose 状态、实时 AHP 连接、认证、会话、队列、语音、配对与本地持久化。 */
class TntStore(context: Context) {

    // 基础依赖：应用上下文、偏好存储、持久化器、协程作用域和任务表。
    private val appContext = context.applicationContext
    private val prefs = appContext.getSharedPreferences("tnt_prefs", Context.MODE_PRIVATE)
    private val persistence = LocalPersistence(appContext)
    // 按会话保存的轮次磁盘缓存，离线打开会话时读取。
    private val turnCache = TurnCache(appContext)
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)
    private val jobs = mutableMapOf<String, Job>()
    private var pairingJob: Job? = null
    private var voiceJob: Job? = null
    // 本地自增 ID 与提示条序号。
    private var idCounter = 0L
    private var snackbarSeq = 0L
    // 用户是否在设置中显式选择过语言；未选择时跟随系统 locale。
    private var languageExplicit = prefs.contains("language")

    // 应用当前状态（Compose 可观察）。
    var state by mutableStateOf(loadInitialState())
        private set

    // 实时 AHP 连接是否在线。
    var liveConnected by mutableStateOf(false)
        private set

    // 登录/注册请求是否进行中。
    var authBusy by mutableStateOf(false)
        private set

    // 最近一次认证错误信息。
    var authError by mutableStateOf<String?>(null)
        private set

    // 认证令牌、遥测与账号客户端、服务端 HTTP 地址。
    private var authToken: String? = prefs.getString("auth_token", null)
    val sessionToken: String? get() = authToken
    private val telemetryClient = com.barezen.tnt.protocol.TelemetryClient()
    private var installationId: String = prefs.getString("installation_id", null)
        ?: java.util.UUID.randomUUID().toString().also { prefs.edit().putString("installation_id", it).apply() }
    private val authClient = com.barezen.tnt.protocol.AuthClient()
    // 由 WebSocket 地址推导出的 HTTP 服务端地址。
    private val serverBaseUrl = DEFAULT_SERVER_URL.removeSuffix("/ws")
        .replaceFirst("ws://", "http://")
        .replaceFirst("wss://", "https://")
    // 配对、反馈、版本控制、附件、通知等客户端与任务句柄。
    private val pairingClient = PairingClient(serverBaseUrl)
    // 手机本地 SSH 监控：主机配置仓库（凭证 Keystore 加密）与上一帧网络计数（用于算速率）。
    private val sshRepository = com.barezen.tnt.ssh.SshHostRepository(appContext)
    private val sshNetSamples = mutableMapOf<String, Triple<Long, Long, Long>>()
    private val feedbackClient = com.barezen.tnt.protocol.FeedbackClient(serverBaseUrl)
    private val vcsClient = VcsClient(serverBaseUrl)
    private var reviewJob: Job? = null
    // 搜索页远程请求任务。
    private var searchJob: Job? = null
    private val attachmentUploader = AttachmentUploader(appContext)
    private val notifier = com.barezen.tnt.NotifyManager(appContext) { state.settings.notifications }
    // 附件选择器回调、待定附件目标、语音识别器与设备 ID。
    private var attachmentPicker: ((String) -> Unit)? = null
    private var pendingAttachmentTarget: ComposerTarget? = null
    private var voiceTranscriber: VoiceTranscriber? = null
    private var deviceId: String? = prefs.getString("device_id", null)

    // 当前实时连接使用的服务端地址，用于派生终端等附属端点。
    private var activeServerUrl: String = DEFAULT_SERVER_URL

    /** 终端 WebSocket 端点：由当前服务端地址把 /ws 替换为 /ws/terminal。 */
    val terminalEndpoint: String
        get() {
            val base = activeServerUrl.trimEnd('/')
            return if (base.endsWith("/ws")) base.removeSuffix("/ws") + "/ws/terminal" else "$base/ws/terminal"
        }

    /** 生成带初始窗口尺寸与登录令牌的终端 WebSocket 地址。 */
    fun terminalSocketUrl(cols: Int, rows: Int): String {
        val base = terminalEndpoint
        val sep = if (base.contains('?')) "&" else "?"
        val url = "$base${sep}cols=$cols&rows=$rows"
        val token = authToken?.takeIf { it.isNotBlank() }
        return if (token == null) url else "$url&token=${java.net.URLEncoder.encode(token, "UTF-8")}"
    }

    // 实时连接客户端、心跳/重连任务、重连退避延迟与正在刷新队列的会话集合。
    private var live: AhpLiveClient? = null
    private var pingJob: Job? = null
    private var reconnectJob: Job? = null
    private var reconnectDelayMs = INITIAL_RECONNECT_MS
    private val flushingSessions = mutableSetOf<String>()

    // 初始化：恢复本地快照、建立实时连接并刷新主机列表。
    init {
        scope.launch { runCatching { persistence.load()?.let { snapshot -> state = LocalPersistence.applyTo(state, snapshot) } } }
        runCatching { sshRepository.list() }.getOrNull()?.let { hosts ->
            state = state.copy(
                sshHosts = hosts,
                sshHistory = hosts.associate { it.id to sshRepository.history(it.id) }.filterValues { it.isNotEmpty() },
            )
        }
        connectLive()
        scope.launch { refreshHosts() }
    }

    /** 建立实时 AHP 连接并订阅连接状态与事件流。 */
    fun connectLive(url: String = DEFAULT_SERVER_URL) {
        // 已存在连接时直接返回。
        if (live != null) return
        activeServerUrl = url
        // 取已配对主机记录中的主机公钥；仅在开启“加密通道”且有公钥时启用 Noise XX。
        val hostKey = state.hosts.firstOrNull { it.online }?.hostPublicKey
            ?: state.hosts.firstOrNull()?.hostPublicKey
        val client = AhpLiveClient(url, scope, hostKey, state.settings.encryptedChannel)
        live = client
        reconnectDelayMs = INITIAL_RECONNECT_MS
        // 监听连接状态：在线时启动心跳并同步会话，离线时调度重连。
        scope.launch {
            client.connectionState.collect { ok ->
                liveConnected = ok
                // 同步进程级在线标记，让后台 Worker 在前台已连接时跳过重复补发
                foregroundLiveConnected = ok
                if (ok) {
                    reconnectDelayMs = INITIAL_RECONNECT_MS
                    reconnectJob?.cancel()
                    reconnectJob = null
                    startPingLoop(client)
                    // 连接可用后请求重连回放、刷新远程会话并补发所有排队消息。
                    scope.launch {
                        runCatching {
                            client.reconnectWith()
                            refreshRemoteSessions()
                        }
                        // 重连后刷新当前打开的会话及离线缓存会话，用最新轮次覆盖缓存内容。
                        refreshCachedTurnsOnReconnect()
                        flushAllQueued()
                    }
                } else {
                    stopPingLoop()
                    scheduleReconnect(client)
                }
            }
        }
        // 订阅并分发服务端事件。
        scope.launch {
            client.events.collect { (method, params) ->
                runCatching { handleLiveEvent(method, params) }
            }
        }
        // 发起 WebSocket 连接。
        client.connect()
    }

    /** 启动定时心跳循环，连接断开时自动停止。 */
    private fun startPingLoop(client: AhpLiveClient) {
        pingJob?.cancel()
        pingJob = scope.launch {
            while (liveConnected && live === client) {
                delay(PING_INTERVAL_MS)
                if (!liveConnected || live !== client) break
                runCatching { client.ping() }
            }
        }
    }

    /** 停止心跳循环。 */
    private fun stopPingLoop() {
        pingJob?.cancel()
        pingJob = null
    }

    /** 按指数退避调度一次重连，最大间隔受 MAX_RECONNECT_MS 限制。 */
    private fun scheduleReconnect(client: AhpLiveClient) {
        if (live !== client) return
        if (reconnectJob?.isActive == true) return
        val wait = reconnectDelayMs
        reconnectDelayMs = (reconnectDelayMs * 2).coerceAtMost(MAX_RECONNECT_MS)
        reconnectJob = scope.launch {
            delay(wait)
            if (live === client && !liveConnected) client.connect()
        }
    }

    /** 主动断开实时连接并停止心跳与重连任务。 */
    fun disconnectLive() {
        reconnectJob?.cancel()
        reconnectJob = null
        stopPingLoop()
        live?.disconnect()
        live = null
        liveConnected = false
    }

    /** 从主机拉取会话列表并与本地已有会话合并（保留本地聊天、未读等状态）。 */
    private suspend fun refreshRemoteSessions() {
        val items = live?.listSessions().orEmpty()
        if (items.isEmpty()) return
        val now = now()
        val existing = state.sessions.associateBy { it.id }
        val remote = items.map { s ->
            val incoming = remoteSession(s).copy(createdAt = s.updatedAt.takeIf { it > 0 } ?: now)
            val local = existing[s.id]
            if (local != null && local.chats.isNotEmpty()) {
                incoming.copy(
                    chats = local.chats,
                    activeChatId = local.activeChatId ?: incoming.activeChatId,
                    unread = local.unread,
                    archived = local.archived,
                    commits = local.commits,
                    changes = local.changes,
                )
            } else incoming
        }
        state = state.copy(sessions = remote)
    }

    /** 将远端会话摘要转换为本地 [Session] 模型。 */
    private fun remoteSession(s: RemoteSession): Session = Session(
        id = s.id,
        title = s.title,
        repo = s.repo.ifBlank { "remote" },
        repoOwner = "",
        projectId = state.projects.firstOrNull()?.id,
        status = when (s.status) {
            "running" -> SessionStatus.Running
            "failed" -> SessionStatus.Failed
            "done" -> SessionStatus.Done
            else -> SessionStatus.Idle
        },
        createdAt = s.updatedAt,
        updatedAt = s.updatedAt,
        agentId = s.agent,
        modelId = s.model.ifBlank { null },
        effort = state.draftEffort,
        workingDir = "/workspaces/${s.repo.ifBlank { "remote" }}",
        chats = listOf(Chat(id = s.id, title = s.title)),
        activeChatId = s.id,
        directory = "/workspaces/${s.repo.ifBlank { "remote" }}",
        origin = "remote",
    )

    /** 根据聊天 ID 查找所属会话标题，找不到时回退为 Agent。 */
    private fun chatTitle(chatId: String): String =
        state.sessions.firstOrNull { it.id == chatId || it.chats.any { c -> c.id == chatId } }?.title?.ifBlank { null } ?: "Agent"

    /** 处理单条服务端实时事件，按事件名更新会话、轮次和工具状态。 */
    private fun handleLiveEvent(method: String, params: JsonElement?) {
        val raw = params as? JsonObject ?: return
        // 解包动作信封并按去掉 root/ 前缀的事件名分发。
        val p = unwrapLiveAction(raw)
        val subagentId = p["subagent"]?.let { el ->
            (el as? JsonPrimitive)?.contentOrNull
                ?: (el as? JsonObject)?.get("id")?.jsonPrimitive?.contentOrNull
        }
        if (!subagentId.isNullOrBlank()) {
            if (handleSubagentEvent(method.removePrefix("root/"), p, subagentId)) return
        }
        when (method.removePrefix("root/")) {
            // 子代理声明与状态更新：在所属对话的 subagents 列表中登记。
            "chat/subagent", "chat/subagentUpdate" -> {
                val chatId = chatIdFrom(p) ?: return
                val sub = p["subagent"] as? JsonObject ?: return
                val id = sub["id"]?.jsonPrimitive?.contentOrNull ?: return
                val title = sub["title"]?.jsonPrimitive?.contentOrNull ?: ""
                val description = sub["description"]?.jsonPrimitive?.contentOrNull ?: ""
                val status = sub["status"]?.jsonPrimitive?.contentOrNull ?: "running"
                val turnId = p["turnId"]?.jsonPrimitive?.contentOrNull ?: ""
                mutateSubagent(chatId, id) {
                    it.copy(
                        turnId = it.turnId.ifBlank { turnId },
                        title = title.ifBlank { it.title },
                        description = description.ifBlank { it.description },
                        status = status,
                    )
                }
            }

            // 会话新增/摘要变更：插入或更新会话标题、状态与更新时间。
            "sessionAdded", "sessionSummaryChanged" -> {
                val sObj = (p["session"] as? JsonObject) ?: (p["summary"] as? JsonObject) ?: return
                val parsed = parseRemoteSession(sObj) ?: return
                val incoming = remoteSession(parsed)
                val id = parsed.id
                val existing = state.sessions.firstOrNull { it.id == id }
                state = state.copy(
                    sessions = if (existing == null) listOf(incoming) + state.sessions
                    else state.sessions.map { if (it.id == id) existing.copy(title = incoming.title, status = incoming.status, updatedAt = incoming.updatedAt) else it },
                )
            }

            // 会话移除：从状态中删除对应会话。
            "sessionRemoved" -> {
                val sObj = p["session"] as? JsonObject
                val id = sObj?.let { com.barezen.tnt.protocol.idFromSessionObject(it) }
                    ?: sessionIdFrom(p)
                    ?: return
                state = state.copy(sessions = state.sessions.filterNot { it.id == id })
            }

            // 服务端终端列表变化：更新会话列表中的终端会话条目。
            "terminalsChanged", "state" -> {
                val list = terminalsArray(p) ?: return
                state = state.copy(terminals = parseTerminalSessions(list))
            }

            // 响应片段事件：合并工具调用或追加 Markdown 内容到指定轮次。
            "chat/responsePart" -> {
                val chatId = chatIdFrom(p) ?: return
                val turnId = p["turnId"]?.jsonPrimitive?.contentOrNull ?: return
                val part = p["part"] as? JsonObject ?: return
                val kind = part["kind"]?.jsonPrimitive?.contentOrNull ?: return
                val partId = part["id"]?.jsonPrimitive?.contentOrNull ?: part["toolCall"]?.let { tc ->
                    (tc as? JsonObject)?.get("toolCallId")?.jsonPrimitive?.contentOrNull
                } ?: "$turnId-part"
                if (state.sessions.none { it.id == chatId || it.chats.any { c -> c.id == chatId } }) return
                mutateChatByEvent(chatId, null) { chat ->
                    chat.copy(turns = chat.turns.map { turn ->
                        if (turn.id != turnId) turn else {
                            val parts = turn.parts.toMutableList()
                            val idx = parts.indexOfFirst { it.id == partId }
                            when (kind) {
                                // 工具调用片段：解析工具元信息、映射状态并合并已有调用。
                                "toolCall" -> {
                                    val tc = part["toolCall"] as? JsonObject ?: return@map turn
                                    val toolId = tc["toolCallId"]?.jsonPrimitive?.contentOrNull ?: partId
                                    val toolName = tc["toolName"]?.jsonPrimitive?.contentOrNull ?: "tool"
                                    val displayName = tc["displayName"]?.jsonPrimitive?.contentOrNull ?: toolName
                                    val invocation = tc["invocationMessage"]?.jsonPrimitive?.contentOrNull ?: displayName
                                    val statusText = tc["status"]?.jsonPrimitive?.contentOrNull
                                    val toolStatus = when {
                                        statusText?.contains("complete", true) == true -> ToolStatus.Completed
                                        statusText?.contains("cancel", true) == true -> ToolStatus.Cancelled
                                        statusText?.contains("auth", true) == true -> ToolStatus.AuthRequired
                                        statusText?.contains("pending", true) == true || statusText?.contains("confirm", true) == true -> ToolStatus.PendingConfirmation
                                        else -> ToolStatus.Running
                                    }
                                    val call = ToolCall(
                                        id = toolId,
                                        toolName = toolName,
                                        displayName = displayName,
                                        invocationMessage = invocation,
                                        status = toolStatus,
                                        success = boolOf(tc["success"]),
                                        pastTenseMessage = tc["pastTenseMessage"]?.jsonPrimitive?.contentOrNull,
                                    )
                                    val existing = if (idx >= 0) parts[idx] as? ResponsePart.Tool else null
                                    val merged = existing?.toolCall?.copy(
                                        displayName = call.displayName,
                                        invocationMessage = call.invocationMessage.ifBlank { existing.toolCall.invocationMessage },
                                        status = if (toolStatus == ToolStatus.Running && existing.toolCall.status != ToolStatus.Running) existing.toolCall.status else toolStatus,
                                        success = call.success ?: existing.toolCall.success,
                                        pastTenseMessage = call.pastTenseMessage ?: existing.toolCall.pastTenseMessage,
                                    ) ?: call
                                    val responsePart = ResponsePart.Tool(partId, merged)
                                    if (idx >= 0) parts[idx] = responsePart else parts.add(responsePart)
                                }
                                // Markdown/推理片段：追加内容到已有片段或新建片段。
                                "markdown", "reasoning" -> {
                                    val content = part["content"]?.jsonPrimitive?.contentOrNull ?: ""
                                    val responsePart = ResponsePart.Markdown(partId, content)
                                    if (idx >= 0) {
                                        val existing = parts[idx] as? ResponsePart.Markdown
                                        parts[idx] = responsePart.copy(content = (existing?.content ?: "") + content)
                                    } else {
                                        parts.add(responsePart)
                                    }
                                }
                                else -> {}
                            }
                            turn.copy(parts = parts)
                        }
                    })
                }
            }

            // 轮次开始：创建流式轮次并把会话标记为运行中。
            "chat/turnStarted" -> {
                val chatId = chatIdFrom(p) ?: return
                val turnId = p["turnId"]?.jsonPrimitive?.contentOrNull ?: return
                val text = (p["message"] as? JsonObject)?.get("text")?.jsonPrimitive?.contentOrNull
                    ?: p["message"]?.jsonPrimitive?.contentOrNull
                val startedAt = parseTimestampMillis(p["startedAt"]) ?: now()
                if (state.sessions.none { it.id == chatId }) return
                updateChat(chatId, null) { chat ->
                    if (chat.turns.any { it.id == turnId }) chat
                    else chat.copy(turns = chat.turns + Turn(id = turnId, userMessage = text, startedAt = startedAt, state = TurnState.Streaming))
                }
                updateSession(chatId) { it.copy(status = SessionStatus.Running, updatedAt = now(), unread = false) }
            }

            // 文本增量：向对应的 Markdown 片段追加内容。
            "chat/delta" -> {
                val chatId = chatIdFrom(p) ?: return
                val turnId = p["turnId"]?.jsonPrimitive?.contentOrNull ?: return
                val partId = p["partId"]?.jsonPrimitive?.contentOrNull ?: turnId
                val content = p["content"]?.jsonPrimitive?.contentOrNull ?: return
                if (state.sessions.none { it.id == chatId }) return
                updateChat(chatId, null) { chat ->
                    chat.copy(turns = chat.turns.map { turn ->
                        if (turn.id != turnId) turn else {
                            val parts = turn.parts.toMutableList()
                            val idx = parts.indexOfFirst { it.id == partId }
                            if (idx >= 0) {
                                val existingText = (parts[idx] as? ResponsePart.Markdown)?.content ?: ""
                                parts[idx] = ResponsePart.Markdown(partId, existingText + content)
                            } else {
                                parts.add(ResponsePart.Markdown(partId, content))
                            }
                            turn.copy(parts = parts)
                        }
                    })
                }
            }

            // 工具调用开始：向轮次追加一个运行中的工具调用片段。
            "chat/toolCallStart" -> {
                val chatId = chatIdFrom(p) ?: return
                val turnId = p["turnId"]?.jsonPrimitive?.contentOrNull ?: return
                val toolId = p["toolCallId"]?.jsonPrimitive?.contentOrNull ?: return
                val toolName = p["toolName"]?.jsonPrimitive?.contentOrNull ?: "tool"
                val displayName = p["displayName"]?.jsonPrimitive?.contentOrNull ?: toolName
                val partId = "$toolId-part"
                if (state.sessions.none { it.id == chatId }) return
                updateChat(chatId, null) { chat ->
                    chat.copy(turns = chat.turns.map { turn ->
                        if (turn.id != turnId) turn else turn.copy(
                            parts = turn.parts + ResponsePart.Tool(
                                partId,
                                ToolCall(
                                    id = toolId,
                                    toolName = toolName,
                                    displayName = displayName,
                                    invocationMessage = displayName,
                                    status = ToolStatus.Running,
                                ),
                            ),
                        )
                    })
                }
            }

            // 工具调用完成：写入结果、成功状态与输出内容。
            "chat/toolCallComplete" -> {
                val chatId = chatIdFrom(p) ?: return
                val turnId = p["turnId"]?.jsonPrimitive?.contentOrNull ?: return
                val toolId = p["toolCallId"]?.jsonPrimitive?.contentOrNull ?: return
                val result = p["result"] as? JsonObject
                val contentText = (result?.get("content") as? JsonArray)?.mapNotNull { el ->
                    when (el) {
                        is JsonObject -> el["text"]?.jsonPrimitive?.contentOrNull
                            ?: el["content"]?.jsonPrimitive?.contentOrNull
                        else -> el.jsonPrimitive.contentOrNull
                    }
                }?.filter { it.isNotBlank() }?.joinToString("\n")
                val title = result?.get("title")?.jsonPrimitive?.contentOrNull
                    ?: result?.get("pastTenseMessage")?.jsonPrimitive?.contentOrNull
                val output = result?.get("output")?.jsonPrimitive?.contentOrNull
                    ?: contentText
                    ?: result?.get("structuredContent")?.toString()
                val success = boolOf(result?.get("success")) ?: true
                val statusText = p["status"]?.jsonPrimitive?.contentOrNull
                updateChat(chatId, null) { chat ->
                    chat.copy(turns = chat.turns.map { turn ->
                        if (turn.id != turnId) turn else turn.copy(
                            parts = turn.parts.map { part ->
                                if (part is ResponsePart.Tool && part.toolCall.id == toolId) {
                                    part.copy(
                                        toolCall = part.toolCall.copy(
                                            status = if (statusText?.contains("cancel", true) == true) ToolStatus.Cancelled else ToolStatus.Completed,
                                            success = success,
                                            pastTenseMessage = title,
                                            result = output,
                                            content = listOf(ToolContent(kind = "text", text = output)),
                                        ),
                                    )
                                } else part
                            },
                        )
                    })
                }
            }

            // 轮次完成：计算耗时、标记完成、更新会话并发出完成通知。
            "chat/turnComplete" -> {
                val chatId = chatIdFrom(p) ?: return
                val turnId = p["turnId"]?.jsonPrimitive?.contentOrNull ?: return
                val rawDuration = parseTimestampMillis(p["duration"])
                updateChat(chatId, null) { chat ->
                    chat.copy(turns = chat.turns.map { turn ->
                        if (turn.id != turnId) turn
                        else {
                            val duration = when {
                                rawDuration == null -> now() - turn.startedAt
                                rawDuration >= turn.startedAt && rawDuration > 1_000_000_000_000L -> rawDuration - turn.startedAt
                                else -> rawDuration
                            }
                            turn.copy(state = TurnState.Completed, durationMs = duration.coerceAtLeast(0))
                        }
                    })
                }
                updateSession(chatId) { it.copy(status = SessionStatus.Idle, updatedAt = now()) }
                notifier.notify(com.barezen.tnt.NotifyManager.Kind.AGENT_FINISHED, chatTitle(chatId), "The agent finished its turn.", sessionIdForChat(chatId))
            }

            // 轮次取消：把流式轮次标记为已取消并恢复会话空闲。
            "chat/turnCancelled" -> {
                val chatId = chatIdFrom(p) ?: return
                val reason = (p["reasonMessage"] as? JsonObject)?.get("text")?.jsonPrimitive?.contentOrNull
                    ?: p["reasonMessage"]?.jsonPrimitive?.contentOrNull
                updateChat(chatId, null) { chat ->
                    chat.copy(turns = chat.turns.map {
                        if (it.state == TurnState.Streaming) it.copy(state = TurnState.Cancelled) else it
                    })
                }
                updateSession(chatId) { it.copy(status = SessionStatus.Idle) }
            }

            // 聊天错误：写入错误提示、标记轮次/会话失败并发出通知。
            "chat/error" -> {
                val chatId = chatIdFrom(p) ?: return
                val turnId = p["turnId"]?.jsonPrimitive?.contentOrNull
                val part = p["part"] as? JsonObject
                val message = part?.get("message")?.jsonPrimitive?.contentOrNull
                    ?: part?.get("text")?.jsonPrimitive?.contentOrNull
                    ?: p["message"]?.jsonPrimitive?.contentOrNull
                    ?: "The agent failed to continue."
                val duration = longOf(p["duration"])
                mutateChatByEvent(chatId, null) { chat ->
                    val targetId = turnId ?: chat.activeTurn?.id
                    chat.copy(
                        pendingInput = null,
                        turns = chat.turns.map { turn ->
                            if (turn.id != targetId) turn
                            else turn.copy(
                                state = TurnState.Error,
                                durationMs = duration ?: (now() - turn.startedAt).coerceAtLeast(0),
                                parts = turn.parts + ResponsePart.Notice("err-${turn.id}", message),
                            )
                        },
                    )
                }
                sessionIdForChat(chatId)?.let { sid ->
                    updateSession(sid) { it.copy(status = SessionStatus.Failed, updatedAt = now()) }
                }
                notifier.notify(com.barezen.tnt.NotifyManager.Kind.AGENT_FAILED, chatTitle(chatId), message, sessionIdForChat(chatId))
            }

            // 用量事件：累加令牌用量与轮次数。
            "chat/usage" -> {
                val chatId = chatIdFrom(p) ?: return
                val usage = p["usage"] as? JsonObject ?: return
                val sid = sessionIdForChat(chatId) ?: return
                updateSession(sid) { session ->
                    val prev = session.usage
                    session.copy(
                        usage = TokenUsage(
                            inputTokens = maxOf(prev?.inputTokens ?: 0L, longOf(usage["inputTokens"]) ?: 0L),
                            outputTokens = maxOf(prev?.outputTokens ?: 0L, longOf(usage["outputTokens"]) ?: 0L),
                            cacheReadTokens = maxOf(prev?.cacheReadTokens ?: 0L, longOf(usage["cacheReadTokens"]) ?: 0L),
                            model = usage["model"]?.jsonPrimitive?.contentOrNull ?: prev?.model,
                            turns = (prev?.turns ?: 0) + 1,
                        ),
                    )
                }
            }

            // 输入请求事件：插入询问片段、设置待处理输入、更新会话状态并通知。
            "chat/inputRequested" -> {
                val chatId = chatIdFrom(p) ?: return
                val requestObj = p["request"] as? JsonObject ?: return
                val request = parseChatInputRequest(requestObj)
                val sid = sessionIdForChat(chatId)
                mutateChatByEvent(chatId, sid) { chat ->
                    val askId = "ask-${request.id}"
                    val parts = if (chat.turns.lastOrNull()?.parts?.any { it.id == askId } == true) {
                        chat.turns.last().parts
                    } else {
                        chat.turns.lastOrNull()?.parts.orEmpty() + ResponsePart.Ask(askId, request)
                    }
                    chat.copy(
                        pendingInput = request,
                        turns = if (chat.turns.isEmpty()) chat.turns else chat.turns.dropLast(1) + chat.turns.last().copy(parts = parts),
                    )
                }
                sid?.let { updateSession(it) { s -> s.copy(status = SessionStatus.WaitingForInput, updatedAt = now(), unread = false) } }
                notifier.notify(com.barezen.tnt.NotifyManager.Kind.INPUT_REQUIRED, request.title.ifBlank { "Input required" }, request.message.ifBlank { "The agent is waiting for your input." }, sid)
            }

            // 输入完成：把对应询问片段标记为已解析并保存回答。
            "chat/inputCompleted" -> {
                val chatId = chatIdFrom(p) ?: return
                val requestId = p["requestId"]?.jsonPrimitive?.contentOrNull
                val answers = parseAnswers(p["answers"] as? JsonObject)
                val outcome = p["response"]?.jsonPrimitive?.contentOrNull
                mutateChatByEvent(chatId, null) { chat ->
                    val pending = chat.pendingInput
                    val matches = pending != null && (requestId == null || pending.id == requestId)
                    chat.copy(
                        pendingInput = if (matches) null else pending,
                        turns = chat.turns.map { turn ->
                            turn.copy(
                                parts = turn.parts.map { part ->
                                    if (part is ResponsePart.Ask && (requestId == null || part.request.id == requestId)) {
                                        part.copy(
                                            request = part.request.copy(
                                                resolved = true,
                                                answers = answers.ifEmpty { part.request.answers },
                                                resolvedOutcome = outcome ?: "accepted",
                                            ),
                                        )
                                    } else part
                                },
                            )
                        },
                    )
                }
                sessionIdForChat(chatId)?.let { sid ->
                    updateSession(sid) { it.copy(status = SessionStatus.Running, updatedAt = now()) }
                }
            }

            // 工具需要认证：记录认证要求、标记待审批并通知用户。
            "chat/toolCallAuthRequired" -> {
                val chatId = chatIdFrom(p) ?: return
                val toolId = p["toolCallId"]?.jsonPrimitive?.contentOrNull ?: return
                val authObj = p["auth"] as? JsonObject
                val auth = AuthRequirement(
                    kind = authObj?.get("kind")?.jsonPrimitive?.contentOrNull ?: "mcp",
                    serverName = authObj?.get("serverName")?.jsonPrimitive?.contentOrNull
                        ?: authObj?.get("name")?.jsonPrimitive?.contentOrNull
                        ?: authObj?.get("serverLabel")?.jsonPrimitive?.contentOrNull
                        ?: "MCP Server",
                    toolName = authObj?.get("toolName")?.jsonPrimitive?.contentOrNull,
                )
                mutateChatByEvent(chatId, null) { chat ->
                    chat.copy(turns = chat.turns.map { turn ->
                        turn.copy(parts = turn.parts.map { part ->
                            if (part is ResponsePart.Tool && part.toolCall.id == toolId) {
                                part.copy(toolCall = part.toolCall.copy(status = ToolStatus.AuthRequired, auth = auth))
                            } else part
                        })
                    })
                }
                sessionIdForChat(chatId)?.let { sid ->
                    updateSession(sid) { it.copy(status = SessionStatus.NeedsApproval, updatedAt = now()) }
                }
                notifier.notify(com.barezen.tnt.NotifyManager.Kind.APPROVAL_NEEDED, "Approval needed", "${auth.serverName} needs authorization", sessionIdForChat(chatId))
            }

            // 认证已解决：恢复工具调用状态并清除认证信息。
            "chat/toolCallAuthResolved" -> {
                val chatId = chatIdFrom(p) ?: return
                val toolId = p["toolCallId"]?.jsonPrimitive?.contentOrNull ?: return
                mutateChatByEvent(chatId, null) { chat ->
                    chat.copy(turns = chat.turns.map { turn ->
                        turn.copy(parts = turn.parts.map { part ->
                            if (part is ResponsePart.Tool && part.toolCall.id == toolId) {
                                part.copy(toolCall = part.toolCall.copy(status = ToolStatus.Running, auth = null))
                            } else part
                        })
                    })
                }
                sessionIdForChat(chatId)?.let { sid ->
                    updateSession(sid) { it.copy(status = SessionStatus.Running, updatedAt = now()) }
                }
            }

            // 会话级输入需求：解析请求、挂到对应聊天并更新会话状态。
            "session/inputNeededSet" -> {
                val sessionId = sessionIdFrom(p) ?: return
                val reqObj = p["request"] as? JsonObject ?: return
                val request = parseSessionInputRequest(reqObj) ?: return
                val chatTarget = reqObj["chat"]?.jsonPrimitive?.contentOrNull ?: sessionId
                val fallbackSid = state.sessions.firstOrNull { it.id == sessionId }?.id
                mutateChatByEvent(chatTarget, fallbackSid) { chat ->
                    val askId = "ask-${request.id}"
                    val turns = if (chat.turns.isEmpty()) chat.turns else {
                        val last = chat.turns.last()
                        if (last.parts.any { it.id == askId }) chat.turns
                        else chat.turns.dropLast(1) + last.copy(parts = last.parts + ResponsePart.Ask(askId, request))
                    }
                    chat.copy(pendingInput = request, turns = turns)
                }
                updateSession(sessionId) { session ->
                    val isApproval = request.kind == InputKind.ToolConfirmation
                    session.copy(
                        status = if (isApproval) SessionStatus.NeedsApproval else SessionStatus.WaitingForInput,
                        updatedAt = now(),
                        unread = false,
                        chats = session.chats.map { chat ->
                            if (chat.id == chatTarget && chat.pendingInput?.id != request.id) {
                                chat.copy(pendingInput = request)
                            } else chat
                        },
                    )
                }
                // 若有工具调用 ID，同步更新对应工具调用的等待状态。
                if (request.toolCallId != null) {
                    val toolStatus = if (reqObj["kind"]?.jsonPrimitive?.contentOrNull?.contains("auth", true) == true) {
                        ToolStatus.AuthRequired
                    } else ToolStatus.PendingConfirmation
                    mutateChatByEvent(chatTarget, sessionId) { chat ->
                        chat.copy(turns = chat.turns.map { turn ->
                            turn.copy(parts = turn.parts.map { part ->
                                if (part is ResponsePart.Tool && part.toolCall.id == request.toolCallId) {
                                    part.copy(toolCall = part.toolCall.copy(status = toolStatus))
                                } else part
                            })
                        })
                    }
                }
            }

            // 输入需求移除：清除待处理输入并把询问片段标记为已解析。
            "session/inputNeededRemoved" -> {
                val sessionId = sessionIdFrom(p)
                val requestId = p["id"]?.jsonPrimitive?.contentOrNull
                    ?: (p["request"] as? JsonObject)?.get("id")?.jsonPrimitive?.contentOrNull
                if (requestId == null && sessionId == null) return
                state = state.copy(
                    sessions = state.sessions.map { session ->
                        if (sessionId != null && session.id != sessionId && session.chats.none { it.pendingInput?.id == requestId }) {
                            session
                        } else {
                            session.copy(
                                chats = session.chats.map { chat ->
                                    val pending = chat.pendingInput
                                    if (pending != null && (requestId == null || pending.id == requestId)) {
                                        chat.copy(
                                            pendingInput = null,
                                            turns = chat.turns.map { turn ->
                                                turn.copy(parts = turn.parts.map { part ->
                                                    if (part is ResponsePart.Ask && (requestId == null || part.request.id == requestId)) {
                                                        part.copy(request = part.request.copy(resolved = true, resolvedOutcome = "accepted"))
                                                    } else part
                                                })
                                            },
                                        )
                                    } else chat
                                },
                            )
                        }
                    },
                )
                sessionId?.let { sid ->
                    state.sessions.firstOrNull { it.id == sid }?.let { session ->
                        if (session.pendingInputCount() == 0 && session.isRunning) {
                            updateSession(sid) { it.copy(status = SessionStatus.Running) }
                        }
                    }
                }
            }

            // 会话标题变更：更新会话标题与时间戳。
            "session/titleChanged" -> {
                val sessionId = sessionIdFrom(p) ?: return
                val title = p["title"]?.jsonPrimitive?.contentOrNull ?: return
                updateSession(sessionId) { session ->
                    session.copy(
                        title = title,
                        updatedAt = now(),
                        chats = if (session.chats.size == 1) session.chats.map { it.copy(title = title) } else session.chats,
                    )
                }
            }

            // 终端事件：服务端 /ws/terminal 广播的 terminal/* 生命周期事件。
            "terminal/claimed" -> {
                val id = p["terminalId"]?.jsonPrimitive?.contentOrNull ?: return
                if (state.terminals.none { it.id == id }) {
                    state = state.copy(terminals = state.terminals + TerminalSession(id = id, title = id))
                }
            }

            // 终端标题变化：更新会话列表中的终端标题。
            "terminal/titleChanged" -> {
                val id = p["terminalId"]?.jsonPrimitive?.contentOrNull ?: return
                val title = p["title"]?.jsonPrimitive?.contentOrNull ?: return
                state = state.copy(terminals = state.terminals.map { if (it.id == id) it.copy(title = title) else it })
            }

            // 终端退出或清空：从终端列表中移除该终端。
            "terminal/exited", "terminal/cleared" -> {
                val id = p["terminalId"]?.jsonPrimitive?.contentOrNull
                    ?: p["channel"]?.jsonPrimitive?.contentOrNull?.substringAfterLast(":/")?.substringAfterLast("/")
                    ?: return
                state = state.copy(terminals = state.terminals.filterNot { it.id == id })
            }

            // 终端输出/输入/尺寸事件：由终端页面自身的 /ws/terminal 连接处理，这里只确认收到。
            "terminal/data", "terminal/input", "terminal/resized", "terminal/cwdChanged",
            "terminal/commandDetectionAvailable", "terminal/commandExecuted", "terminal/commandFinished" -> Unit

            // 会话归档状态变更。
            "session/isArchivedChanged" -> {
                val sessionId = sessionIdFrom(p) ?: return
                val archived = boolOf(p["isArchived"]) ?: return
                updateSession(sessionId) { it.copy(archived = archived, updatedAt = now()) }
            }

            // 会话已读状态变更：更新未读标记。
            "session/isReadChanged" -> {
                val sessionId = sessionIdFrom(p) ?: return
                val read = boolOf(p["isRead"]) ?: return
                updateSession(sessionId) { it.copy(unread = !read) }
            }

            // 会话就绪：无需额外处理，聊天列表已由 sessionAdded 建立。
            "session/ready" -> Unit

            // ACP 会话配置项更新：实时刷新会话模式、模型与开关选项。
            "session/configChanged" -> {
                val sessionId = sessionIdFrom(p)
                val raw = p["configOptions"] as? kotlinx.serialization.json.JsonArray ?: return
                val options = raw.mapNotNull { el ->
                    val obj = el as? kotlinx.serialization.json.JsonObject ?: return@mapNotNull null
                    val id = obj["id"]?.jsonPrimitive?.contentOrNull ?: return@mapNotNull null
                    val name = obj["name"]?.jsonPrimitive?.contentOrNull ?: id
                    val type = obj["type"]?.jsonPrimitive?.contentOrNull ?: "select"
                    val current = obj["currentValue"]?.jsonPrimitive?.contentOrNull.orEmpty()
                    // 兼容扁平选项 {value,name} 与分组选项 {group,name,options:[...]}。
                    val rawOptions = (obj["options"] as? kotlinx.serialization.json.JsonArray).orEmpty()
                    val flatOptions = rawOptions.flatMap { v ->
                        val vo = v as? kotlinx.serialization.json.JsonObject ?: return@flatMap emptyList<kotlinx.serialization.json.JsonObject>()
                        if (vo["options"] is kotlinx.serialization.json.JsonArray) {
                            (vo["options"] as kotlinx.serialization.json.JsonArray).filterIsInstance<kotlinx.serialization.json.JsonObject>()
                        } else listOf(vo)
                    }
                    val values = flatOptions.mapNotNull { vo ->
                        val vid = vo["value"]?.jsonPrimitive?.contentOrNull
                            ?: vo["id"]?.jsonPrimitive?.contentOrNull
                            ?: return@mapNotNull null
                        com.barezen.tnt.model.SessionConfigValue(
                            id = vid,
                            name = vo["name"]?.jsonPrimitive?.contentOrNull ?: vid,
                            description = vo["description"]?.jsonPrimitive?.contentOrNull,
                        )
                    }
                    com.barezen.tnt.model.SessionConfigOption(
                        id = id,
                        name = name,
                        type = type,
                        currentValue = current,
                        options = values,
                        description = obj["description"]?.jsonPrimitive?.contentOrNull,
                    )
                }
                if (sessionId != null && options.isNotEmpty()) {
                    updateSession(sessionId) { it.copy(configOptions = options) }
                }
            }

            // 聊天新增（会话内多聊天场景）：忽略，等待 sessionSummaryChanged 同步摘要。
            "session/chatAdded", "session/metaChanged", "session/changesetsChanged" -> Unit

            // 推理增量：按 partId 追加或创建推理片段。
            "chat/reasoning" -> {
                val chatId = chatIdFrom(p) ?: return
                val turnId = p["turnId"]?.jsonPrimitive?.contentOrNull ?: return
                val partId = p["partId"]?.jsonPrimitive?.contentOrNull ?: "$turnId-reasoning"
                val content = p["content"]?.jsonPrimitive?.contentOrNull ?: return
                if (state.sessions.none { it.id == chatId }) return
                updateChat(chatId, null) { chat ->
                    chat.copy(turns = chat.turns.map { turn ->
                        if (turn.id != turnId) turn else {
                            val parts = turn.parts.toMutableList()
                            val idx = parts.indexOfFirst { it.id == partId }
                            if (idx >= 0) {
                                val existing = (parts[idx] as? ResponsePart.Reasoning)?.content ?: ""
                                parts[idx] = ResponsePart.Reasoning(partId, existing + content, complete = false)
                            } else {
                                parts.add(ResponsePart.Reasoning(partId, content, complete = false))
                            }
                            turn.copy(parts = parts)
                        }
                    })
                }
            }

            // 工具审批完成：按 approved 更新工具调用状态。
            "chat/toolCallConfirmed" -> {
                val chatId = chatIdFrom(p) ?: return
                val toolId = p["toolCallId"]?.jsonPrimitive?.contentOrNull ?: return
                val approved = boolOf(p["approved"]) ?: true
                mutateChatByEvent(chatId, null) { chat ->
                    chat.copy(turns = chat.turns.map { turn ->
                        turn.copy(parts = turn.parts.map { part ->
                            if (part is ResponsePart.Tool && part.toolCall.id == toolId) {
                                part.copy(
                                    toolCall = part.toolCall.copy(
                                        status = if (approved) ToolStatus.Running else ToolStatus.Denied,
                                    ),
                                )
                            } else part
                        })
                    })
                }
            }

            // 回合回退：移除被回退的助手回合及之后的轮次。
            "chat/turnRewound" -> {
                val chatId = chatIdFrom(p) ?: return
                val turnId = p["turnId"]?.jsonPrimitive?.contentOrNull
                updateChat(chatId, null) { chat ->
                    val idx = chat.turns.indexOfFirst { it.id == turnId }
                    if (idx < 0) chat.copy(turns = chat.turns.dropLast(1)) else chat.copy(turns = chat.turns.take(idx))
                }
            }

            // 回合被截断：把进行中的轮次标记为完成。
            "chat/truncated" -> {
                val chatId = chatIdFrom(p) ?: return
                updateChat(chatId, null) { chat ->
                    chat.copy(turns = chat.turns.map { turn ->
                        if (turn.state == TurnState.Streaming) turn.copy(state = TurnState.Completed) else turn
                    })
                }
            }
        }
    }

    /** 从事件负载中取出终端列表数组，兼容根状态快照嵌套结构。 */
    private fun terminalsArray(p: JsonObject): JsonArray? =
        p["terminals"] as? JsonArray
            ?: ((p["state"] as? JsonObject)?.get("terminals") as? JsonArray)
            ?: ((p["snapshot"] as? JsonObject)?.get("terminals") as? JsonArray)

    /** 将服务端终端条目解析为终端会话（兼容对象与纯字符串 ID）。 */
    private fun parseTerminalSessions(items: JsonArray): List<TerminalSession> =
        items.mapNotNull { el ->
            when (el) {
                is JsonObject -> {
                    val resource = el["resource"]?.jsonPrimitive?.contentOrNull.orEmpty()
                    val id = el["id"]?.jsonPrimitive?.contentOrNull
                        ?: el["terminalId"]?.jsonPrimitive?.contentOrNull
                        ?: resource.substringAfterLast(":/").substringBefore("/").ifBlank { null }
                        ?: return@mapNotNull null
                    TerminalSession(
                        id = id,
                        title = el["title"]?.jsonPrimitive?.contentOrNull.orEmpty(),
                        resource = resource,
                    )
                }
                else -> (el as? kotlinx.serialization.json.JsonPrimitive)?.contentOrNull?.trim()?.takeIf { it.isNotBlank() }?.let { TerminalSession(id = it) }
            }
        }

    /** 解包动作信封：将 action 内字段与顶层字段合并为扁平对象。 */
    private fun unwrapLiveAction(raw: JsonObject): JsonObject {
        val action = raw["action"] as? JsonObject
        if (action == null || raw["type"] != null) return raw
        val merged = LinkedHashMap<String, JsonElement>()
        raw.forEach { (k, v) -> if (k != "action") merged[k] = v }
        action.forEach { (k, v) -> if (k !in merged) merged[k] = v }
        return JsonObject(merged)
    }

    /** 从事件负载中提取聊天 ID（兼容多种字段与通道名）。 */
    private fun chatIdFrom(p: JsonObject): String? {
        for (key in listOf("chat", "chatUuid", "chatId")) {
            val direct = p[key]
            if (direct is JsonObject) {
                com.barezen.tnt.protocol.idFromSessionObject(direct)?.let { return it }
                direct["resource"]?.jsonPrimitive?.contentOrNull?.let { resourceUuid(it) }?.let { return it }
            }
            direct?.jsonPrimitive?.contentOrNull?.let { resourceUuid(it) }?.let { return it }
        }
        val channel = p["channel"]?.jsonPrimitive?.contentOrNull ?: return null
        if (!channel.contains("chat")) return null
        return resourceUuid(channel)
    }

    /** 从事件负载中提取会话 ID（兼容多种字段与通道名）。 */
    private fun sessionIdFrom(p: JsonObject): String? {
        for (key in listOf("session", "sessionUuid", "sessionId")) {
            val direct = p[key]
            if (direct is JsonObject) {
                com.barezen.tnt.protocol.idFromSessionObject(direct)?.let { return it }
            }
            direct?.jsonPrimitive?.contentOrNull?.let { resourceUuid(it) }?.let { return it }
        }
        val channel = p["channel"]?.jsonPrimitive?.contentOrNull ?: return null
        if (!channel.contains("session")) return null
        return resourceUuid(channel)
    }

    /** 根据聊天 ID 查找所属会话 ID。 */
    private fun sessionIdForChat(chatId: String): String? =
        state.sessions.firstOrNull { it.id == chatId || it.chats.any { chat -> chat.id == chatId } }?.id

    /** 在事件处理中按聊天 ID（或回退会话 ID）定位并修改对应聊天。 */
    private fun mutateChatByEvent(chatId: String?, fallbackSessionId: String?, block: (Chat) -> Chat) {
        val cid = chatId ?: return
        val holder = state.sessions.firstOrNull { it.chats.any { chat -> chat.id == cid } }
            ?: state.sessions.firstOrNull { it.id == cid }
            ?: fallbackSessionId?.let { sid -> state.sessions.firstOrNull { it.id == sid } }
            ?: return
        val targetId = holder.chats.firstOrNull { it.id == cid }?.id
            ?: holder.activeChatId
            ?: holder.chats.firstOrNull()?.id
            ?: return
        if (holder.chats.none { it.id == targetId }) return
        updateChat(holder.id, targetId, block)
    }

    /** 安全解析 JSON 元素为长整数。 */
    private fun longOf(el: JsonElement?): Long? =
        el?.jsonPrimitive?.let { it.contentOrNull?.toLongOrNull() ?: it.contentOrNull?.toDoubleOrNull()?.toLong() }

    /** 安全解析 JSON 元素为布尔值。 */
    private fun boolOf(el: JsonElement?): Boolean? {
        val raw = el?.jsonPrimitive?.contentOrNull ?: return null
        return when (raw.lowercase()) {
            "true" -> true
            "false" -> false
            else -> null
        }
    }

    /** 把输入回答 JSON 解析为问题 ID 到文本的映射。 */
    private fun parseAnswers(obj: JsonObject?): Map<String, String> {
        obj ?: return emptyMap()
        val out = LinkedHashMap<String, String>()
        obj.forEach { (questionId, value) ->
            val answer = value as? JsonObject
            val text = answer?.get("value")?.let { v ->
                when (v) {
                    is JsonObject -> v["value"]?.jsonPrimitive?.contentOrNull
                    else -> v.jsonPrimitive.contentOrNull
                }
            } ?: answer?.get("freeformValues")?.let { arr ->
                (arr as? JsonArray)?.mapNotNull { it.jsonPrimitive.contentOrNull }?.joinToString(", ")
            }
            if (!text.isNullOrBlank()) out[questionId] = text
        }
        return out
    }

    /** 把聊天输入请求 JSON 解析为 [InputRequest]。 */
    private fun parseChatInputRequest(o: JsonObject): InputRequest {
        val id = o["id"]?.jsonPrimitive?.contentOrNull ?: newId("input")
        val message = o["message"]?.jsonPrimitive?.contentOrNull?.takeIf { it.isNotBlank() } ?: "Input requested"
        val questions = (o["questions"] as? JsonArray).orEmpty().mapNotNull { el ->
            val q = el as? JsonObject ?: return@mapNotNull null
            val qid = q["id"]?.jsonPrimitive?.contentOrNull ?: return@mapNotNull null
            val kind = q["kind"]?.jsonPrimitive?.contentOrNull ?: "text"
            // 选项既可能是对象，也可能是纯字符串。
            val optionItems = (q["options"] as? JsonArray).orEmpty().mapNotNull { opt ->
                when (opt) {
                    is JsonObject -> {
                        val oid = opt["id"]?.jsonPrimitive?.contentOrNull
                            ?: opt["label"]?.jsonPrimitive?.contentOrNull ?: return@mapNotNull null
                        InputQuestionOption(
                            id = oid,
                            label = opt["label"]?.jsonPrimitive?.contentOrNull ?: oid,
                            description = opt["description"]?.jsonPrimitive?.contentOrNull,
                            recommended = boolOf(opt["recommended"]) ?: false,
                        )
                    }
                    else -> opt.jsonPrimitive.contentOrNull?.let { InputQuestionOption(id = it, label = it) }
                }
            }
            InputQuestion(
                id = qid,
                message = q["message"]?.jsonPrimitive?.contentOrNull ?: q["title"]?.jsonPrimitive?.contentOrNull ?: qid,
                title = q["title"]?.jsonPrimitive?.contentOrNull,
                kind = kind,
                options = optionItems.map { it.label },
                optionItems = optionItems,
                required = boolOf(q["required"]) ?: false,
                multiple = kind.contains("multi", ignoreCase = true),
                allowFreeformInput = boolOf(q["allowFreeformInput"]) ?: false,
                defaultValue = q["defaultValue"]?.let { d -> if (d is JsonNull) null else d.jsonPrimitive.contentOrNull },
                min = (q["min"] as? JsonPrimitive)?.contentOrNull?.toDoubleOrNull(),
                max = (q["max"] as? JsonPrimitive)?.contentOrNull?.toDoubleOrNull(),
            )
        }
        return InputRequest(
            id = id,
            kind = InputKind.ChatInput,
            title = message,
            message = message,
            questions = questions,
        )
    }

    /** 把会话输入需求 JSON 解析为输入请求，兼容嵌套请求与工具确认两种结构。 */
    private fun parseSessionInputRequest(o: JsonObject): InputRequest? {
        val id = o["id"]?.jsonPrimitive?.contentOrNull ?: return null
        val kind = o["kind"]?.jsonPrimitive?.contentOrNull.orEmpty()
        val nested = o["request"] as? JsonObject
        if (nested != null) {
            val parsed = parseChatInputRequest(nested)
            return parsed.copy(id = id, title = parsed.title.ifBlank { "Input requested" })
        }
        val toolCall = o["toolCall"] as? JsonObject ?: return null
        val toolCallId = toolCall["toolCallId"]?.jsonPrimitive?.contentOrNull
            ?: o["toolCallId"]?.jsonPrimitive?.contentOrNull
        val options = (toolCall["options"] as? JsonArray).orEmpty().mapNotNull { el ->
            val opt = el as? JsonObject ?: return@mapNotNull null
            val oid = opt["id"]?.jsonPrimitive?.contentOrNull ?: return@mapNotNull null
            ConfirmationOption(
                id = oid,
                label = opt["label"]?.jsonPrimitive?.contentOrNull ?: oid,
                kind = opt["kind"]?.jsonPrimitive?.contentOrNull ?: "allow",
            )
        }
        val title = toolCall["confirmationTitle"]?.jsonPrimitive?.contentOrNull
            ?: toolCall["displayName"]?.jsonPrimitive?.contentOrNull
            ?: toolCall["toolName"]?.jsonPrimitive?.contentOrNull
            ?: if (kind.contains("auth", true)) "Authentication required" else "Confirm tool call"
        val isAuth = kind.contains("auth", true) || toolCall["auth"] != null
        // 解析 可编辑与工具入参字段，用于审批卡片展示与编辑。
        val editable = boolOf(toolCall["editable"]) ?: false
        val toolInput = toolCall["toolInput"]?.let { el -> if (el is JsonNull) null else el.toString() }
        val edits = (toolCall["edits"] as? JsonArray).orEmpty().mapNotNull { el ->
            when (el) {
                is JsonObject -> el["path"]?.jsonPrimitive?.contentOrNull
                    ?: el["file"]?.jsonPrimitive?.contentOrNull
                    ?: el["fileId"]?.jsonPrimitive?.contentOrNull
                else -> el.jsonPrimitive.contentOrNull
            }
        }
        return InputRequest(
            id = id,
            kind = InputKind.ToolConfirmation,
            title = title,
            toolInput = toolInput,
            editable = editable,
            edits = edits,
            message = toolCall["intention"]?.jsonPrimitive?.contentOrNull
                ?: toolCall["invocationMessage"]?.jsonPrimitive?.contentOrNull
                ?: "",
            toolCallId = toolCallId,
            options = options.ifEmpty {
                if (isAuth) listOf(ConfirmationOption("authenticate", "Authenticate", "allow"))
                else listOf(
                    ConfirmationOption("allow", "Allow", "allow"),
                    ConfirmationOption("deny", "Deny", "deny"),
                )
            },
        )
    }

    /** 本地确认输入请求：清理待处理输入、更新询问与工具状态并恢复会话运行。 */
    private fun resolvePendingLocally(sessionId: String, chatId: String, req: InputRequest, resolved: InputRequest, denied: Boolean) {
        updateChat(sessionId, chatId) { c ->
            c.copy(
                pendingInput = null,
                turns = c.turns.map { t ->
                    t.copy(parts = t.parts.map { p ->
                        when (p) {
                            is ResponsePart.Ask -> if (p.request.id == req.id) p.copy(request = resolved) else p
                            is ResponsePart.Tool -> if (req.toolCallId != null && p.toolCall.id == req.toolCallId) {
                                p.copy(
                                    toolCall = p.toolCall.copy(
                                        status = if (denied) ToolStatus.Denied else ToolStatus.Completed,
                                        confirmed = !denied,
                                        success = !denied,
                                        result = if (denied) "Denied" else "Approved",
                                        pastTenseMessage = if (denied) "Denied" else "Applied",
                                    ),
                                )
                            } else p
                            else -> p
                        }
                    })
                },
            )
        }
        updateSession(sessionId) { it.copy(status = SessionStatus.Running, updatedAt = now()) }
    }

    /** 统计会话中尚未解决的待处理输入数量。 */
    private fun Session.pendingInputCount(): Int = chats.count { it.pendingInput != null && !it.pendingInput.resolved }

    /** 将拉取到的远程轮次快照解析并替换本地聊天记录，成功合并时返回 true。 */
    private fun absorbRemoteTurns(sessionId: String, snapshot: JsonObject): Boolean {
        val arr = snapshot["turns"] as? kotlinx.serialization.json.JsonArray ?: return false
        val turns = mutableListOf<Turn>()
        var pendingUser: Turn? = null
        // 逐条解析远程轮次：消息、附件、时间戳与响应片段。
        for (el in arr) {
            val o = el as? JsonObject ?: continue
            val id = o["id"]?.jsonPrimitive?.contentOrNull ?: continue
            val messageObj = o["message"] as? JsonObject
            // 解析轮次中携带的附件描述（兼容顶层与 message 内部两种位置）。
            val turnAttachments = parseWireAttachments(o["attachments"])
                .ifEmpty { parseWireAttachments(messageObj?.get("attachments")) }
            val role = o["role"]?.jsonPrimitive?.contentOrNull
                ?: messageObj?.get("origin")?.let { origin ->
                    ((origin as? JsonObject)?.get("kind") ?: origin).jsonPrimitive.contentOrNull
                }
                ?: "assistant"
            val text = o["text"]?.jsonPrimitive?.contentOrNull
                ?: messageObj?.get("text")?.jsonPrimitive?.contentOrNull
                ?: ""
            val ts = parseTimestampMillis(o["createdAt"])
                ?: parseTimestampMillis(o["startedAt"])
                ?: now()
            val responseParts = (o["responseParts"] as? JsonArray).orEmpty()
            // 解析响应片段：Markdown、推理、文件附件与工具调用。
            val parsedParts = responseParts.mapNotNull { partEl ->
                val part = partEl as? JsonObject ?: return@mapNotNull null
                val kind = part["kind"]?.jsonPrimitive?.contentOrNull ?: return@mapNotNull null
                when (kind) {
                    "markdown" -> ResponsePart.Markdown(
                        part["id"]?.jsonPrimitive?.contentOrNull ?: id,
                        part["content"]?.jsonPrimitive?.contentOrNull ?: "",
                    )
                    "reasoning" -> ResponsePart.Markdown(
                        part["id"]?.jsonPrimitive?.contentOrNull ?: id,
                        part["content"]?.jsonPrimitive?.contentOrNull ?: "",
                    )
                    // 解析服务端下发的附件/文件响应部件。
                    "attachment", "files" -> {
                        val files = parseWireAttachments(part["files"])
                            .ifEmpty { parseWireAttachments(part["attachments"]) }
                        files.takeIf { it.isNotEmpty() }?.let { list ->
                            ResponsePart.Files(part["id"]?.jsonPrimitive?.contentOrNull ?: "$id-files", list)
                        }
                    }
                    "toolCall" -> {
                        val tc = part["toolCall"] as? JsonObject ?: return@mapNotNull null
                        val toolId = tc["toolCallId"]?.jsonPrimitive?.contentOrNull ?: return@mapNotNull null
                        val toolName = tc["toolName"]?.jsonPrimitive?.contentOrNull ?: "tool"
                        val statusText = tc["status"]?.jsonPrimitive?.contentOrNull
                        val toolStatus = when {
                            statusText?.contains("complete", true) == true -> ToolStatus.Completed
                            statusText?.contains("cancel", true) == true -> ToolStatus.Cancelled
                            statusText?.contains("auth", true) == true -> ToolStatus.AuthRequired
                            statusText?.contains("pending", true) == true -> ToolStatus.PendingConfirmation
                            else -> ToolStatus.Running
                        }
                        ResponsePart.Tool(
                            "$toolId-part",
                            ToolCall(
                                id = toolId,
                                toolName = toolName,
                                displayName = tc["displayName"]?.jsonPrimitive?.contentOrNull ?: toolName,
                                invocationMessage = tc["invocationMessage"]?.jsonPrimitive?.contentOrNull ?: toolName,
                                status = toolStatus,
                                success = boolOf(tc["success"]),
                                pastTenseMessage = tc["pastTenseMessage"]?.jsonPrimitive?.contentOrNull,
                            ),
                        )
                    }
                    else -> null
                }
            }
            val toolParts = parsedParts.filterIsInstance<ResponsePart.Tool>()
            val markdownParts = parsedParts.filterNot { it is ResponsePart.Tool }
            val textParts = markdownParts.ifEmpty {
                if (text.isNotBlank()) listOf(ResponsePart.Markdown(id, text)) else emptyList()
            }
            // 把用户消息暂存，与后续助手响应合并为同一轮次。
            if (role == "user") {
                pendingUser?.let { turns.add(it) }
                // 保留用户发送的附件描述供气泡展示与点击下载。
                pendingUser = Turn(id = id, userMessage = text, userAttachments = turnAttachments, startedAt = ts, state = TurnState.Completed)
            } else {
                val target = pendingUser
                // 助手轮次附件以文件部件形式展示。
                val receivedParts = if (turnAttachments.isNotEmpty()) {
                    listOf(ResponsePart.Files("$id-files", turnAttachments))
                } else {
                    emptyList()
                }
                if (target != null) {
                    pendingUser = target.copy(parts = target.parts + textParts + toolParts + receivedParts)
                } else {
                    turns.add(
                        Turn(
                            id = id,
                            userMessage = null,
                            startedAt = ts,
                            state = TurnState.Completed,
                            parts = textParts + toolParts + receivedParts,
                        ),
                    )
                }
            }
        }
        pendingUser?.let { turns.add(it) }
        if (turns.isEmpty()) return false
        if (state.sessions.none { it.id == sessionId }) return false
        updateChat(sessionId, null) { chat -> chat.copy(turns = turns) }
        return true
    }

    /** 在实时连接模式下创建远程任务：清空草稿、请求创建会话、订阅并发送首条消息。 */
    private fun createRemoteTask(
        prompt: String,
        projectId: String,
        attachments: List<Attachment>,
        target: ComposerTarget? = null,
    ) {
        val text = prompt.trim().ifEmpty { attachments.joinToString(" ") { it.name } }
        // 仅先清空草稿；附件保留到编码完成后再移除，以便输入区显示上传进度。
        state = state.copy(
            homeDraft = "",
            projectDrafts = state.projectDrafts - projectId,
            sheet = null,
        )
        scope.launch {
            val client = live ?: return@launch
            val id = runCatching { client.createSession(text.ifEmpty { null }) }.getOrNull()
            if (id == null) {
                showSnackbar("Server unavailable")
                return@launch
            }
            runCatching { refreshRemoteSessions() }
            state = state.copy(routes = state.routes + Route.Chat(id))
            runCatching { client.subscribeChat(id) }
            val encoded = encodeAttachments(attachments, target)
            if (target != null) {
                clearAttachments(target)
            } else {
                state = state.copy(
                    homeAttachments = emptyList(),
                    projectAttachments = state.projectAttachments - projectId,
                )
            }
            if (text.isNotEmpty() || encoded.isNotEmpty()) runCatching { client.sendMessage(id, text, encoded) }
        }
    }

    /** 逐个编码附件为发送格式并同步上传进度；失败时记录错误并提示，超限错误会标记到输入区。 */
    private suspend fun encodeAttachments(
        attachments: List<Attachment>,
        target: ComposerTarget? = null,
    ): List<OutgoingAttachment> {
        val result = mutableListOf<OutgoingAttachment>()
        for (attachment in attachments) {
            // 先标记 0% 进度，让输入区立即进入上传中状态。
            state = state.copy(attachmentProgress = state.attachmentProgress + (attachment.id to 0f))
            var lastPercent = -1
            val onProgress: (Float) -> Unit = { value ->
                val clamped = value.coerceIn(0f, 1f)
                val percent = (clamped * 100).toInt()
                // 每 5% 或完成时更新一次，减少无意义的状态刷新。
                if (percent >= lastPercent + 5 || clamped >= 1f) {
                    lastPercent = percent
                    scope.launch {
                        state = state.copy(attachmentProgress = state.attachmentProgress + (attachment.id to clamped))
                    }
                }
            }
            runCatching { attachmentUploader.encode(attachment, onProgress) }
                .onSuccess { result += it }
                .onFailure { error ->
                    val message = error.message ?: "Attachment failed"
                    val tooLarge = (error as? AttachmentException)?.tooLarge == true
                    state = state.copy(lastAttachmentError = message)
                    if (target != null) {
                        state = state.copy(attachmentError = AttachmentError(target, message, tooLarge))
                    } else {
                        showSnackbar(message)
                    }
                }
            state = state.copy(attachmentProgress = state.attachmentProgress - attachment.id)
        }
        return result
    }

    /** 读取已安装应用的版本名，供设置页和反馈上报使用。 */
    private fun appVersionName(): String = runCatching {
        appContext.packageManager.getPackageInfo(appContext.packageName, 0).versionName
    }.getOrNull().orEmpty().ifBlank { AppSettings().appVersion }

    /** 从 SharedPreferences 读取设置与草稿，组合出应用初始状态。 */
    private fun loadInitialState(): TntState {
        val now = System.currentTimeMillis()
        val settings = AppSettings(
            // 默认值与应用的默认设置保持一致
            appearance = runCatching { Appearance.valueOf(prefs.getString("appearance", "Dark") ?: "Dark") }.getOrDefault(Appearance.Dark),
            notifications = NotificationPreferences(
                approvalNeeded = prefs.getBoolean("notif_approval", true),
                inputRequired = prefs.getBoolean("notif_input", true),
                agentFinished = prefs.getBoolean("notif_finished", true),
                agentFailed = prefs.getBoolean("notif_failed", true),
            ),
            followUpQueue = prefs.getBoolean("follow_up_queue", true),
            collapseWorkWhenFinished = prefs.getBoolean("collapse_work", true),
            softWrap = prefs.getBoolean("soft_wrap", true),
            showLineNumbers = prefs.getBoolean("line_numbers", true),
            webLinksInBrowser = prefs.getBoolean("web_links_browser", false),
            language = prefs.getString("language", null)?.takeIf { it.isNotBlank() } ?: systemLanguageCode(),
            shakeForFeedback = prefs.getBoolean("shake_feedback", false),
            environment = prefs.getString("environment", "Production") ?: "Production",
            signedInAs = prefs.getString("signed_in_as", "Darth Weirdo") ?: "Darth Weirdo",
            email = prefs.getString("email", "darth.weirdo@example.com") ?: "darth.weirdo@example.com",
            appVersion = appVersionName(),
            policyAccepted = prefs.getBoolean("policy_accepted", false),
            telemetryEnabled = prefs.getBoolean("telemetry_enabled", true),
            encryptedChannel = prefs.getBoolean("encrypted_channel", true),
            terminalFontSize = prefs.getInt("terminal_font_size", 14).coerceIn(10, 24),
            openTerminalExternally = prefs.getBoolean("open_terminal_externally", false),
        )
        val agentId = prefs.getString("draft_agent", "claude-code") ?: "claude-code"
        val modelId = prefs.getString("draft_model", "claude-opus-5-5") ?: "claude-opus-5-5"
        val effort = prefs.getString("draft_effort", "High") ?: "High"
        val storedHosts = loadPairedHosts()
        return TntState(
            loggedIn = prefs.getBoolean("logged_in", false),
            balances = loadBalanceAccounts(),
            settings = settings,
            agents = DemoData.agents,
            projects = DemoData.projects,
            sessions = DemoData.seedSessions(now),
            discoveredHosts = DemoData.discoveredHosts,
            hosts = storedHosts.ifEmpty { DemoData.pairedHosts },
            selectedHostId = prefs.getString("selected_host_id", null)?.takeIf { it.isNotBlank() },
            draftAgentId = agentId,
            draftModelId = modelId,
            draftEffort = effort,
            draftMode = prefs.getString("draft_mode", "") ?: "",
            draftUltracode = prefs.getBoolean("draft_ultracode", false),
            notificationPermissionGranted = Build.VERSION.SDK_INT < Build.VERSION_CODES.TIRAMISU || ContextCompat.checkSelfPermission(appContext, Manifest.permission.POST_NOTIFICATIONS) == PackageManager.PERMISSION_GRANTED,
        )
    }

    /** 把登录态、设置和草稿写入 SharedPreferences，并触发节流快照保存。 */
    private fun persist() {
        val s = state
        val editor = prefs.edit()
            .putBoolean("logged_in", s.loggedIn)
            .putString("signed_in_as", s.settings.signedInAs)
            .putString("email", s.settings.email)
            .putString("appearance", s.settings.appearance.name)
            .putBoolean("notif_approval", s.settings.notifications.approvalNeeded)
            .putBoolean("notif_input", s.settings.notifications.inputRequired)
            .putBoolean("notif_finished", s.settings.notifications.agentFinished)
            .putBoolean("notif_failed", s.settings.notifications.agentFailed)
            .putBoolean("follow_up_queue", s.settings.followUpQueue)
            .putBoolean("collapse_work", s.settings.collapseWorkWhenFinished)
            .putBoolean("soft_wrap", s.settings.softWrap)
            .putBoolean("line_numbers", s.settings.showLineNumbers)
            .putBoolean("web_links_browser", s.settings.webLinksInBrowser)
            .putBoolean("shake_feedback", s.settings.shakeForFeedback)
            .putBoolean("telemetry_enabled", s.settings.telemetryEnabled)
            .putBoolean("encrypted_channel", s.settings.encryptedChannel)
            .putInt("terminal_font_size", s.settings.terminalFontSize)
            .putBoolean("open_terminal_externally", s.settings.openTerminalExternally)
            .putString("environment", s.settings.environment)
            .putBoolean("policy_accepted", s.settings.policyAccepted)
            .putString("draft_agent", s.draftAgentId)
            .putString("draft_model", s.draftModelId)
            .putString("draft_effort", s.draftEffort)
            .putString("draft_mode", s.draftMode)
            .putBoolean("draft_ultracode", s.draftUltracode)
        // 未显式选择语言时不写入偏好，保持跟随系统 locale。
        if (languageExplicit) editor.putString("language", s.settings.language)
        editor.apply()
        runCatching { persistence.saveThrottled(LocalPersistence.snapshotOf(s)) }
    }

    /** 生成带前缀的本地唯一 ID。 */
    private fun newId(prefix: String): String = "${prefix}-${++idCounter}-${System.currentTimeMillis() % 100000}"

    /** 返回当前毫秒时间戳。 */
    private fun now(): Long = System.currentTimeMillis()

    /** 取会话中当前活动的聊天，找不到时回退到第一个聊天。 */
    private fun activeChat(session: Session): Chat? =
        session.chats.firstOrNull { it.id == session.activeChatId } ?: session.chats.firstOrNull()

    /** 不可变更新指定会话。 */
    private fun updateSession(id: String, block: (Session) -> Session) {
        state = state.copy(sessions = state.sessions.map { if (it.id == id) block(it) else it })
    }

    /** 不可变更新指定会话下的聊天（未指定聊天 ID 时取活动聊天）。 */
    private fun updateChat(sessionId: String, chatId: String?, block: (Chat) -> Chat) {
        updateSession(sessionId) { s ->
            val cid = chatId ?: s.activeChatId
            s.copy(chats = s.chats.map { if (it.id == cid) block(it) else it })
        }
    }

    /** 不可变更新指定聊天下的轮次。 */
    private fun updateTurn(sessionId: String, chatId: String?, turnId: String, block: (Turn) -> Turn) {
        updateChat(sessionId, chatId) { c ->
            c.copy(turns = c.turns.map { if (it.id == turnId) block(it) else it })
        }
    }

    /** 向指定轮次追加一个响应片段。 */
    private fun addPart(sessionId: String, chatId: String, turnId: String, part: ResponsePart) {
        updateTurn(sessionId, chatId, turnId) { it.copy(parts = it.parts + part) }
    }

    /** 不可变更新指定响应片段。 */
    private fun updatePart(sessionId: String, chatId: String, turnId: String, partId: String, block: (ResponsePart) -> ResponsePart) {
        updateTurn(sessionId, chatId, turnId) { t ->
            t.copy(parts = t.parts.map { if (it.id == partId) block(it) else it })
        }
    }

    // ---------------------------------------------------------------------
    // 导航
    // ---------------------------------------------------------------------

    /** 将新路由压入导航栈，并关闭弹层与搜索。 */
    fun navigate(route: Route) {
        state = state.copy(routes = state.routes + route, sheet = null, searchActive = false)
    }

    /** 返回根路由并关闭弹层与搜索。 */
    fun goHome() {
        state = state.copy(routes = listOf(Route.Home), sheet = null, searchActive = false)
    }

    /** 处理返回操作：依次关闭对话框、取消语音、关闭/回退弹层、弹出路由、切回云端标签。 */
    fun back(): Boolean {
        val s = state
        if (s.dialog != null) {
            state = s.copy(dialog = null)
            return true
        }
        if (s.voice.recording || s.voice.transcribing) {
            cancelVoice()
            return true
        }
        val sheet = s.sheet
        if (sheet != null) {
            if (sheet is TntSheet.Configure && sheet.page != ConfigurePage.Main) {
                state = s.copy(sheet = sheet.copy(page = ConfigurePage.Main))
            } else {
                closeSheet()
            }
            return true
        }
        if (s.routes.size > 1) {
            state = s.copy(routes = s.routes.dropLast(1))
            return true
        }
        if (s.tab == TntTab.Remote) {
            state = s.copy(tab = TntTab.Review)
            return true
        }
        return false
    }

    /** 切换主标签；切到审查标签时刷新 PR 与工作区状态。 */
    fun setTab(tab: TntTab) {
        state = state.copy(tab = tab, searchActive = false, selectedRepoCard = null)
        if (tab == TntTab.Review) refreshReview()
    }

    /** 异步刷新 PR 列表与工作区状态，并记录加载/错误状态。 */
    fun refreshReview() {
        if (reviewJob?.isActive == true) return
        state = state.copy(reviewLoading = true, reviewError = null)
        reviewJob = scope.launch {
            val prs = runCatching { vcsClient.pullRequests() }
            val status = runCatching { vcsClient.status() }
            state = state.copy(
                reviewPrs = prs.getOrElse { state.reviewPrs },
                vcsStatus = status.getOrElse { state.vcsStatus },
                reviewLoading = false,
                reviewLoaded = true,
                reviewError = if (prs.isFailure && status.isFailure) prs.exceptionOrNull()?.message ?: "Cannot reach server" else null,
            )
        }
    }

    // ---------------------------------------------------------------------
    // 认证与引导
    // ---------------------------------------------------------------------

    /** 执行登录或注册：成功后保存令牌、更新用户信息、持久化并上报遥测。 */
    fun logIn(email: String = "", password: String = "", register: Boolean = false) {
        if (authBusy) return
        authBusy = true
        authError = null
        scope.launch {
            val result = runCatching {
                if (register) authClient.register(email.trim(), password, email.trim().substringBefore('@'))
                else authClient.login(email.trim(), password)
            }
            authBusy = false
            result.onSuccess { session ->
                authToken = session.token
                prefs.edit().putString("auth_token", session.token).apply()
                state = state.copy(
                    loggedIn = true,
                    routes = listOf(Route.Home),
                    tab = TntTab.Review,
                    settings = state.settings.copy(
                        email = session.email.ifBlank { email.trim() },
                        signedInAs = session.name.ifBlank { email.trim() },
                        policyAccepted = true,
                    ),
                    sheet = null,
                    dialog = null,
                )
                persist()
                reportTelemetry()
            }.onFailure { authError = it.message ?: "Sign in failed" }
        }
    }

    /** 按智能体与模型汇总会话数量并上报遥测（仅用量计数）。 */
    private fun reportTelemetry() {
        if (!state.settings.telemetryEnabled) return
        val entries = state.sessions
            .groupBy { it.agentId to (it.modelId ?: "default") }
            .map { (key, list) ->
                com.barezen.tnt.protocol.TelemetryClient.Entry(
                    agentId = key.first,
                    modelId = key.second,
                    requests = list.size,
                    tokensIn = 0L,
                    tokensOut = 0L,
                )
            }
        val version = runCatching {
            appContext.packageManager.getPackageInfo(appContext.packageName, 0).versionName ?: "0"
        }.getOrDefault("0")
        scope.launch {
            runCatching {
                telemetryClient.report(installationId, version, "android", entries)
            }
        }
    }

    /** 旧版本地登录：直接标记已登录并持久化。 */
    private fun legacyLogIn() {
        state = state.copy(
            loggedIn = true,
            routes = listOf(Route.Home),
            tab = TntTab.Review,
            settings = state.settings.copy(policyAccepted = true),
            sheet = null,
            dialog = null,
        )
        persist()
    }

    /** 退出登录：清空登录状态、弹层、搜索与主页草稿并持久化。 */
    fun logOut() {
        state = state.copy(
            loggedIn = false,
            routes = listOf(Route.Home),
            tab = TntTab.Review,
            sheet = null,
            dialog = null,
            searchActive = false,
            searchQuery = "",
            searchResults = emptyList(),
            searchLoading = false,
            searchFromServer = false,
            homeDraft = "",
            homeAttachments = emptyList(),
        )
        persist()
    }

    // ---------------------------------------------------------------------
    // 弹层 / 对话框 / 提示条
    // ---------------------------------------------------------------------

    /** 打开底部弹层。 */
    fun openSheet(sheet: TntSheet) {
        state = state.copy(sheet = sheet)
    }

    /** 关闭底部弹层；配对弹层关闭时取消配对任务。 */
    fun closeSheet() {
        val sheet = state.sheet
        if (sheet is TntSheet.Pairing) cancelPairingInternal()
        state = state.copy(sheet = null)
    }

    /** 打开对话框。 */
    fun openDialog(dialog: TntDialog) {
        state = state.copy(dialog = dialog)
    }

    /** 关闭对话框。 */
    fun closeDialog() {
        state = state.copy(dialog = null)
    }

    /** 显示底部提示条，3.8 秒后自动消失（新提示会覆盖旧提示）。 */
    fun showSnackbar(text: String, actionLabel: String? = null, onAction: (() -> Unit)? = null) {
        val id = ++snackbarSeq
        state = state.copy(snackbar = SnackbarMessage(id, text, actionLabel, onAction))
        scope.launch {
            delay(3800)
            if (state.snackbar?.id == id) {
                state = state.copy(snackbar = null)
            }
        }
    }

    /** 立即关闭当前提示条。 */
    fun dismissSnackbar() {
        state = state.copy(snackbar = null)
    }

    // ---------------------------------------------------------------------
    // 设置
    // ---------------------------------------------------------------------

    /** 设置外观模式并持久化。 */
    fun setAppearance(appearance: Appearance) {
        state = state.copy(settings = state.settings.copy(appearance = appearance))
        persist()
    }

    /** 通过变换函数更新应用设置并持久化。 */
    fun updateSettings(transform: (AppSettings) -> AppSettings) {
        state = state.copy(settings = transform(state.settings))
        persist()
    }

    /** 显式切换界面语言并持久化，覆盖系统 locale 默认值。 */
    fun setLanguage(language: String) {
        languageExplicit = true
        state = state.copy(settings = state.settings.copy(language = language))
        persist()
    }

    /** 切换加密通道开关并重建实时连接，使新设置立即生效。 */
    fun setEncryptedChannel(enabled: Boolean) {
        state = state.copy(settings = state.settings.copy(encryptedChannel = enabled))
        persist()
        disconnectLive()
        connectLive()
    }

    /** 按字段名切换对应的通知偏好并持久化。 */
    fun toggleNotification(field: String) {
        val n = state.settings.notifications
        val updated = when (field) {
            "approval" -> n.copy(approvalNeeded = !n.approvalNeeded)
            "input" -> n.copy(inputRequired = !n.inputRequired)
            "finished" -> n.copy(agentFinished = !n.agentFinished)
            "failed" -> n.copy(agentFailed = !n.agentFailed)
            else -> n
        }
        state = state.copy(settings = state.settings.copy(notifications = updated))
        persist()
    }

    /** 记录通知权限授予状态。 */
    fun setNotificationPermission(granted: Boolean) {
        state = state.copy(notificationPermissionGranted = granted)
    }

    /** 请求通知权限：未授予时递增请求序号以触发系统权限弹窗。 */
    fun requestNotificationPermission() {
        val granted = notifier.hasPermission()
        state = state.copy(
            notificationPermissionGranted = granted,
            notificationPermissionRequestSeq = if (granted) state.notificationPermissionRequestSeq else state.notificationPermissionRequestSeq + 1,
        )
    }

    /** 处理通知权限申请结果。 */
    fun onNotificationPermissionResult(granted: Boolean) {
        state = state.copy(notificationPermissionGranted = granted)
    }

    /** 切换服务环境并关闭弹层、持久化设置。 */
    fun setEnvironment(environment: String) {
        state = state.copy(settings = state.settings.copy(environment = environment), sheet = null)
        persist()
    }

    // ---------------------------------------------------------------------
    // 列表选项 / 搜索
    // ---------------------------------------------------------------------

    /** 通过变换函数更新任务列表选项。 */
    fun updateListOptions(transform: (ListOptions) -> ListOptions) {
        state = state.copy(listOptions = transform(state.listOptions))
    }

    /** 重置列表选项为默认值并关闭对话框。 */
    fun resetListOptions() {
        state = state.copy(listOptions = ListOptions(), dialog = null)
    }

    /** 切换指定会话状态的可见性过滤。 */
    fun toggleStatusFilter(status: SessionStatus) {
        val current = state.listOptions.visibleStatuses
        val next = if (status in current) current - status else current + status
        state = state.copy(listOptions = state.listOptions.copy(visibleStatuses = next))
    }

    /** 打开内联搜索并清空关键字与搜索结果。 */
    fun openSearch() {
        searchJob?.cancel()
        state = state.copy(
            searchActive = true,
            searchQuery = "",
            searchResults = emptyList(),
            searchLoading = false,
            searchFromServer = false,
        )
    }

    /** 关闭内联搜索并清空关键字与搜索结果。 */
    fun closeSearch() {
        searchJob?.cancel()
        state = state.copy(
            searchActive = false,
            searchQuery = "",
            searchResults = emptyList(),
            searchLoading = false,
            searchFromServer = false,
        )
    }

    /** 选择主页输入框关联的项目并关闭弹层。 */
    fun selectProject(name: String?) {
        state = state.copy(selectedRepoCard = name, sheet = null)
    }

    /** 折叠或展开指定仓库的工作分组。 */
    fun toggleRepoCollapsed(repo: String) {
        val next = if (repo in state.collapsedRepos) state.collapsedRepos - repo else state.collapsedRepos + repo
        state = state.copy(collapsedRepos = next)
    }

    /** 在指定仓库中新建线程：回到云端首页并选中对应项目。 */
    fun newThreadInRepo(repo: String) {
        // 优先使用项目 ID，确保后续创建任务时能匹配到项目。
        val project = state.projects.firstOrNull { it.id == repo || it.name == repo }
        state = state.copy(
            tab = TntTab.Review,
            routes = listOf(Route.Home),
            selectedRepoCard = project?.id ?: repo,
            searchActive = false,
            searchQuery = "",
            sheet = null,
        )
    }

    /** 更新搜索关键字：先用本地会话过滤，登录后再由远程搜索覆盖。 */
    fun updateSearchQuery(q: String) {
        searchJob?.cancel()
        state = state.copy(
            searchQuery = q,
            searchResults = localSearchSessions(q),
            searchLoading = false,
            searchFromServer = false,
        )
    }

    /** 调用服务端搜索接口；未登录或请求失败时回退到本地过滤。 */
    fun searchRemote(query: String) {
        val q = query.trim()
        searchJob?.cancel()
        // 未登录、无令牌或空关键字时直接使用本地过滤结果。
        if (q.isEmpty() || !state.loggedIn || authToken.isNullOrBlank()) {
            state = state.copy(
                searchResults = localSearchSessions(q),
                searchLoading = false,
                searchFromServer = false,
            )
            return
        }
        state = state.copy(searchLoading = true, searchFromServer = false)
        searchJob = scope.launch {
            val result = runCatching { SearchClient(serverBaseUrl, authToken).search(q) }
            // 关键字已变化或任务已取消时丢弃过期响应。
            if (!isActive || state.searchQuery.trim() != q) return@launch
            result.onSuccess { hits ->
                // 已存在的本地会话保留完整字段，只更新搜索结果返回的信息。
                val local = state.sessions.associateBy { it.id }
                val sessions = hits.map { hit ->
                    val existing = local[hit.id]
                    existing?.copy(updatedAt = if (hit.updatedAt > 0L) hit.updatedAt else existing.updatedAt)
                        ?: sessionFromSearch(hit)
                }.sortedByDescending { it.updatedAt }
                state = state.copy(
                    searchResults = sessions,
                    searchLoading = false,
                    searchFromServer = true,
                )
            }.onFailure {
                // 网络不可达或接口异常时回退本地过滤结果。
                state = state.copy(
                    searchResults = localSearchSessions(q),
                    searchLoading = false,
                    searchFromServer = false,
                )
            }
        }
    }

    /** 本地过滤会话列表：按标题或仓库名匹配并倒序排列。 */
    private fun localSearchSessions(query: String): List<Session> {
        val q = query.trim().lowercase()
        if (q.isEmpty()) return emptyList()
        return state.sessions.filter {
            it.title.lowercase().contains(q) ||
                it.displayRepo.lowercase().contains(q) ||
                it.repo.lowercase().contains(q)
        }.sortedByDescending { it.updatedAt }
    }

    /** 将服务端搜索结果转换为本地 [Session] 模型。 */
    private fun sessionFromSearch(hit: SearchResult): Session {
        val repo = hit.repo.ifBlank { "remote" }
        val title = hit.title.ifBlank { "Task" }
        return Session(
            id = hit.id,
            title = title,
            repo = repo,
            repoOwner = hit.repoOwner,
            projectId = state.projects.firstOrNull()?.id,
            status = hit.status,
            archived = hit.archived,
            createdAt = hit.updatedAt,
            updatedAt = hit.updatedAt,
            agentId = hit.agentId.ifBlank { "claude-code" },
            modelId = hit.modelId?.takeIf { it.isNotBlank() },
            effort = state.draftEffort,
            workingDir = "/workspaces/$repo",
            chats = listOf(Chat(id = hit.id, title = title)),
            activeChatId = hit.id,
            directory = "/workspaces/$repo",
            origin = "search",
        )
    }

    /** 打开内嵌终端页：连接终端 WebSocket 端点。 */
    fun openTerminal(terminal: TerminalSession) {
        navigate(Route.Terminal(terminal.id, terminal.title))
    }

    /** 从 '+' 菜单新建一个终端会话：加入终端列表并打开终端页面。 */
    /** 从本地偏好读取余额来源：每行 provider|apiKey。 */
    private fun loadBalanceAccounts(): List<com.barezen.tnt.model.BalanceAccount> {
        val raw = prefs.getString("balance_accounts", "") ?: ""
        if (raw.isBlank()) return emptyList()
        return raw.split("\n").mapNotNull { line ->
            val parts = line.split("|", limit = 2)
            if (parts.size != 2 || parts[1].isBlank()) null
            else com.barezen.tnt.model.BalanceAccount(id = parts[0], provider = parts[0], apiKey = parts[1])
        }
    }

    private fun saveBalanceAccounts(list: List<com.barezen.tnt.model.BalanceAccount>) {
        prefs.edit().putString("balance_accounts", list.joinToString("\n") { "${it.provider}|${it.apiKey}" }).apply()
    }

    /** 新增或更新某个厂商的 API Key。 */
    fun addBalance(provider: String, apiKey: String) {
        val trimmed = apiKey.trim()
        if (trimmed.isEmpty()) return
        val rest = state.balances.filterNot { it.provider == provider }
        val list = rest + com.barezen.tnt.model.BalanceAccount(id = provider, provider = provider, apiKey = trimmed)
        saveBalanceAccounts(list)
        state = state.copy(balances = list)
        refreshBalances()
    }

    /** 删除某个厂商的 API Key 与查询结果。 */
    fun removeBalance(provider: String) {
        val list = state.balances.filterNot { it.provider == provider }
        saveBalanceAccounts(list)
        state = state.copy(balances = list, balanceResults = state.balanceResults - provider)
    }

    /** 逐个查询余额并更新结果；查询失败时展示失败原因。 */
    fun refreshBalances() {
        val accounts = state.balances
        if (accounts.isEmpty()) return
        scope.launch {
            val results = state.balanceResults.toMutableMap()
            accounts.forEach { account ->
                results[account.provider] = "查询中…"
                state = state.copy(balanceResults = results.toMap())
                val text = runCatching { com.barezen.tnt.protocol.BalanceClient().fetch(account.provider, account.apiKey) }
                    .getOrElse { "查询失败：${it.message ?: "未知错误"}" }
                results[account.provider] = text
            }
            state = state.copy(balanceResults = results.toMap())
        }
    }

    fun openNewTerminal() {
        val existingIds = state.terminals.map { it.id }.toSet()
        var seq = state.terminals.size + 1
        while ("local-$seq" in existingIds) seq++
        val terminal = TerminalSession(id = "local-$seq", title = "Terminal $seq")
        state = state.copy(terminals = state.terminals + terminal)
        navigate(Route.Terminal(terminal.id, terminal.title))
    }

    /** 打开项目详情页。 */
    fun openProject(projectId: String) {
        navigate(Route.Project(projectId))
    }

    /** 打开会话聊天页：在线时订阅并拉取远程轮次，同时标记已读。 */
    fun openSession(sessionId: String) {
        // 服务端搜索结果尚未进入本地列表时，先补入会话以便聊天页正常展示。
        if (state.sessions.none { it.id == sessionId }) {
            state.searchResults.firstOrNull { it.id == sessionId }?.let { hit ->
                state = state.copy(sessions = listOf(hit) + state.sessions)
            }
        }
        scope.launch {
            if (liveConnected) {
                val client = live
                val snap = if (client != null) {
                    runCatching { client.subscribeChat(sessionId) }
                    runCatching { client.fetchTurns(sessionId) }.getOrNull()
                } else {
                    null
                }
                if (snap != null) {
                    // 在线拉取成功：吸收远程轮次并写入磁盘缓存，同时清除离线标记。
                    if (absorbRemoteTurns(sessionId, snap)) {
                        turnCache.save(sessionId, snap)
                        state = state.copy(offlineCachedSessions = state.offlineCachedSessions - sessionId)
                    }
                } else {
                    // 在线拉取失败：回退到上次缓存的消息。
                    loadCachedTurns(sessionId)
                }
            } else {
                // 离线打开会话：直接读取磁盘缓存，展示上次已知消息。
                loadCachedTurns(sessionId)
            }
        }
        updateSession(sessionId) { it.copy(unread = false) }
        // 在线时同步已读状态到服务端，触发 session/isReadChanged 事件。
        if (liveConnected) {
            scope.launch { runCatching { live?.setRead(sessionId, true) } }
        }
        navigate(Route.Chat(sessionId))
    }

    /** 读取某会话的磁盘轮次缓存并合并到本地聊天，成功时标记为离线缓存会话。 */
    private suspend fun loadCachedTurns(sessionId: String) {
        val cached = turnCache.load(sessionId) ?: return
        if (absorbRemoteTurns(sessionId, cached)) {
            state = state.copy(offlineCachedSessions = state.offlineCachedSessions + sessionId)
        }
    }

    /** 重连后刷新当前打开的会话以及所有离线缓存会话，并用最新轮次更新磁盘缓存。 */
    private suspend fun refreshCachedTurnsOnReconnect() {
        val client = live ?: return
        val openSessionId = (state.currentRoute as? Route.Chat)?.sessionId
        val targets = buildSet {
            openSessionId?.let { add(it) }
            addAll(state.offlineCachedSessions)
        }
        for (sessionId in targets) {
            // 会话可能只在离线缓存中存在，刷新前补齐本地会话列表。
            if (state.sessions.none { it.id == sessionId }) continue
            val snap = runCatching { client.fetchTurns(sessionId) }.getOrNull() ?: continue
            if (absorbRemoteTurns(sessionId, snap)) {
                turnCache.save(sessionId, snap)
                state = state.copy(offlineCachedSessions = state.offlineCachedSessions - sessionId)
            }
        }
    }

    // 打开各功能页面的便捷方法。
    fun openSettings() = navigate(Route.Settings)
    /** 打开对应功能页面。 */
    fun openNotificationSettings() = navigate(Route.NotificationSettings)
    /** 打开对应功能页面。 */
    /** 切换当前选中的远程主机。 */
    fun selectHost(hostId: String?) {
        state = state.copy(selectedHostId = hostId)
        prefs.edit().putString("selected_host_id", hostId.orEmpty()).apply()
    }

    /** 打开聊天里点击的链接：URL 用浏览器，其余按文件路径打开文件预览。 */
    fun openMarkdownTarget(target: String) {
        val t = target.trim().trim('<', '>')
        if (t.isEmpty()) return
        if (t.startsWith("http://") || t.startsWith("https://")) {
            runCatching {
                val intent = android.content.Intent(android.content.Intent.ACTION_VIEW, android.net.Uri.parse(t))
                    .addFlags(android.content.Intent.FLAG_ACTIVITY_NEW_TASK)
                appContext.startActivity(intent)
            }
            return
        }
        val path = t.substringBefore('#').substringBefore('?')
        if (path.isBlank()) return
        openFileViewer(path, DemoData.fileContent(path))
    }

    /** 打开子代理只读对话页。 */
    fun openSubagent(sessionId: String, subagentId: String) {
        state = state.copy(routes = state.routes + Route.Subagent(sessionId, subagentId), sheet = null)
    }

    fun openManageHosts() = navigate(Route.ManageHosts)
    /** 打开手机本地 SSH 主机监控详情页。 */
    fun openSshHost(hostId: String) = navigate(Route.SshHostDetail(hostId))

    /** 新增本地 SSH 主机：只写入本机加密存储，并立即开始采集。 */
    fun addSshHost(name: String, address: String, port: Int, username: String, authType: String, secret: String) {
        val trimmedHost = address.trim()
        val trimmedUser = username.trim()
        if (trimmedHost.isBlank() || trimmedUser.isBlank() || secret.isBlank()) return
        val host = com.barezen.tnt.ssh.SshHost(
            id = java.util.UUID.randomUUID().toString(),
            name = name.trim().ifBlank { trimmedHost },
            host = trimmedHost,
            port = port,
            username = trimmedUser,
            authType = authType,
        )
        runCatching { sshRepository.add(host, secret) }.onFailure {
            showSnackbar(it.message ?: "Failed to save host")
            return
        }
        state = state.copy(sshHosts = sshRepository.list())
        refreshSshHost(host.id)
    }

    /** 删除本地 SSH 主机及其加密凭证。 */
    fun deleteSshHost(hostId: String) {
        runCatching { sshRepository.remove(hostId) }
        sshNetSamples.remove(hostId)
        state = state.copy(
            sshHosts = sshRepository.list(),
            sshData = state.sshData - hostId,
            sshHistory = state.sshHistory - hostId,
            routes = state.routes.filterNot { it is Route.SshHostDetail && it.hostId == hostId }.ifEmpty { listOf(Route.Home) },
        )
    }

    /** 刷新单台本地 SSH 主机的采集结果。 */
    fun refreshSshHost(hostId: String) {
        val host = state.sshHosts.firstOrNull { it.id == hostId } ?: return
        val current = state.sshData[hostId]
        if (current?.loading == true) return
        state = state.copy(sshData = state.sshData + (hostId to (current ?: com.barezen.tnt.ssh.SshHostData()).copy(loading = true, error = null)))
        scope.launch {
            val result = withContext(Dispatchers.IO) {
                runCatching {
                    val secret = sshRepository.secret(hostId).orEmpty()
                    com.barezen.tnt.ssh.SshCollector.collect(host, secret)
                }
            }
            result.fold(
                onSuccess = { metrics ->
                    val now = System.currentTimeMillis()
                    val prev = sshNetSamples[hostId]
                    val secs = if (prev != null && now > prev.first) (now - prev.first) / 1000.0 else 0.0
                    val rxRate = if (prev != null && secs > 0 && metrics.netRxBytes >= prev.second) ((metrics.netRxBytes - prev.second) / secs).toLong() else 0L
                    val txRate = if (prev != null && secs > 0 && metrics.netTxBytes >= prev.third) ((metrics.netTxBytes - prev.third) / secs).toLong() else 0L
                    sshNetSamples[hostId] = Triple(now, metrics.netRxBytes, metrics.netTxBytes)
                    val sample = com.barezen.tnt.ssh.SshSample(
                        t = now,
                        cpu = metrics.cpuPercent,
                        mem = percent(metrics.memUsedKb, metrics.memTotalKb),
                        disk = percent(metrics.diskUsedKb, metrics.diskTotalKb),
                        rx = rxRate,
                        tx = txRate,
                    )
                    val history = runCatching { sshRepository.appendHistory(hostId, sample) }.getOrDefault(emptyList())
                    state = state.copy(
                        sshData = state.sshData + (hostId to com.barezen.tnt.ssh.SshHostData(
                            metrics = metrics,
                            sampledAt = now,
                            rxRate = rxRate,
                            txRate = txRate,
                        )),
                        sshHistory = if (history.isNotEmpty()) state.sshHistory + (hostId to history) else state.sshHistory,
                    )
                },
                onFailure = { err ->
                    state = state.copy(
                        sshData = state.sshData + (hostId to (state.sshData[hostId] ?: com.barezen.tnt.ssh.SshHostData()).copy(
                            loading = false,
                            error = err.message ?: err.javaClass.simpleName,
                        )),
                    )
                },
            )
        }
    }

    /** 刷新全部本地 SSH 主机。 */
    fun refreshAllSshHosts() {
        state.sshHosts.forEach { refreshSshHost(it.id) }
    }

    private fun percent(used: Long, total: Long): Float = if (total > 0) used.toFloat() * 100f / total else 0f
    /** 打开对应功能页面。 */
    fun openAutomations() = navigate(Route.Automations)
    /** 打开对应功能页面。 */
    fun openFeedback() = navigate(Route.Feedback)

    /** 提交反馈；服务端不可达时把反馈暂存到本地待发送集合。 */
    suspend fun sendFeedback(comment: String): Boolean {
        val text = comment.trim()
        if (text.isEmpty()) return false
        val ok = feedbackClient.send(
            comment = text,
            email = state.settings.email,
            name = state.settings.signedInAs,
            appVersion = state.settings.appVersion,
            os = "Android " + Build.VERSION.RELEASE,
            device = deviceId.orEmpty(),
        )
        if (!ok) {
            val pending = prefs.getStringSet("pending_feedback", emptySet()).orEmpty().toMutableSet()
            pending += "${System.currentTimeMillis()}|$text"
            prefs.edit().putStringSet("pending_feedback", pending).apply()
        }
        return ok
    }

    /** 打开文件查看页（路径为空时忽略）。 */
    fun openFileViewer(path: String, content: String? = null) {
        val trimmed = path.trim()
        if (trimmed.isEmpty()) return
        navigate(Route.FileViewer(trimmed, content))
    }

    // 点击聊天气泡中的附件时下载到本地并打开预览。
    /** 下载聊天附件到应用私有目录，并在成功后打开文件预览页。 */
    fun downloadAttachment(attachment: Attachment) {
        val raw = attachment.uri?.trim().orEmpty()
        if (raw.isEmpty()) {
            showSnackbar("附件暂无下载地址")
            return
        }
        // 将相对路径补全为完整服务端地址。
        val url = when {
            raw.startsWith("http://") || raw.startsWith("https://") -> raw
            raw.startsWith("/") -> serverBaseUrl.trimEnd('/') + raw
            else -> return
        }
        scope.launch {
            val result = runCatching {
                withContext(Dispatchers.IO) {
                    val conn = (URL(url).openConnection() as HttpURLConnection).apply {
                        requestMethod = "GET"
                        connectTimeout = 15_000
                        readTimeout = 30_000
                        authToken?.let { setRequestProperty("Authorization", "Bearer $it") }
                    }
                    try {
                        // 校验响应状态码。
                        val code = conn.responseCode
                        if (code !in 200..299) throw IllegalStateException("HTTP $code")
                        // 读取附件内容并写入应用私有目录。
                        val bytes = conn.inputStream.use { it.readBytes() }
                        val dir = File(appContext.filesDir, "attachments").apply { mkdirs() }
                        val safeName = attachment.name
                            .replace(Regex("[^A-Za-z0-9._\\-\\u4e00-\\u9fa5]"), "_")
                            .ifBlank { attachment.id }
                        val file = File(dir, "${attachment.id.take(16)}-$safeName")
                        file.writeBytes(bytes)
                        file.absolutePath
                    } finally {
                        conn.disconnect()
                    }
                }
            }
            // 下载成功后用文件预览页打开本地文件。
            result.onSuccess { path ->
                state = state.copy(routes = state.routes + Route.FileViewer(path))
            }.onFailure {
                showSnackbar("附件下载失败")
            }
        }
    }

    /** 用文件查看页打开变更文件的内容 diff。 */
    fun openChangedFile(file: ChangedFile) {
        val content = file.diff.takeIf { it.isNotEmpty() }?.joinToString("\n") { it.content }
        openFileViewer(file.path, content)
    }

    // ---------------------------------------------------------------------
    // 会话管理
    // ---------------------------------------------------------------------

    /** 重命名会话（在线时同步到主机），并关闭对话框。 */
    fun renameSession(sessionId: String, title: String) {
        val trimmed = title.trim()
        if (trimmed.isEmpty()) return
        if (liveConnected) {
            scope.launch { runCatching { live?.rename(sessionId, trimmed) } }
        }
        updateSession(sessionId) { it.copy(title = trimmed, updatedAt = now()) }
        state = state.copy(dialog = null)
    }

    /** 切换会话未读状态并关闭弹层。 */
    fun toggleUnread(sessionId: String) {
        updateSession(sessionId) { it.copy(unread = !it.unread) }
        state = state.copy(sheet = null)
    }

    /** 设置会话归档状态（在线时同步到主机），并给出提示。 */
    fun setArchived(sessionId: String, archived: Boolean) {
        if (liveConnected) {
            scope.launch { runCatching { live?.setArchived(sessionId, archived) } }
        }
        updateSession(sessionId) { it.copy(archived = archived) }
        state = state.copy(sheet = null, dialog = null)
        showSnackbar(if (archived) "Session archived" else "Session restored")
    }

    /** 删除会话并清理指向它的聊天路由，提示已删除。 */
    fun deleteSession(sessionId: String) {
        state = state.copy(
            sessions = state.sessions.filterNot { it.id == sessionId },
            sheet = null,
            dialog = null,
            routes = state.routes.filterNot { it is Route.Chat && it.sessionId == sessionId }
                .ifEmpty { listOf(Route.Home) },
        )
        showSnackbar("Task deleted")
    }

    /** 执行确认对话框对应的动作并关闭对话框。 */
    fun confirmDialog() {
        val d = state.dialog as? TntDialog.Confirm ?: return
        state = state.copy(dialog = null)
        when (d.action) {
            ConfirmAction.LogOut -> logOut()
            ConfirmAction.ResetPairings -> resetPairings()
            ConfirmAction.ForgetHost -> d.payload?.let { forgetHost(it) }
            ConfirmAction.DeleteTask -> d.payload?.let { deleteSession(it) }
            ConfirmAction.ArchiveTask -> d.payload?.let { setArchived(it, true) }
            ConfirmAction.UnarchiveTask -> d.payload?.let { setArchived(it, false) }
            ConfirmAction.ClearQueue -> d.payload?.let { clearQueue(it) }
            ConfirmAction.DeleteQueueMessage -> d.payload?.let { payload ->
                val parts = payload.split("::", limit = 2)
                if (parts.size == 2) removeQueued(parts[0], parts[1])
            }
            ConfirmAction.StopTurn -> d.payload?.let { stopTurn(it) }
            ConfirmAction.ResetListOptions -> resetListOptions()
        }
    }

    // ---------------------------------------------------------------------
    // 配置（智能体 / 模型 / 推理强度）
    // ---------------------------------------------------------------------

    /** 切换配置弹层的当前子页面。 */
    fun setConfigurePage(page: ConfigurePage) {
        val sheet = state.sheet
        if (sheet is TntSheet.Configure) {
            state = state.copy(sheet = sheet.copy(page = page))
        }
    }

    /** 选择智能体：会话内更新会话配置，否则更新草稿，并重置模型与推理强度。 */
    /** 会话是否已经发过消息：发出第一条消息后不同存储格式的 Agent 不可切换。 */
    fun sessionStarted(sessionId: String?): Boolean =
        sessionId != null && state.sessions.firstOrNull { it.id == sessionId }?.chats?.any { it.turns.isNotEmpty() } == true

    /** 打开 Agent 配置：会话未开始时先选择 Agent，已开始则直接进入配置项。 */
    fun openConfigure(sessionId: String?) {
        val page = if (sessionStarted(sessionId)) ConfigurePage.Main else ConfigurePage.Agent
        state = state.copy(sheet = TntSheet.Configure(sessionId, page))
    }

    fun selectAgent(sessionId: String?, agentId: String) {
        val agent = state.agents.firstOrNull { it.id == agentId } ?: return
        val model = agent.defaultModel
        if (sessionId != null) {
            val session = state.sessions.firstOrNull { it.id == sessionId } ?: return
            val currentFormat = state.agents.firstOrNull { it.id == session.agentId }?.format
            // 会话开始后只允许切换到同存储格式的 Agent（如 opencode 与 pi）。
            if (sessionStarted(sessionId) && currentFormat != agent.format) return
            updateSession(sessionId) {
                it.copy(
                    agentId = agent.id,
                    modelId = model.id,
                    effort = model.defaultEffort,
                    mode = agent.modes.firstOrNull { m -> m == it.mode } ?: agent.modes.firstOrNull().orEmpty(),
                )
            }
        } else {
            state = state.copy(draftAgentId = agent.id, draftModelId = model.id, draftEffort = model.defaultEffort)
            persist()
        }
        val sheet = state.sheet
        if (sheet is TntSheet.Configure) {
            state = state.copy(sheet = sheet.copy(page = ConfigurePage.Main))
        }
    }

    /** 选择模型：更新会话或草稿模型并重置推理强度。 */
    fun selectModel(sessionId: String?, modelId: String) {
        val agentId = if (sessionId != null) state.sessions.firstOrNull { it.id == sessionId }?.agentId else state.draftAgentId
        val agent = state.agents.firstOrNull { it.id == agentId } ?: return
        val model = agent.models.firstOrNull { it.id == modelId } ?: return
        if (sessionId != null) {
            updateSession(sessionId) { it.copy(modelId = model.id, effort = model.defaultEffort) }
            scope.launch {
                runCatching {
                    live?.setPreference(sessionId, kotlinx.serialization.json.buildJsonObject {
                        put("modelId", kotlinx.serialization.json.JsonPrimitive(model.id))
                    })
                }
            }
        } else {
            state = state.copy(draftModelId = model.id, draftEffort = model.defaultEffort)
            persist()
        }
        val sheet = state.sheet
        if (sheet is TntSheet.Configure) {
            state = state.copy(sheet = sheet.copy(page = ConfigurePage.Main))
        }
    }

    /** 打开通用的 ACP 配置项选择页（如插件提供的 Subagent/人设）。 */
    fun setConfigureOptionPage(optionId: String?) {
        val sheet = state.sheet
        if (sheet is TntSheet.Configure) {
            state = state.copy(sheet = sheet.copy(page = ConfigurePage.Option, optionId = optionId))
        }
    }

    /** 选择 ACP 通用配置项的值并同步偏好到服务端。 */
    fun selectAcpSelectOption(sessionId: String?, configId: String, value: String) {
        if (sessionId != null) {
            updateSession(sessionId) { s ->
                val updated = s.configOptions.map { if (it.id == configId) it.copy(currentValue = value) else it }
                val modelId = if (configId == "model" || configId == "modelId") value else s.modelId
                s.copy(configOptions = updated, modelId = modelId)
            }
            scope.launch {
                runCatching {
                    live?.setPreference(
                        sessionId,
                        kotlinx.serialization.json.buildJsonObject {
                            put(configId, kotlinx.serialization.json.JsonPrimitive(value))
                        },
                    )
                }
            }
        }
        val sheet = state.sheet
        if (sheet is TntSheet.Configure) {
            state = state.copy(sheet = sheet.copy(page = ConfigurePage.Main, optionId = null))
        }
    }

    /** 更新 ACP 下发的布尔配置项（如 Ultracode），并尝试同步给服务端。 */
    fun setAcpConfigOption(sessionId: String?, configId: String, value: String) {
        if (sessionId != null) {
            updateSession(sessionId) { s ->
                s.copy(configOptions = s.configOptions.map { if (it.id == configId) it.copy(currentValue = value) else it })
            }
            scope.launch {
                runCatching {
                    live?.setPreference(
                        sessionId,
                        kotlinx.serialization.json.buildJsonObject {
                            put(configId, kotlinx.serialization.json.JsonPrimitive(value))
                        },
                    )
                }
            }
        }
    }

    /** 切换 Ultracode 开关（Claude Code 等支持该选项的 Agent）。 */
    fun setUltracode(sessionId: String?, enabled: Boolean) {
        if (sessionId != null) {
            updateSession(sessionId) { it.copy(ultracode = enabled) }
        } else {
            state = state.copy(draftUltracode = enabled)
            persist()
        }
    }

    /** 选择推理强度：更新会话或草稿配置。 */
    fun selectEffort(sessionId: String?, effort: String) {
        if (sessionId != null) {
            updateSession(sessionId) { it.copy(effort = effort) }
        } else {
            state = state.copy(draftEffort = effort)
            persist()
        }
    }

    /** 选择权限模式：更新会话配置并返回配置主页面。 */
    fun selectMode(sessionId: String?, mode: String) {
        if (sessionId != null) {
            updateSession(sessionId) { s ->
                val updated = s.configOptions.map { if (it.id == "mode" || it.id == "modeId") it.copy(currentValue = mode) else it }
                s.copy(mode = mode, configOptions = updated)
            }
            // 已连接的对话同时把模式偏好保存在服务端，发送提示词时同步给 ACP。
            scope.launch {
                runCatching {
                    live?.setPreference(sessionId, kotlinx.serialization.json.buildJsonObject {
                        put("mode", kotlinx.serialization.json.JsonPrimitive(mode))
                    })
                }
            }
        } else {
            state = state.copy(draftMode = mode)
            persist()
        }
        val sheet = state.sheet
        if (sheet is TntSheet.Configure) {
            state = state.copy(sheet = sheet.copy(page = ConfigurePage.Main))
        }
    }

    // ---------------------------------------------------------------------
    // 输入草稿与附件
    // ---------------------------------------------------------------------

    /** 更新主页输入草稿。 */
    fun updateHomeDraft(text: String) {
        state = state.copy(homeDraft = text)
    }

    /** 更新指定项目的输入草稿。 */
    fun updateProjectDraft(projectId: String, text: String) {
        state = state.copy(projectDrafts = state.projectDrafts + (projectId to text))
    }

    /** 更新指定会话活动聊天的输入草稿。 */
    fun updateChatDraft(sessionId: String, text: String) {
        updateChat(sessionId, null) { it.copy(draft = text) }
    }

    /** 读取指定输入目标当前挂载的附件列表。 */
    fun attachmentsFor(target: ComposerTarget): List<Attachment> = when (target.kind) {
        TargetKind.Home -> state.homeAttachments
        TargetKind.Project -> state.projectAttachments[target.id] ?: emptyList()
        TargetKind.Chat -> state.chatAttachments[target.id] ?: emptyList()
    }

    /** 向指定输入目标添加附件，每个目标最多保留 10 个。 */
    private fun addAttachmentTo(target: ComposerTarget, attachment: Attachment) {
        state = when (target.kind) {
            TargetKind.Home -> state.copy(homeAttachments = (state.homeAttachments + attachment).take(10))
            TargetKind.Project -> {
                val id = target.id ?: return
                val list = (state.projectAttachments[id] ?: emptyList()) + attachment
                state.copy(projectAttachments = state.projectAttachments + (id to list.take(10)))
            }
            TargetKind.Chat -> {
                val id = target.id ?: return
                val list = (state.chatAttachments[id] ?: emptyList()) + attachment
                state.copy(chatAttachments = state.chatAttachments + (id to list.take(10)))
            }
        }
    }

    /** 从指定输入目标移除附件，同时清理其上传进度。 */
    fun removeAttachment(target: ComposerTarget, attachmentId: String) {
        state = when (target.kind) {
            TargetKind.Home -> state.copy(homeAttachments = state.homeAttachments.filterNot { it.id == attachmentId })
            TargetKind.Project -> {
                val id = target.id ?: return
                state.copy(projectAttachments = state.projectAttachments + (id to (state.projectAttachments[id] ?: emptyList()).filterNot { it.id == attachmentId }))
            }
            TargetKind.Chat -> {
                val id = target.id ?: return
                state.copy(chatAttachments = state.chatAttachments + (id to (state.chatAttachments[id] ?: emptyList()).filterNot { it.id == attachmentId }))
            }
        }
        if (attachmentId in state.attachmentProgress) {
            state = state.copy(attachmentProgress = state.attachmentProgress - attachmentId)
        }
    }

    /** 清空指定输入目标的全部附件及对应上传进度。 */
    private fun clearAttachments(target: ComposerTarget) {
        val removedIds = attachmentsFor(target).map { it.id }
        state = when (target.kind) {
            TargetKind.Home -> state.copy(homeAttachments = emptyList())
            TargetKind.Project -> {
                val id = target.id ?: return
                state.copy(projectAttachments = state.projectAttachments - id)
            }
            TargetKind.Chat -> {
                val id = target.id ?: return
                state.copy(chatAttachments = state.chatAttachments - id)
            }
        }
        if (removedIds.isNotEmpty()) {
            state = state.copy(attachmentProgress = state.attachmentProgress - removedIds.toSet())
        }
    }

    /** 清除输入区的附件错误提示。 */
    fun clearAttachmentError() {
        state = state.copy(lastAttachmentError = null, attachmentError = null)
    }

    /** 注册系统文件选择器启动函数。 */
    fun registerAttachmentPicker(launcher: (String) -> Unit) {
        attachmentPicker = launcher
    }

    /** 从附件来源弹层中选择来源并触发选择。 */
    fun pickAttachment(source: String) {
        val sheet = state.sheet as? TntSheet.AttachmentSource ?: return
        state = state.copy(sheet = null)
        pickAttachmentFor(source, sheet.target)
    }

    /** 记录待定目标并启动系统选择器（文件用任意类型，其他用图片）。 */
    fun pickAttachmentFor(source: String, target: ComposerTarget) {
        pendingAttachmentTarget = target
        val launcher = attachmentPicker
        if (launcher == null) {
            pendingAttachmentTarget = null
            showSnackbar("File picker unavailable")
            return
        }
        launcher(if (source == "files") "*/*" else "image/*")
    }

    /** 处理用户选择的 URI：解析附件信息并挂到待定目标，失败时提示。 */
    fun onAttachmentPicked(uri: Uri?) {
        val target = pendingAttachmentTarget
        pendingAttachmentTarget = null
        if (uri == null || target == null) return
        scope.launch {
            val n = state.attachCounter + 1
            runCatching { attachmentUploader.describe(uri, "att-$n") }
                .onSuccess { attachment ->
                    state = state.copy(attachCounter = n, lastAttachmentError = null)
                    // 新附件添加成功后清除当前目标上残留的错误提示。
                    if (state.attachmentError?.target == target) {
                        state = state.copy(attachmentError = null)
                    }
                    addAttachmentTo(target, attachment)
                }
                .onFailure { error ->
                    val message = error.message ?: "Could not read file"
                    val tooLarge = (error as? AttachmentException)?.tooLarge == true
                    // 记录按目标区分的错误状态，在输入区附件栏上方就地展示。
                    state = state.copy(
                        lastAttachmentError = message,
                        attachmentError = AttachmentError(target, message, tooLarge),
                    )
                }
        }
    }

    // ---------------------------------------------------------------------
    // 语音采集（Android SpeechRecognizer 实时部分结果）
    // ---------------------------------------------------------------------

    // 开始语音前的原始草稿，用于取消时恢复。
    private var voiceBaseDraft: String? = null

    /** 读取指定目标的当前草稿文本。 */
    fun draftText(target: ComposerTarget?): String = draftFor(target)

    /** 开始语音输入：未授录音权限时发起权限请求，否则直接开始录音。 */
    fun startVoice(target: ComposerTarget) {
        val granted = ContextCompat.checkSelfPermission(appContext, Manifest.permission.RECORD_AUDIO) == PackageManager.PERMISSION_GRANTED
        if (!granted) {
            state = state.copy(
                voicePermissionTarget = target,
                voicePermissionRequestSeq = state.voicePermissionRequestSeq + 1,
            )
            return
        }
        beginVoice(target)
    }

    /** 处理录音权限结果：授权后开始语音，否则弹出失败提示。 */
    fun onVoicePermissionResult(granted: Boolean) {
        val target = state.voicePermissionTarget
        state = state.copy(voicePermissionTarget = null)
        if (granted && target != null) {
            beginVoice(target)
        } else {
            state = state.copy(dialog = TntDialog.VoiceFailed())
        }
    }

    /** 创建语音识别器并开始录音，回调中实时更新草稿。 */
    private fun beginVoice(target: ComposerTarget) {
        voiceJob?.cancel()
        voiceTranscriber?.cancel()
        voiceBaseDraft = draftFor(target)
        state = state.copy(voice = VoiceCaptureState(target = target, recording = true, startedAt = now()))
        val base = voiceBaseDraft.orEmpty()
        val transcriber = VoiceTranscriber(appContext)
        voiceTranscriber = transcriber
        val listener = object : VoiceTranscriber.Listener {
            /** 收到部分识别结果时实时更新目标草稿。 */
            override fun onPartial(text: String) {
                val v = state.voice
                if (v.target != target || !(v.recording || v.transcribing)) return
                setDraft(target, joinVoice(base, text))
            }

            /** 收到最终识别结果时写入草稿并结束语音采集。 */
            override fun onFinal(text: String) {
                if (state.voice.target != target) return
                setDraft(target, joinVoice(base, text))
                finishVoice()
            }

            /** 识别出错时恢复原始草稿并提示失败原因。 */
            override fun onError(message: String) {
                if (state.voice.target != target) return
                voiceBaseDraft?.let { setDraft(target, it) }
                finishVoice()
                state = state.copy(dialog = TntDialog.VoiceFailed(message))
            }
        }
        val started = transcriber.start(listener)
        if (!started) {
            voiceTranscriber = null
            voiceBaseDraft?.let { setDraft(target, it) }
            state = state.copy(voice = VoiceCaptureState())
        }
    }

    /** 把识别文本与原始草稿拼接。 */
    private fun joinVoice(base: String, spoken: String): String = when {
        spoken.isBlank() -> base
        base.isBlank() -> spoken
        else -> base.trimEnd() + " " + spoken
    }

    /** 结束语音采集并清理识别器与状态。 */
    private fun finishVoice() {
        voiceJob?.cancel()
        voiceJob = null
        voiceTranscriber?.cancel()
        voiceTranscriber = null
        state = state.copy(voice = VoiceCaptureState())
    }

    /** 停止录音并进入转写状态，超时后兜底结束。 */
    fun stopVoice() {
        val v = state.voice
        if (!v.recording) return
        state = state.copy(voice = v.copy(recording = false, transcribing = true))
        voiceTranscriber?.stop()
        voiceJob?.cancel()
        voiceJob = scope.launch {
            delay(4000)
            if (state.voice.target == v.target && state.voice.transcribing) finishVoice()
        }
    }

    /** 取消语音输入并恢复原始草稿。 */
    fun cancelVoice() {
        voiceJob?.cancel()
        voiceJob = null
        voiceTranscriber?.cancel()
        voiceTranscriber = null
        val v = state.voice
        if (v.recording || v.transcribing) {
            voiceBaseDraft?.let { setDraft(v.target, it) }
        }
        state = state.copy(voice = VoiceCaptureState())
    }

    /** 读取指定输入目标的草稿。 */
    private fun draftFor(target: ComposerTarget?): String {
        if (target == null) return ""
        return when (target.kind) {
            TargetKind.Home -> state.homeDraft
            TargetKind.Project -> state.projectDrafts[target.id] ?: ""
            TargetKind.Chat -> {
                val s = state.sessions.firstOrNull { it.id == target.id } ?: return ""
                val chat = activeChat(s)
                chat?.draft ?: ""
            }
        }
    }

    /** 写入指定输入目标的草稿。 */
    private fun setDraft(target: ComposerTarget?, text: String) {
        if (target == null) return
        when (target.kind) {
            TargetKind.Home -> state = state.copy(homeDraft = text)
            TargetKind.Project -> {
                val id = target.id ?: return
                state = state.copy(projectDrafts = state.projectDrafts + (id to text))
            }
            TargetKind.Chat -> {
                val id = target.id ?: return
                updateChat(id, null) { it.copy(draft = text) }
            }
        }
    }

    /** 在已有文本后追加新文本（自动补空格）。 */
    private fun appendText(current: String, text: String): String =
        if (current.isBlank()) text else current.trimEnd() + " " + text

    // ---------------------------------------------------------------------
    // 发送消息 / 创建任务
    // ---------------------------------------------------------------------

    /** 从主页输入框发送任务：清空草稿并创建任务。 */
    fun sendFromHome() {
        val text = state.homeDraft.trim()
        val attachments = state.homeAttachments
        if (text.isEmpty() && attachments.isEmpty()) return
        val project = state.projects.firstOrNull { it.id == state.selectedRepoCard } ?: state.projects.firstOrNull() ?: return
        state = state.copy(homeDraft = "", homeAttachments = emptyList())
        createTask(text, project.id, attachments, ComposerTarget(TargetKind.Home))
    }

    /** 从项目输入框发送任务：清空草稿并创建任务。 */
    fun sendFromProject(projectId: String) {
        val text = (state.projectDrafts[projectId] ?: "").trim()
        val attachments = state.projectAttachments[projectId] ?: emptyList()
        if (text.isEmpty() && attachments.isEmpty()) return
        state = state.copy(projectDrafts = state.projectDrafts - projectId, projectAttachments = state.projectAttachments - projectId)
        createTask(text, projectId, attachments, ComposerTarget(TargetKind.Project, projectId))
    }

    /** 创建任务：在线时走远程创建，否则在本地创建会话并开始首轮回复。 */
    fun createTask(
        prompt: String,
        projectId: String,
        attachments: List<Attachment> = emptyList(),
        target: ComposerTarget? = null,
    ) {
        if (liveConnected) {
            createRemoteTask(prompt, projectId, attachments, target)
            return
        }
        val project = state.projects.firstOrNull { it.id == projectId } ?: state.projects.firstOrNull() ?: return
        val agent = state.agents.firstOrNull { it.id == state.draftAgentId } ?: state.agents.first()
        val model = agent.models.firstOrNull { it.id == state.draftModelId } ?: agent.defaultModel
        val now = now()
        val sessionId = newId("s")
        val chatId = newId("chat")
        val session = Session(
            id = sessionId,
            title = makeTitle(prompt, attachments),
            repo = project.name,
            repoOwner = project.owner,
            projectId = project.id,
            status = SessionStatus.Running,
            unread = false,
            createdAt = now,
            updatedAt = now,
            agentId = agent.id,
            modelId = model.id,
            effort = state.draftEffort,
            workingDir = "/workspaces/${project.name}",
            chats = listOf(Chat(id = chatId, title = makeTitle(prompt, attachments))),
            activeChatId = chatId,
            directory = "/workspaces/${project.name}",
            origin = "cloud",
        )
        state = state.copy(
            sessions = listOf(session) + state.sessions,
            routes = state.routes + Route.Chat(sessionId),
            sheet = null,
        )
        startNewTurn(sessionId, chatId, prompt.trim(), attachments)
    }

    /** 根据提示词或附件生成任务标题（最多约 52 个字符）。 */
    private fun makeTitle(prompt: String, attachments: List<Attachment>): String {
        val cleaned = prompt.replace(Regex("\\s+"), " ").trim()
        if (cleaned.isEmpty()) {
            return attachments.firstOrNull()?.name?.let { "Work with $it" } ?: "Untitled task"
        }
        if (cleaned.length <= 52) return cleaned.trimEnd('.', '!', '?').replaceFirstChar { it.uppercase() }
        val cut = cleaned.take(52).substringBeforeLast(' ', cleaned.take(52))
        return cut.trimEnd(',', '.', ';') + "…"
    }

    /** 占位方法，当前不做任何事。 */
    fun updateHomeAttachmentDummy() {}

    /** 发送聊天消息：在线直接发送，离线且已有连接时入队并调度后台补发，运行中则加入队列。 */
    fun sendChatMessage(sessionId: String, text: String, attachments: List<Attachment> = emptyList(), steer: Boolean = false) {
        val session = state.sessions.firstOrNull { it.id == sessionId } ?: return
        val chat = activeChat(session) ?: return
        val trimmed = text.trim()
        if (trimmed.isEmpty() && attachments.isEmpty()) return
        // 在线模式：清空草稿与附件并异步编码发送。
        if (liveConnected) {
            val target = ComposerTarget(TargetKind.Chat, sessionId)
            updateChat(sessionId, chat.id) { it.copy(draft = "") }
            scope.launch {
                // 编码期间保留附件列表，输入区据此展示上传进度；完成后统一清理。
                val encoded = encodeAttachments(attachments, target)
                clearAttachments(target)
                if (trimmed.isNotEmpty() || encoded.isNotEmpty()) {
                    // 回合进行中时走服务端队列/引导，否则直接发送提示词。
                    if (chat.isRunning) {
                        runCatching { live?.queueMessage(sessionId, trimmed, steer) }
                    } else {
                        runCatching { live?.sendMessage(sessionId, trimmed, encoded) }
                    }
                }
            }
            return
        }
        // 已创建连接但当前离线：入队并调度网络恢复后的后台补发。
        if (live != null) {
            val queued = QueuedMessage(newId("q"), trimmed, attachments, steering = steer)
            updateChat(sessionId, chat.id) { it.copy(draft = "", queued = it.queued + queued) }
            clearAttachments(ComposerTarget(TargetKind.Chat, sessionId))
            persist()
            // 离线入队后安排带“网络可用”约束的 WorkManager 任务，网络恢复时后台补发
            QueueFlushWorker.schedule(appContext)
            showSnackbar("Message queued — will send when reconnected")
            return
        }
        // 本地模拟模式：会话运行中则排队，否则立即开始新轮次。
        val running = chat.isRunning
        if (running) {
            val queued = QueuedMessage(newId("q"), trimmed, attachments, steering = steer)
            updateChat(sessionId, chat.id) { it.copy(draft = "", queued = it.queued + queued) }
            clearAttachments(ComposerTarget(TargetKind.Chat, sessionId))
            showSnackbar(if (steer) "Message will be sent during the turn" else "Message added to queue")
            return
        }
        clearAttachments(ComposerTarget(TargetKind.Chat, sessionId))
        updateChat(sessionId, chat.id) { it.copy(draft = "") }
        startNewTurn(sessionId, chat.id, trimmed, attachments)
    }

    /** 创建新的流式轮次并把会话标记为运行中，然后启动本地模拟回复。 */
    private fun startNewTurn(sessionId: String, chatId: String, text: String, attachments: List<Attachment>) {
        val session = state.sessions.firstOrNull { it.id == sessionId } ?: return
        val model = agentModel(session)?.name
        val turnId = newId("turn")
        val turn = Turn(
            id = turnId,
            userMessage = text.ifEmpty { null },
            userAttachments = attachments,
            startedAt = now(),
            state = TurnState.Streaming,
            modelLabel = model,
        )
        updateChat(sessionId, chatId) { it.copy(turns = it.turns + turn) }
        updateSession(sessionId) {
            it.copy(status = SessionStatus.Running, updatedAt = now(), unread = false)
        }
        launchResponse(sessionId, chatId, turnId, text, attachments)
    }

    /** 解析会话对应的模型信息，未找到时回退到智能体默认模型。 */
    private fun agentModel(session: Session): com.barezen.tnt.model.AgentModel? {
        val agent = state.agents.firstOrNull { it.id == session.agentId } ?: return null
        return agent.models.firstOrNull { it.id == session.modelId } ?: agent.defaultModel
    }

    /** 本地模拟智能体回复：按时间线推送推理、工具调用、Markdown 与文件变更。 */
    private fun launchResponse(sessionId: String, chatId: String, turnId: String, prompt: String, attachments: List<Attachment>) {
        val started = now()
        val session = state.sessions.firstOrNull { it.id == sessionId }
        val repoDir = session?.workingDir ?: "/workspaces/project"
        jobs[sessionId] = scope.launch {
            try {
                // 汇总请求文本与检索关键词。
                val requestText = prompt.ifBlank { attachments.joinToString { it.name } }.ifBlank { "the task" }
                val keyword = keywordOf(prompt.ifBlank { attachments.firstOrNull()?.name ?: "project" })
                delay(420)

                // 推送推理片段。
                val reasoningId = newId("r")
                addPart(sessionId, chatId, turnId, ResponsePart.Reasoning(reasoningId, "", complete = false))
                delay(520)
                updatePart(sessionId, chatId, turnId, reasoningId) { p ->
                    if (p is ResponsePart.Reasoning) p.copy(
                        content = "The request is: ${requestText.take(180)}. Let me inspect $repoDir and find the files involved.",
                        complete = true,
                    ) else p
                }
                delay(180)

                // 推送搜索工具调用并完成。
                val terminalId = newId("tool")
                addPart(
                    sessionId, chatId, turnId,
                    ResponsePart.Tool(
                        terminalId,
                        ToolCall(
                            id = terminalId,
                            toolName = "terminal",
                            displayName = "Terminal",
                            invocationMessage = "rg -n \"$keyword\" .",
                            status = ToolStatus.Running,
                            intention = "Find relevant files",
                        ),
                    ),
                )
                delay(850)
                updatePart(sessionId, chatId, turnId, terminalId) { p ->
                    if (p is ResponsePart.Tool) p.copy(
                        toolCall = p.toolCall.copy(
                            status = ToolStatus.Completed,
                            success = true,
                            pastTenseMessage = "Searched the project",
                            content = listOf(
                                ToolContent(
                                    kind = "terminal",
                                    text = "src/main/kotlin/app/Handler.kt:42: fun handle() {\nsrc/main/kotlin/app/Service.kt:18: val result = handler.run()\nsrc/test/kotlin/app/HandlerTest.kt:12: @Test",
                                ),
                            ),
                        ),
                    ) else p
                }
                delay(200)

                // 流式输出第一段 Markdown。
                val mdId = newId("md")
                addPart(sessionId, chatId, turnId, ResponsePart.Markdown(mdId, ""))
                streamText(sessionId, chatId, turnId, mdId, "I found the relevant code in `Handler.kt` and `HandlerTest.kt`. I'll update the handler and add a regression test.")
                delay(200)

                // 推送文件编辑工具调用并完成。
                val editId = newId("tool")
                addPart(
                    sessionId, chatId, turnId,
                    ResponsePart.Tool(
                        editId,
                        ToolCall(
                            id = editId,
                            toolName = "edit_file",
                            displayName = "Edit file",
                            invocationMessage = "edit src/main/kotlin/app/Handler.kt",
                            status = ToolStatus.Running,
                            intention = "Apply the change",
                        ),
                    ),
                )
                delay(750)
                updatePart(sessionId, chatId, turnId, editId) { p ->
                    if (p is ResponsePart.Tool) p.copy(
                        toolCall = p.toolCall.copy(
                            status = ToolStatus.Completed,
                            success = true,
                            pastTenseMessage = "Edited Handler.kt",
                            content = listOf(
                                ToolContent(
                                    kind = "code",
                                    language = "kotlin",
                                    text = "fun handle(input: Input): Result =\n    runCatching { service.run(input) }",
                                ),
                            ),
                        ),
                    ) else p
                }
                delay(200)

                // 推送文件变更片段与收尾 Markdown，然后完成轮次。
                val files = responseFiles(prompt)
                addPart(sessionId, chatId, turnId, ResponsePart.Changes(newId("chg"), files))
                delay(250)
                streamText(
                    sessionId, chatId, turnId, mdId,
                    "\n\n- Updated `Handler.kt` to handle the new case\n- Added a regression test in `HandlerTest.kt`\n\n```kotlin\nfun handle(input: Input): Result =\n    runCatching { service.run(input) }\n```",
                )
                delay(200)
                completeTurn(sessionId, chatId, turnId, files, prompt, started)
            // 异常时把轮次标记为错误并使会话失败（取消异常继续抛出）。
            } catch (e: CancellationException) {
                throw e
            } catch (t: Throwable) {
                val errId = newId("err")
                updateTurn(sessionId, chatId, turnId) {
                    it.copy(
                        state = TurnState.Error,
                        durationMs = now() - it.startedAt,
                        parts = it.parts + ResponsePart.Error(errId, t.message ?: "The agent failed to continue."),
                    )
                }
                updateSession(sessionId) { it.copy(status = SessionStatus.Failed, updatedAt = now()) }
            }
        }
    }

    /** 把文本分块流式写入指定 Markdown 片段。 */
    private suspend fun streamText(sessionId: String, chatId: String, turnId: String, partId: String, text: String) {
        var sent = 0
        val chunk = 16
        while (sent < text.length) {
            val next = minOf(sent + chunk, text.length)
            val piece = text.substring(sent, next)
            sent = next
            updatePart(sessionId, chatId, turnId, partId) { p ->
                if (p is ResponsePart.Markdown) p.copy(content = p.content + piece) else p
            }
            delay(38)
        }
    }

    /** 完成轮次：更新耗时、累计变更与提交、标记会话完成并继续处理队列。 */
    private fun completeTurn(sessionId: String, chatId: String, turnId: String, files: List<ChangedFile>, prompt: String, started: Long) {
        val duration = (now() - started).coerceAtLeast(600)
        val added = files.sumOf { it.added ?: 0 }
        val removed = files.sumOf { it.removed ?: 0 }
        updateTurn(sessionId, chatId, turnId) { it.copy(state = TurnState.Completed, durationMs = duration) }
        updateSession(sessionId) { s ->
            val toolCount = s.chats.flatMap { it.turns }.sumOf { t -> t.parts.count { it is ResponsePart.Tool } }
            val commit = if (files.isNotEmpty()) {
                CommitInfo(
                    hash = shortHash("${s.id}-${now()}"),
                    message = commitMessage(prompt),
                    author = "TNT Agent",
                    time = now(),
                    added = added,
                    removed = removed,
                    files = files.map { it.name },
                )
            } else null
            s.copy(
                status = SessionStatus.Done,
                updatedAt = now(),
                unread = false,
                added = s.added + added,
                removed = s.removed + removed,
                changes = mergeFiles(s.changes, files),
                commits = if (commit != null) s.commits + commit else s.commits,
                durationMs = duration,
                toolCallCount = toolCount,
                outcome = "Completed",
            )
        }
        deliverNextQueued(sessionId)
    }

    /** 在会话空闲且队列未暂停时，取出队首消息开始新轮次。 */
    private fun deliverNextQueued(sessionId: String) {
        val session = state.sessions.firstOrNull { it.id == sessionId } ?: return
        val chat = activeChat(session) ?: return
        if (chat.isRunning) return
        if (session.queuePaused) return
        val next = chat.queued.firstOrNull() ?: return
        updateChat(sessionId, chat.id) { it.copy(queued = it.queued.drop(1)) }
        startNewTurn(sessionId, chat.id, next.text, next.attachments)
    }

    // ---------------------------------------------------------------------
    // 停止 / 审批 / 输入回答
    // ---------------------------------------------------------------------

    /** 停止当前轮次：取消任务、标记已取消、跳过待处理输入并暂停队列。 */
    fun stopTurn(sessionId: String) {
        // 在线模式：通知主机停止并清理队列与待处理输入。
        if (liveConnected) {
            scope.launch { runCatching { live?.stopTurn(sessionId) } }
            jobs[sessionId]?.cancel()
            jobs.remove(sessionId)
            state.sessions.firstOrNull { it.id == sessionId }?.let { session ->
                activeChat(session)?.let { chat ->
                    updateChat(sessionId, chat.id) { it.copy(queued = emptyList(), pendingInput = null) }
                }
            }
            return
        }
        // 本地模式：取消任务并标记当前轮次、输入与队列状态。
        jobs[sessionId]?.cancel()
        jobs.remove(sessionId)
        val session = state.sessions.firstOrNull { it.id == sessionId } ?: return
        val chat = activeChat(session) ?: return
        val active = chat.activeTurn
        if (active != null) {
            updateTurn(sessionId, chat.id, active.id) {
                it.copy(
                    state = TurnState.Cancelled,
                    durationMs = (now() - it.startedAt).coerceAtLeast(0),
                    parts = it.parts + ResponsePart.Notice(newId("notice"), "Agent stopped"),
                )
            }
        }
        if (chat.pendingInput != null) {
            updateChat(sessionId, chat.id) { c ->
                c.copy(
                    pendingInput = null,
                    turns = c.turns.map { t ->
                        t.copy(parts = t.parts.map { p ->
                            if (p is ResponsePart.Ask) p.copy(request = p.request.copy(resolved = true, resolvedOutcome = "skipped")) else p
                        })
                    },
                )
            }
        }
        updateSession(sessionId) {
            it.copy(
                status = SessionStatus.Idle,
                updatedAt = now(),
                queuePaused = chat.queued.isNotEmpty(),
                queuePauseReason = if (chat.queued.isNotEmpty()) "hold_not_sent" else null,
            )
        }
    }

    /** 响应待处理输入请求（允许/拒绝等），在线时同步主机，否则本地模拟后续回复。 */
    fun respondInput(sessionId: String, optionId: String, editedToolInput: String? = null) {
        val session = state.sessions.firstOrNull { it.id == sessionId } ?: return
        val chat = activeChat(session) ?: return
        val req = chat.pendingInput ?: return
        if (req.resolved) return
        val denied = optionId.contains("deny", ignoreCase = true) ||
            req.options.firstOrNull { it.id == optionId }?.kind == "deny"
        val resolved = req.copy(
            resolved = true,
            answeredOptionId = optionId,
            resolvedOutcome = if (denied) "refused" else "accepted",
        )
        // 在线且为工具确认：把确认结果发送给主机并本地更新状态。
        if (liveConnected && req.toolCallId != null) {
            val toolCallId = req.toolCallId
            val turnId = chat.turns.lastOrNull { t ->
                t.parts.any { it is ResponsePart.Tool && it.toolCall.id == toolCallId }
            }?.id ?: chat.activeTurn?.id
            scope.launch {
                runCatching {
                    if (turnId != null) {
                        live?.confirm(chat.id, turnId, toolCallId, !denied, optionId, editedToolInput = editedToolInput)
                    }
                }
            }
            jobs[sessionId]?.cancel()
            jobs.remove(sessionId)
            resolvePendingLocally(sessionId, chat.id, req, resolved, denied)
            return
        }
        // 本地模式：读取待审批工具关联的文件变更并启动后续回复。
        val approvalFiles: List<ChangedFile> = chat.turns.flatMap { it.parts }
            .filterIsInstance<ResponsePart.Tool>()
            .firstOrNull { it.toolCall.id == req.toolCallId }
            ?.toolCall?.edits ?: emptyList()

        jobs[sessionId]?.cancel()
        jobs.remove(sessionId)

        resolvePendingLocally(sessionId, chat.id, req, resolved, denied)
        val turn = chat.activeTurn ?: return
        if (turn == null) {
            updateSession(sessionId) { it.copy(status = SessionStatus.Idle) }
            return
        }
        jobs[sessionId] = scope.launch {
            try {
                delay(650)
                val mdId = newId("md")
                addPart(sessionId, chat.id, turn.id, ResponsePart.Markdown(mdId, ""))
                val message = if (denied) {
                    "Understood, I won't make that change. Let me know how you'd like to proceed."
                } else {
                    "Approved. I'm applying the change and running the tests now."
                }
                streamText(sessionId, chat.id, turn.id, mdId, message)
                val files = if (denied) emptyList() else approvalFiles.ifEmpty { emptyList() }
                if (files.isNotEmpty()) {
                    addPart(sessionId, chat.id, turn.id, ResponsePart.Changes(newId("chg"), files))
                }
                delay(550)
                completeTurn(sessionId, chat.id, turn.id, files, session.title, now() - 700)
            } catch (e: CancellationException) {
                throw e
            } catch (t: Throwable) {
                updateTurn(sessionId, chat.id, turn.id) {
                    it.copy(state = TurnState.Error, parts = it.parts + ResponsePart.Error(newId("err"), t.message ?: "Failed"))
                }
                updateSession(sessionId) { it.copy(status = SessionStatus.Failed) }
            }
        }
    }

    /** 提交聊天输入回答（转交 [submitChatInput]）。 */
    fun completeInput(sessionId: String, answers: Map<String, String>) {
        submitChatInput(sessionId, answers)
    }

    /** 确认工具调用：在线时通知主机并更新本地状态，本地则转为响应输入请求。 */
    fun confirmToolCall(sessionId: String, toolCallId: String, approved: Boolean, optionId: String? = null) {
        val session = state.sessions.firstOrNull { it.id == sessionId } ?: return
        val chat = activeChat(session) ?: return
        val req = chat.pendingInput
        val selected = optionId
            ?: req?.options?.firstOrNull { if (approved) it.kind != "deny" else it.kind == "deny" }?.id
            ?: if (approved) "allow" else "deny"
        // 在线模式：通知主机确认结果并更新工具与询问片段状态。
        if (liveConnected) {
            val turnId = chat.turns.lastOrNull { t ->
                t.parts.any { it is ResponsePart.Tool && it.toolCall.id == toolCallId }
            }?.id ?: chat.activeTurn?.id
            scope.launch {
                runCatching {
                    if (turnId != null) {
                        live?.confirm(chat.id, turnId, toolCallId, approved, selected)
                    }
                }
            }
            jobs[sessionId]?.cancel()
            jobs.remove(sessionId)
            val resolved = req?.copy(
                resolved = true,
                answeredOptionId = selected,
                resolvedOutcome = if (approved) "accepted" else "refused",
            )
            updateChat(sessionId, chat.id) { c ->
                c.copy(
                    pendingInput = if (req?.toolCallId == toolCallId) null else c.pendingInput,
                    turns = c.turns.map { t ->
                        t.copy(parts = t.parts.map { p ->
                            when (p) {
                                is ResponsePart.Ask -> if (resolved != null && p.request.id == resolved.id) p.copy(request = resolved) else p
                                is ResponsePart.Tool -> if (p.toolCall.id == toolCallId) {
                                    p.copy(
                                        toolCall = p.toolCall.copy(
                                            status = if (approved) ToolStatus.Completed else ToolStatus.Denied,
                                            confirmed = approved,
                                            success = approved,
                                            result = if (approved) "Approved" else "Denied",
                                            pastTenseMessage = if (approved) "Applied" else "Denied",
                                        ),
                                    )
                                } else p
                                else -> p
                            }
                        })
                    },
                )
            }
            return
        }
        // 本地模式：若是当前待处理输入则走通用响应流程，否则只更新工具调用状态。
        if (req?.toolCallId == toolCallId) {
            respondInput(sessionId, selected)
            return
        }
        updateChat(sessionId, chat.id) { c ->
            c.copy(turns = c.turns.map { t ->
                t.copy(parts = t.parts.map { p ->
                    if (p is ResponsePart.Tool && p.toolCall.id == toolCallId) {
                        p.copy(
                            toolCall = p.toolCall.copy(
                                status = if (approved) ToolStatus.Completed else ToolStatus.Denied,
                                confirmed = approved,
                                success = approved,
                            ),
                        )
                    } else p
                })
            })
        }
    }

    /** 提交聊天输入表单答案：更新状态、通知主机或在本地模拟后续回复。 */
    fun submitChatInput(sessionId: String, answers: Map<String, String>, notes: Map<String, String> = emptyMap()) {
        val session = state.sessions.firstOrNull { it.id == sessionId } ?: return
        val chat = activeChat(session) ?: return
        val req = chat.pendingInput ?: return
        if (req.resolved) return
        val resolved = req.copy(
            resolved = true,
            answers = answers,
            resolvedOutcome = "accepted",
            answeredOptionId = answers.values.firstOrNull(),
        )
        jobs[sessionId]?.cancel()
        jobs.remove(sessionId)
        updateChat(sessionId, chat.id) { c ->
            c.copy(
                pendingInput = null,
                turns = c.turns.map { t ->
                    t.copy(parts = t.parts.map { p ->
                        if (p is ResponsePart.Ask && p.request.id == req.id) p.copy(request = resolved) else p
                    })
                },
            )
        }
        updateSession(sessionId) { it.copy(status = SessionStatus.Running, updatedAt = now()) }
        if (liveConnected) {
            scope.launch { runCatching { live?.completeInput(chat.id, req.id, answers, notes = notes) } }
            return
        }
        val turn = chat.activeTurn ?: return
        jobs[sessionId] = scope.launch {
            try {
                delay(650)
                val choice = answers.values.firstOrNull().orEmpty()
                val mdId = newId("md")
                addPart(sessionId, chat.id, turn.id, ResponsePart.Markdown(mdId, ""))
                val message = when {
                    choice.contains("Background", ignoreCase = true) ->
                        "Got it — I'll migrate legacy sessions in a background job and keep the hot path read-only."
                    choice.contains("read", ignoreCase = true) ->
                        "Got it — I'll migrate legacy sessions on read and remove the duplicated cache lookup."
                    choice.isBlank() -> "Thanks. I'll continue with the change."
                    else -> "Got it — I'll go with \"$choice\" and continue with the change."
                }
                streamText(sessionId, chat.id, turn.id, mdId, message)
                val files = seededStoreFiles()
                delay(400)
                addPart(sessionId, chat.id, turn.id, ResponsePart.Changes(newId("chg"), files))
                delay(450)
                completeTurn(sessionId, chat.id, turn.id, files, session.title, now() - 800)
            } catch (e: CancellationException) {
                throw e
            } catch (t: Throwable) {
                updateTurn(sessionId, chat.id, turn.id) {
                    it.copy(state = TurnState.Error, parts = it.parts + ResponsePart.Error(newId("err"), t.message ?: "Failed"))
                }
                updateSession(sessionId) { it.copy(status = SessionStatus.Failed) }
            }
        }
    }

    // ---------------------------------------------------------------------
    // 队列
    // ---------------------------------------------------------------------

    /** 补发所有会话中未发送的排队消息。 */
    private fun flushAllQueued() {
        state.sessions.forEach { session ->
            val chat = activeChat(session) ?: return@forEach
            if (chat.queued.isNotEmpty()) flushQueued(session.id)
        }
    }

    /** 在线时循环补发指定会话的排队消息，直到发送失败或队列清空。 */
    fun flushQueued(sessionId: String) {
        if (!liveConnected || live == null) return
        if (!flushingSessions.add(sessionId)) return
        scope.launch {
            try {
                while (liveConnected) {
                    val session = state.sessions.firstOrNull { it.id == sessionId } ?: break
                    val chat = activeChat(session) ?: break
                    val next = chat.queued.firstOrNull() ?: break
                    val client = live ?: break
                    val encoded = encodeAttachments(next.attachments)
                    val sent = runCatching { client.sendMessage(sessionId, next.text, encoded) }.isSuccess
                    if (!sent) break
                    updateChat(sessionId, chat.id) { c ->
                        c.copy(queued = c.queued.filterNot { it.id == next.id })
                    }
                    runCatching { client.removePendingMessage(sessionId, next.id) }
                    persist()
                }
            } finally {
                flushingSessions.remove(sessionId)
            }
        }
    }

    /** 立即发送指定排队消息：取消当前轮次、移出队列并开始新轮次。 */
    fun sendQueuedNow(sessionId: String, messageId: String) {
        val session = state.sessions.firstOrNull { it.id == sessionId } ?: return
        val chat = activeChat(session) ?: return
        val message = chat.queued.firstOrNull { it.id == messageId } ?: return
        jobs[sessionId]?.cancel()
        jobs.remove(sessionId)
        val active = chat.activeTurn
        if (active != null) {
            updateTurn(sessionId, chat.id, active.id) {
                it.copy(state = TurnState.Cancelled, durationMs = (now() - it.startedAt).coerceAtLeast(0))
            }
        }
        updateChat(sessionId, chat.id) { it.copy(queued = it.queued.filterNot { q -> q.id == messageId }, pendingInput = null) }
        updateSession(sessionId) { it.copy(queuePaused = false, queuePauseReason = null) }
        state = state.copy(sheet = null)
        persist()
        startNewTurn(sessionId, chat.id, message.text, message.attachments)
    }

    /** 删除指定排队消息并关闭弹层/对话框。 */
    fun removeQueued(sessionId: String, messageId: String) {
        updateChat(sessionId, null) { c -> c.copy(queued = c.queued.filterNot { it.id == messageId }) }
        if (liveConnected) scope.launch { runCatching { live?.removePendingMessage(sessionId, messageId) } }
        state = state.copy(sheet = null, dialog = null)
        persist()
    }

    /** 在队列中上移或下移指定消息。 */
    fun moveQueued(sessionId: String, messageId: String, delta: Int) {
        updateChat(sessionId, null) { c ->
            val index = c.queued.indexOfFirst { it.id == messageId }
            if (index < 0) return@updateChat c
            val target = (index + delta).coerceIn(0, c.queued.lastIndex)
            if (target == index) return@updateChat c
            val mutable = c.queued.toMutableList()
            val item = mutable.removeAt(index)
            mutable.add(target, item)
            c.copy(queued = mutable)
        }
        // 在线时把新的顺序同步给服务端，触发 chat/queuedMessagesReordered 事件。
        if (liveConnected) {
            val order = state.sessions.firstOrNull { it.id == sessionId }?.let { activeChat(it) }?.queued?.map { it.id }.orEmpty()
            scope.launch { runCatching { live?.reorderQueue(sessionId, order) } }
        }
        persist()
    }

    /** 清空指定会话的队列并恢复队列状态。 */
    fun clearQueue(sessionId: String) {
        val pendingIds = state.sessions.firstOrNull { it.id == sessionId }?.let { activeChat(it) }?.queued?.map { it.id }.orEmpty()
        updateChat(sessionId, null) { it.copy(queued = emptyList()) }
        if (liveConnected && pendingIds.isNotEmpty()) {
            scope.launch { pendingIds.forEach { id -> runCatching { live?.removePendingMessage(sessionId, id) } } }
        }
        updateSession(sessionId) { it.copy(queuePaused = false, queuePauseReason = null) }
        state = state.copy(dialog = null, sheet = null)
        persist()
    }

    /** 暂停或恢复队列；恢复时尝试发送下一条排队消息。 */
    fun setQueuePaused(sessionId: String, paused: Boolean) {
        val session = state.sessions.firstOrNull { it.id == sessionId } ?: return
        updateSession(sessionId) {
            it.copy(
                queuePaused = paused,
                queuePauseReason = if (paused) "paused_by_user" else null,
            )
        }
        updateChat(sessionId, null) { it.copy(queuePaused = paused) }
        if (!paused) deliverNextQueued(sessionId)
    }

    /** 编辑指定排队消息的文本并关闭对话框/弹层。 */
    fun editQueuedMessage(sessionId: String, messageId: String, text: String) {
        val trimmed = text.trim()
        if (trimmed.isEmpty()) return
        updateChat(sessionId, null) { c ->
            c.copy(queued = c.queued.map { if (it.id == messageId) it.copy(text = trimmed) else it })
        }
        state = state.copy(dialog = null, sheet = null)
        persist()
    }

    // ---------------------------------------------------------------------
    // 配对 / 主机
    // ---------------------------------------------------------------------

    /** 启动配对流程：申请配对码并轮询状态，失败时进入模拟配对。 */
    fun startPairing(hostId: String? = null) {
        val host = hostId?.let { id -> state.discoveredHosts.firstOrNull { it.id == id } }
            ?: state.discoveredHosts.firstOrNull { it.online }
            ?: state.discoveredHosts.firstOrNull()
            ?: com.barezen.tnt.model.DiscoveredHost("host-generic", "TNT Host", "MYCOMPUTER", emptyList(), true, "desktop")
        pairingJob?.cancel()
        // 重试时立即把弹层切到请求中状态，避免继续显示旧的配对码与倒计时。
        state.pairing?.let { current -> state = state.copy(pairing = current.copy(status = "starting")) }
        // 异步申请配对码；请求失败时使用模拟配对。
        pairingJob = scope.launch {
            val code = runCatching {
                ensureDeviceRegistered()
                pairingClient.requestPairingCode(hostId = hostId)
            }.getOrNull()
            if (code == null) {
                simulatedPairing(host, hostId)
                return@launch
            }
            val started = now()
            val ttl = (code.expiresInSeconds.takeIf { it > 0 } ?: 300).toLong() * 1000L
            state = state.copy(
                sheet = TntSheet.Pairing(host.id, host.ideName, host.icon, code.code, started),
                pairing = PairingRuntimeState(
                    hostId = host.id,
                    hostName = host.ideName,
                    hostIcon = host.icon,
                    code = code.code,
                    startedAt = started,
                    expiresAt = started + ttl,
                    status = "waiting",
                ),
            )
            // 轮询配对状态直到成功、被拒绝或超时。
            val deadline = started + ttl
            while (true) {
                delay(2000)
                val current = state.pairing
                if (current == null || current.code != code.code) return@launch
                if (now() >= deadline) {
                    pairingTimedOut(hostId)
                    return@launch
                }
                val status = runCatching { pairingClient.pairingStatus(code.code) }.getOrNull() ?: continue
                when (status.phase) {
                    PairingPhase.Paired -> {
                        completePairing(host, status.machineId, status.ideInstanceId, status.hostPublicKey)
                        return@launch
                    }
                    PairingPhase.Rejected -> {
                        // 拒绝结果保留在配对弹层内展示，由用户选择重试或关闭。
                        state = state.copy(pairing = state.pairing?.copy(status = "rejected"))
                        return@launch
                    }
                    PairingPhase.Expired -> {
                        pairingTimedOut(hostId)
                        return@launch
                    }
                    else -> Unit
                }
            }
        }
    }

    /** 确保设备已注册：首次调用时注册并缓存设备 ID。 */
    private suspend fun ensureDeviceRegistered(): String {
        deviceId?.let { return it }
        val id = pairingClient.registerDevice(
            installationKey = installationId,
            platform = "android",
            displayName = "${Build.MANUFACTURER} ${Build.MODEL}".trim().ifBlank { "Android phone" },
            model = Build.MODEL.orEmpty().ifBlank { "Android" },
        )
        deviceId = id
        prefs.edit().putString("device_id", id).apply()
        return id
    }

    /** 离线模拟配对：生成配对码并在短暂等待后进入超时提示。 */
    /** 处理扫码得到的配对码（支持 tnt://pair?code=... 链接或纯码），成功后直接登记主机。 */
    fun submitScannedPairingCode(raw: String) {
        val code = extractPairingCode(raw) ?: run {
            showSnackbar("Invalid pairing code")
            return
        }
        val host = state.discoveredHosts.firstOrNull { it.online }
            ?: state.discoveredHosts.firstOrNull()
        val hostName = host?.ideName ?: "TNT Host"
        val hostIcon = host?.icon ?: "desktop"
        val hostId = host?.id ?: "host-scanned"
        val started = now()
        pairingJob?.cancel()
        state = state.copy(
            sheet = TntSheet.Pairing(hostId, hostName, hostIcon, code, started),
            pairing = PairingRuntimeState(
                hostId = hostId,
                hostName = hostName,
                hostIcon = hostIcon,
                code = code,
                startedAt = started,
                expiresAt = started + 5 * 60 * 1000,
                status = "waiting",
            ),
        )
        pairingJob = scope.launch {
            val ok = runCatching {
                val id = ensureDeviceRegistered()
                pairingClient.claimPairing(
                    code = code,
                    deviceId = id,
                    displayName = "${Build.MANUFACTURER} ${Build.MODEL}".trim().ifBlank { "Android phone" },
                )
            }.getOrDefault(false)
            if (ok) {
                val paired = PairedHost(
                    id = "host-" + code.lowercase(),
                    name = hostName,
                    ideName = hostName,
                    machineName = hostName,
                    pairedAt = now(),
                    icon = hostIcon,
                )
                state = state.copy(
                    hosts = listOf(paired) + state.hosts.filterNot { it.id == paired.id },
                    sheet = null,
                    pairing = null,
                )
                showSnackbar("Paired with $hostName")
            } else {
                state = state.copy(pairing = state.pairing?.copy(status = "expired"))
                showSnackbar("Pairing code is invalid or expired")
            }
        }
    }

    /** 从二维码内容中解析配对码：既支持 tnt://pair?code=XXX，也支持纯码文本。 */
    private fun extractPairingCode(raw: String): String? {
        val text = raw.trim()
        if (text.isEmpty()) return null
        val fromUrl = Regex("[?&]code=([^&]+)").find(text)?.groupValues?.getOrNull(1)
        val code = (fromUrl ?: text).uppercase().filter { it.isLetterOrDigit() }
        return code.takeIf { it.length >= 4 }
    }

    private suspend fun simulatedPairing(host: DiscoveredHost, hostId: String?) {
        val seed = ((System.currentTimeMillis() / 1000) % 900000 + 100000).toInt()
        val code = "${seed / 1000} ${(seed % 1000).toString().padStart(3, '0')}"
        val started = now()
        state = state.copy(
            sheet = TntSheet.Pairing(host.id, host.ideName, host.icon, code, started),
            pairing = PairingRuntimeState(
                hostId = host.id,
                hostName = host.ideName,
                hostIcon = host.icon,
                code = code,
                startedAt = started,
                expiresAt = started + 5 * 60 * 1000,
                status = "waiting",
            ),
        )
        delay(4200)
        val current = state.pairing
        if (current != null && current.code == code) {
            // 模拟配对超时：在弹层内切换为已过期状态，等待用户重试或关闭。
            state = state.copy(pairing = current.copy(status = "expired"))
        }
    }

    /** 完成配对：创建连接请求、保存主机并提示成功。 */
    private suspend fun completePairing(
        host: DiscoveredHost,
        machineId: String?,
        ideInstanceId: String?,
        hostPublicKey: String? = null,
    ) {
        val machine = machineId ?: host.id.substringBefore("::").ifBlank { host.id }
        val ide = ideInstanceId
            ?: host.id.takeIf { it.contains("::") }?.substringAfter("::").orEmpty()
        if (machine.isNotBlank() && ide.isNotBlank()) {
            runCatching { pairingClient.createConnectRequest(machine, ide, ensureDeviceRegistered()) }
        }
        val paired = PairedHost(
            id = if (ide.isNotBlank()) "$machine::$ide" else host.id,
            name = host.ideName,
            ideName = host.ideName,
            machineName = host.machineName,
            projects = host.projects,
            online = host.online,
            lastSeenAt = now(),
            pairedAt = now(),
            icon = host.icon,
            hostPublicKey = hostPublicKey,
        )
        state = state.copy(
            hosts = listOf(paired) + state.hosts.filterNot { it.id == paired.id },
            sheet = null,
            pairing = null,
            tab = if (state.currentRoute is Route.Home) TntTab.Remote else state.tab,
        )
        persistPairedHosts(listOf(paired) + loadPairedHosts().filterNot { it.id == paired.id })
        showSnackbar("Paired with ${host.machineName}")
    }

    /** 处理配对超时：在配对弹层内切换为已过期状态，等待用户重试或关闭。 */
    private fun pairingTimedOut(hostId: String?) {
        val current = state.pairing ?: return
        state = state.copy(pairing = current.copy(status = "expired"))
    }

    /** 刷新可发现主机与连接请求，并合并到已配对主机列表。 */
    private suspend fun refreshHosts() {
        val machines = runCatching { pairingClient.listMachines() }.getOrNull() ?: return
        val discovered = machines.flatMap { machine ->
            val ides = machine.ides.ifEmpty {
                listOf(com.barezen.tnt.protocol.PairingIde("", "IDE", emptyList(), machine.online))
            }
            ides.map { ide ->
                DiscoveredHost(
                    id = "${machine.machineId}::${ide.ideInstanceId}",
                    ideName = ide.name,
                    machineName = machine.name,
                    projects = ide.projects,
                    online = machine.online && ide.online,
                    icon = "desktop",
                )
            }
        }
        val requests = runCatching { pairingClient.listConnectRequests() }.getOrNull().orEmpty()
        // 连接请求不带主机公钥，合并本地已配对记录中的公钥。
        val storedById = loadPairedHosts().associateBy { it.id }
        val apiHosts = requests.mapNotNull { req ->
            if (req.machineId.isBlank()) return@mapNotNull null
            val machine = machines.firstOrNull { it.machineId == req.machineId }
            val ide = machine?.ides?.firstOrNull { it.ideInstanceId == req.ideInstanceId }
                ?: machine?.ides?.firstOrNull()
            PairedHost(
                id = "${req.machineId}::${req.ideInstanceId}",
                name = machine?.name ?: req.machineId,
                ideName = ide?.name ?: req.ideInstanceId.ifBlank { "IDE" },
                platform = machine?.platform ?: "linux",
                machineName = machine?.name ?: req.machineId,
                projects = ide?.projects.orEmpty(),
                online = machine?.online ?: true,
                lastSeenAt = now(),
                pairedAt = now(),
                icon = "desktop",
                hostPublicKey = storedById["${req.machineId}::${req.ideInstanceId}"]?.hostPublicKey,
            )
        }
        val mergedHosts = (apiHosts + loadPairedHosts()).distinctBy { it.id }
        // 服务器暂无设备时保留本地演示设备（三个不同系统），避免下拉框为空。
        val finalHosts = mergedHosts.ifEmpty { state.hosts.ifEmpty { DemoData.pairedHosts } }
        state = state.copy(discoveredHosts = discovered, hosts = finalHosts)
    }

    /** 从偏好存储中解析已配对主机列表。 */
    private fun loadPairedHosts(): List<PairedHost> {
        val raw = prefs.getString("paired_hosts", null) ?: return emptyList()
        if (raw.isBlank()) return emptyList()
        return raw.split("\n").mapNotNull { line ->
            val p = line.split("|")
            if (p.size < 5) return@mapNotNull null
            PairedHost(
                id = p[0],
                name = p[1],
                ideName = p[2],
                platform = p[3],
                machineName = p[4],
                projects = p.getOrNull(5)?.split(";")?.filter { it.isNotBlank() }.orEmpty(),
                online = true,
                lastSeenAt = p.getOrNull(6)?.toLongOrNull() ?: 0L,
                pairedAt = p.getOrNull(7)?.toLongOrNull() ?: 0L,
                icon = p.getOrNull(8)?.ifBlank { null } ?: "desktop",
                hostPublicKey = p.getOrNull(9)?.ifBlank { null },
            )
        }
    }

    /** 把已配对主机列表序列化写入偏好存储。 */
    private fun persistPairedHosts(hosts: List<PairedHost>) {
        val encoded = hosts.joinToString("\n") { h ->
            listOf(
                h.id, h.name, h.ideName, h.platform, h.machineName,
                h.projects.joinToString(";"), h.lastSeenAt.toString(), h.pairedAt.toString(), h.icon,
                h.hostPublicKey.orEmpty(),
            ).joinToString("|")
        }
        prefs.edit().putString("paired_hosts", encoded).apply()
    }

    /** 取消配对任务并清除运行时配对状态。 */
    private fun cancelPairingInternal() {
        pairingJob?.cancel()
        pairingJob = null
        state = state.copy(pairing = null)
    }

    /** 取消配对并关闭配对弹层。 */
    fun cancelPairing() {
        cancelPairingInternal()
        state = state.copy(sheet = null)
    }

    /** 忘记指定主机并从持久化列表中移除。 */
    private fun forgetHost(hostId: String) {
        state = state.copy(hosts = state.hosts.filterNot { it.id == hostId }, dialog = null)
        persistPairedHosts(loadPairedHosts().filterNot { it.id == hostId })
        showSnackbar("Host forgotten")
    }

    /** 重置全部配对：清空主机列表与持久化数据。 */
    private fun resetPairings() {
        state = state.copy(hosts = emptyList(), dialog = null)
        prefs.edit().remove("paired_hosts").apply()
        showSnackbar("All pairings reset")
    }

    /** 打开添加远程主机：回到主页并切到远程标签。 */
    fun openAddRemote() {
        state = state.copy(routes = listOf(Route.Home), tab = TntTab.Remote, sheet = null, dialog = null)
    }

    /** 手动刷新：重新拉取主机并短暂显示刷新状态。 */
    fun refresh() {
        state = state.copy(refreshing = true)
        scope.launch {
            runCatching { refreshHosts() }
            delay(900)
            state = state.copy(refreshing = false)
        }
    }

    // ---------------------------------------------------------------------
    // 辅助函数
    // ---------------------------------------------------------------------

    /** 从提示词中提取前几个词作为搜索关键词。 */
    private fun keywordOf(prompt: String): String {
        val words = prompt.replace(Regex("[`\"\\n\\r]"), " ").split(Regex("\\s+")).filter { it.isNotBlank() }
        val picked = words.take(4).joinToString(" ")
        return if (picked.isBlank()) "project" else picked.take(28).trim()
    }

    /** 根据提示词生成提交信息。 */
    private fun commitMessage(prompt: String): String {
        val t = prompt.replace(Regex("\\s+"), " ").trim()
        if (t.isEmpty()) return "Apply agent changes"
        return t.take(60).replaceFirstChar { it.uppercase() }
    }

    /** 生成 7 位伪随机短哈希。 */
    private fun shortHash(input: String): String {
        val h = (input.hashCode() * 2654435761L) and 0xFFFFFFF
        return h.toString(16).padStart(7, '0').take(7)
    }

    /** 合并文件变更列表：同路径累加增删行数。 */
    private fun mergeFiles(existing: List<ChangedFile>, incoming: List<ChangedFile>): List<ChangedFile> {
        val map = LinkedHashMap<String, ChangedFile>()
        existing.forEach { map[it.path] = it }
        incoming.forEach { file ->
            val old = map[file.path]
            map[file.path] = if (old != null) {
                file.copy(added = (old.added ?: 0) + (file.added ?: 0), removed = (old.removed ?: 0) + (file.removed ?: 0))
            } else file
        }
        return map.values.toList()
    }

    /** 生成模拟回复使用的示例文件变更。 */
    private fun responseFiles(prompt: String): List<ChangedFile> {
        val handlerDiff = listOf(
            DiffLine(DiffKind.Hunk, "@@ -38,7 +38,12 @@ fun handle(input: Input): Result {", null, null),
            DiffLine(DiffKind.Context, "    val parsed = parse(input)", 38, 38),
            DiffLine(DiffKind.Removed, "    return service.run(parsed)", 39, null),
            DiffLine(DiffKind.Added, "    return runCatching { service.run(parsed) }", null, 39),
            DiffLine(DiffKind.Added, "        .onFailure { log.warn(\"handle failed\", it) }", null, 40),
            DiffLine(DiffKind.Context, "}", 40, 41),
        )
        val testDiff = listOf(
            DiffLine(DiffKind.Hunk, "@@ -10,6 +10,12 @@ class HandlerTest {", null, null),
            DiffLine(DiffKind.Context, "    @Test", 10, 10),
            DiffLine(DiffKind.Context, "    fun `handles valid input`() {", 11, 11),
            DiffLine(DiffKind.Added, "        val result = handle(Input(\"ok\"))", null, 12),
            DiffLine(DiffKind.Added, "        assertTrue(result.isSuccess)", null, 13),
            DiffLine(DiffKind.Context, "    }", 12, 14),
            DiffLine(DiffKind.Context, "}", 13, 15),
        )
        return listOf(
            ChangedFile("src/main/kotlin/app/Handler.kt", 8, 2, "modified", handlerDiff),
            ChangedFile("src/test/kotlin/app/HandlerTest.kt", 6, 0, "modified", testDiff),
        )
    }

    /** 生成输入回答后模拟使用的示例文件变更。 */
    private fun seededStoreFiles(): List<ChangedFile> {
        val storeDiff = listOf(
            DiffLine(DiffKind.Hunk, "@@ -18,7 +18,15 @@ class SessionStore(", null, null),
            DiffLine(DiffKind.Context, "    fun load(id: SessionId): Session? {", 18, 18),
            DiffLine(DiffKind.Removed, "        return cache[id] ?: db.load(id)", 19, null),
            DiffLine(DiffKind.Added, "        val cached = cache[id]", null, 19),
            DiffLine(DiffKind.Added, "        if (cached != null) {", null, 20),
            DiffLine(DiffKind.Added, "            db.save(cached)", null, 21),
            DiffLine(DiffKind.Added, "            cache.remove(id)", null, 22),
            DiffLine(DiffKind.Added, "        }", null, 23),
            DiffLine(DiffKind.Added, "        return cached ?: db.load(id)", null, 24),
            DiffLine(DiffKind.Context, "    }", 20, 25),
        )
        val testDiff = listOf(
            DiffLine(DiffKind.Hunk, "@@ -30,6 +30,14 @@ class SessionStoreTest {", null, null),
            DiffLine(DiffKind.Context, "    @Test", 30, 30),
            DiffLine(DiffKind.Context, "    fun `loads legacy session`() {", 31, 31),
            DiffLine(DiffKind.Added, "        cache.put(sessionId, legacySession)", null, 32),
            DiffLine(DiffKind.Added, "        val loaded = store.load(sessionId)", null, 33),
            DiffLine(DiffKind.Added, "        assertEquals(legacySession, loaded)", null, 34),
            DiffLine(DiffKind.Context, "    }", 32, 35),
        )
        return listOf(
            ChangedFile("src/main/kotlin/session/SessionStore.kt", 12, 6, "modified", storeDiff),
            ChangedFile("src/test/kotlin/session/SessionStoreTest.kt", 8, 0, "modified", testDiff),
        )
    }

    /** 按列表选项过滤会话（是否包含归档与状态）。 */
    fun applyFilters(sessions: List<Session>, includeArchived: Boolean = false): List<Session> {
        val o = state.listOptions
        return sessions.filter { s ->
            if (s.archived && !(includeArchived || o.showArchived)) return@filter false
            if (s.status !in o.visibleStatuses && s.archived) return@filter false
            true
        }
    }

    /** 获取会话对应的模型信息。 */
    fun modelFor(session: Session): com.barezen.tnt.model.AgentModel? = agentModel(session)

    /** 获取会话对应的智能体信息。 */
    fun agentFor(session: Session): com.barezen.tnt.model.AgentInfo? =
        state.agents.firstOrNull { it.id == session.agentId }

    /** 设置指定会话的未读状态。 */
    fun setUnread(sessionId: String, unread: Boolean) {
        updateSession(sessionId) { it.copy(unread = unread) }
    }

    /** 把所有会话标记为已读。 */
    fun markAllRead() {
        state = state.copy(sessions = state.sessions.map { it.copy(unread = false) })
    }

    /** 从菜单切换会话的归档状态。 */
    fun archiveFromMenu(sessionId: String) {
        val session = state.sessions.firstOrNull { it.id == sessionId } ?: return
        setArchived(sessionId, !session.archived)
    }

    /** 打开弹层，并在配置弹层中直接定位到指定分页。 */
    fun openSheetWithPage(sheet: TntSheet, page: ConfigurePage? = null) {
        state = state.copy(sheet = if (sheet is TntSheet.Configure && page != null) sheet.copy(page = page) else sheet)
    }

    /** 处理通知点击深链：把目标会话（或聊天 ID）对应的聊天页压入路由栈。 */
    fun openChatFromNotification(sessionId: String) {
        val target = sessionId.trim()
        if (target.isEmpty()) return
        // 优先按会话 ID 匹配，其次兼容聊天 ID
        val resolved = state.sessions.firstOrNull { it.id == target || it.activeChat?.id == target }?.id ?: target
        state = state.copy(
            routes = listOf(Route.Home, Route.Chat(resolved)),
            sheet = null,
            dialog = null,
            searchActive = false,
        )
    }

    // ---------------------------------------------------------------------
    // 子代理（ACP 子会话）事件处理
    // ---------------------------------------------------------------------

    /** 处理带 subagent 字段的事件，更新对应子代理的只读对话记录。 */
    private fun handleSubagentEvent(event: String, p: JsonObject, subId: String): Boolean {
        val sessionId = chatIdFrom(p) ?: return true
        val turnId = p["turnId"]?.jsonPrimitive?.contentOrNull ?: "${subId}-turn"
        when (event) {
            "chat/responsePart" -> {
                val part = p["part"] as? JsonObject ?: return true
                val kind = part["kind"]?.jsonPrimitive?.contentOrNull ?: return true
                val partId = part["id"]?.jsonPrimitive?.contentOrNull ?: return true
                if (kind == "toolCall") {
                    val tc = part["toolCall"] as? JsonObject ?: return true
                    val toolId = tc["toolCallId"]?.jsonPrimitive?.contentOrNull ?: partId
                    val toolName = tc["toolName"]?.jsonPrimitive?.contentOrNull ?: "tool"
                    val displayName = tc["displayName"]?.jsonPrimitive?.contentOrNull ?: toolName
                    val call = ToolCall(
                        id = toolId,
                        toolName = toolName,
                        displayName = displayName,
                        invocationMessage = tc["invocationMessage"]?.jsonPrimitive?.contentOrNull ?: displayName,
                        status = ToolStatus.Running,
                    )
                    mutateSubagent(sessionId, subId) { sub ->
                        val turns = upsertSubagentTurn(sub, turnId) { turn ->
                            val parts = turn.parts.filterNot { it.id == partId } + ResponsePart.Tool(partId, call)
                            turn.copy(parts = parts)
                        }
                        sub.copy(turns = turns)
                    }
                } else if (kind == "plan" || kind == "markdown") {
                    // 计划和 Markdown 的实际内容由后续 delta / plan 事件补充。
                }
            }
            "chat/delta" -> {
                val content = p["content"]?.jsonPrimitive?.contentOrNull ?: return true
                val partId = p["partId"]?.jsonPrimitive?.contentOrNull ?: "$turnId-part-1"
                mutateSubagent(sessionId, subId) { sub ->
                    val turns = upsertSubagentTurn(sub, turnId) { turn ->
                        val idx = turn.parts.indexOfFirst { it.id == partId }
                        val parts = turn.parts.toMutableList()
                        if (idx >= 0) {
                            val existing = (parts[idx] as? ResponsePart.Markdown)?.content ?: ""
                            parts[idx] = ResponsePart.Markdown(partId, existing + content)
                        } else {
                            parts.add(ResponsePart.Markdown(partId, content))
                        }
                        turn.copy(parts = parts)
                    }
                    sub.copy(turns = turns)
                }
            }
            "chat/reasoning" -> {
                val content = p["content"]?.jsonPrimitive?.contentOrNull ?: return true
                val partId = p["partId"]?.jsonPrimitive?.contentOrNull ?: "$turnId-reasoning"
                mutateSubagent(sessionId, subId) { sub ->
                    val turns = upsertSubagentTurn(sub, turnId) { turn ->
                        val idx = turn.parts.indexOfFirst { it.id == partId }
                        val parts = turn.parts.toMutableList()
                        if (idx >= 0) {
                            val existing = (parts[idx] as? ResponsePart.Reasoning)?.content ?: ""
                            parts[idx] = ResponsePart.Reasoning(partId, existing + content)
                        } else {
                            parts.add(ResponsePart.Reasoning(partId, content))
                        }
                        turn.copy(parts = parts)
                    }
                    sub.copy(turns = turns)
                }
            }
            "chat/subagentUpdate" -> {
                val sub = p["subagent"] as? JsonObject ?: return true
                val status = sub["status"]?.jsonPrimitive?.contentOrNull ?: return true
                mutateSubagent(sessionId, subId) { it.copy(status = status) }
            }
            else -> return true
        }
        return true
    }

    /** 在子代理中按 turnId 查找或创建对话轮次并应用变更。 */
    private fun upsertSubagentTurn(sub: Subagent, turnId: String, transform: (Turn) -> Turn): List<Turn> {
        val existing = sub.turns.firstOrNull { it.id == turnId }
        val base = existing ?: Turn(id = turnId, userMessage = null, startedAt = now())
        val next = transform(base)
        return if (existing == null) sub.turns + next else sub.turns.map { if (it.id == turnId) next else it }
    }

    /** 更新当前会话某条子代理记录；不存在时创建。 */
    private fun mutateSubagent(sessionId: String, subId: String, transform: (Subagent) -> Subagent): Boolean {
        var chatFound = false
        updateSession(sessionId) { s ->
            val chat = s.activeChat ?: s.chats.firstOrNull() ?: return@updateSession s
            chatFound = true
            val existing = chat.subagents.firstOrNull { it.id == subId }
            val next = transform(existing ?: Subagent(id = subId))
            val list = if (existing == null) chat.subagents + next else chat.subagents.map { if (it.id == subId) next else it }
            s.copy(chats = s.chats.map { if (it.id == chat.id) chat.copy(subagents = list) else it })
        }
        return chatFound
    }


    /** 进程级共享状态与常量。 */
    companion object {
        // 进程级在线标记：前台实时连接可用时由 TntStore 自己刷新队列，Worker 不再重复补发
        @Volatile
        internal var foregroundLiveConnected: Boolean = false
    }
}

// 解析服务端返回的附件描述数组，转换为本地 Attachment 模型。
private fun parseWireAttachments(el: JsonElement?): List<Attachment> {
    val arr = el as? JsonArray ?: return emptyList()
    return arr.mapNotNull { item ->
        val o = item as? JsonObject ?: return@mapNotNull null
        val id = o["id"]?.jsonPrimitive?.contentOrNull
            ?: o["sha256"]?.jsonPrimitive?.contentOrNull
            ?: return@mapNotNull null
        val name = o["name"]?.jsonPrimitive?.contentOrNull ?: "attachment"
        val mime = o["mime"]?.jsonPrimitive?.contentOrNull
            ?: o["mimeType"]?.jsonPrimitive?.contentOrNull
            ?: o["contentType"]?.jsonPrimitive?.contentOrNull
            ?: "application/octet-stream"
        val size = o["size"]?.jsonPrimitive?.contentOrNull?.toLongOrNull()
            ?: o["bytes"]?.jsonPrimitive?.contentOrNull?.toLongOrNull()
        val url = o["url"]?.jsonPrimitive?.contentOrNull
            ?: o["uri"]?.jsonPrimitive?.contentOrNull
        Attachment(
            id = id,
            name = name,
            mimeType = mime,
            bytes = size,
            isImage = mime.startsWith("image/"),
            uri = url,
        )
    }

}
