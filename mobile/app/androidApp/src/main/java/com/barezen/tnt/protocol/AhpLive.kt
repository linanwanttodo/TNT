package com.barezen.tnt.protocol

// 实时 AHP WebSocket 客户端：连接主机、初始化握手、处理入站 JSON-RPC 消息，并封装会话操作与事件流。

import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.channels.BufferOverflow
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.SharedFlow
import kotlinx.coroutines.flow.asSharedFlow
import kotlinx.coroutines.launch
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonArray
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.intOrNull
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.Response
import okhttp3.WebSocket
import okhttp3.WebSocketListener
import java.io.IOException
import java.util.Base64
import java.util.concurrent.TimeUnit

// 加密通道 Noise XX 握手超时时间（毫秒）。
private const val E2EE_HANDSHAKE_TIMEOUT_MS = 10_000L

/**
 * 基于 WebSocket 连接 TNT 服务器的实时 AHP（JSON-RPC 2.0）客户端。
 * 复用项目中的 [JsonRpcPeer] 完成请求/响应关联，
 * 并通过 [events] 对外暴露服务端入站通知。
 */
/** 实时 AHP 客户端：维护 WebSocket 连接与 JSON-RPC 对端。 */
class AhpLiveClient(
    private val url: String,
    private val scope: CoroutineScope,
    private val hostPublicKey: String? = null,
    private val encryptedChannel: Boolean = false,
) {
    // OkHttp 客户端、WebSocket 连接、事件收集任务与 JSON-RPC 对端。
    private val http = OkHttpClient.Builder()
        .pingInterval(20, TimeUnit.SECONDS)
        .connectTimeout(10, TimeUnit.SECONDS)
        .build()
    private var socket: WebSocket? = null
    private var eventJob: Job? = null
    // 端到端加密状态：只有启用加密且配对记录含有效主机公钥时才使用 Noise XX。
    private val expectedHostKey: ByteArray? = hostPublicKey
        ?.takeIf { it.isNotBlank() }
        ?.let { key -> runCatching { E2eeChannel.publicKeyRaw(E2eeChannel.parsePublicKeyBase64(key)) }.getOrNull() }
    private val useE2ee: Boolean = encryptedChannel && expectedHostKey != null
    private val cryptoLock = Any()
    private var handshake: E2eeHandshake? = null
    private var session: E2eeSession? = null
    private var handshakeTimeout: Job? = null
    // 将 JSON-RPC 对端绑定到 WebSocket 发送通道。
    private val peer = JsonRpcPeer(object : RpcChannel {
        /** 通过当前 WebSocket 发送文本，加密模式下先封装为加密帧，未连接时抛出异常。 */
        override suspend fun send(text: String) {
            val ok = synchronized(cryptoLock) {
                val ws = socket ?: return@synchronized false
                if (!useE2ee) {
                    ws.send(text)
                } else {
                    val active = session ?: return@synchronized false
                    val ciphertext = active.encrypt(text.toByteArray(Charsets.UTF_8))
                    ws.send(Base64.getEncoder().encodeToString(ciphertext))
                }
            }
            if (!ok) throw IllegalStateException("AHP socket is not connected")
        }
    })

    // 对外广播的事件流。
    private val _events = MutableSharedFlow<Pair<String, JsonElement?>>(extraBufferCapacity = 128, onBufferOverflow = BufferOverflow.DROP_OLDEST)
    val events: SharedFlow<Pair<String, JsonElement?>> = _events.asSharedFlow()

    // 当前连接是否已建立。
    var connected: Boolean = false
        private set

    // 连接状态流：true 表示已连接，false 表示已断开。
    private val _state = MutableSharedFlow<Boolean>(replay = 1, extraBufferCapacity = 4)
    val connectionState: SharedFlow<Boolean> = _state.asSharedFlow()

    /** 建立 WebSocket 连接；加密模式下连接打开后先执行 Noise XX 握手。 */
    fun connect() {
        // 每次建连重置上一次的会话与握手状态。
        synchronized(cryptoLock) {
            handshake = null
            session = null
        }
        connected = false
        val request = Request.Builder().url(url).build()
        socket = http.newWebSocket(request, object : WebSocketListener() {
            // 连接打开：加密模式先握手，否则直接进入就绪状态。
            override fun onOpen(webSocket: WebSocket, response: Response) {
                if (useE2ee) startE2eeHandshake(webSocket) else markReady(webSocket)
            }

            // 收到服务端消息时先处理握手或解密，再交给 JSON-RPC 对端。
            override fun onMessage(webSocket: WebSocket, text: String) {
                handleIncomingText(webSocket, text)
            }

            // 服务端发起关闭时正常关闭并更新状态。
            override fun onClosing(webSocket: WebSocket, code: Int, reason: String) {
                webSocket.close(1000, null)
                shutdownState(webSocket)
            }

            // 连接失败时更新为断开状态。
            override fun onFailure(webSocket: WebSocket, t: Throwable, response: Response?) {
                shutdownState(webSocket)
            }
        })
        // 转发 JSON-RPC 对端事件到对外事件流。
        eventJob?.cancel()
        eventJob = scope.launch {
            peer.events.collect { ev -> _events.emit(ev) }
        }
    }

    /** 连接就绪：标记在线、广播状态并发送根通道 AHP 初始化请求。 */
    private fun markReady(webSocket: WebSocket) {
        if (socket !== webSocket) return
        handshakeTimeout?.cancel()
        handshakeTimeout = null
        connected = true
        scope.launch { _state.emit(true) }
        scope.launch {
            runCatching {
                peer.request(
                    "initialize",
                    buildJsonObject {
                        put("channel", "ahp-root://")
                        put("protocolVersions", kotlinx.serialization.json.JsonArray(listOf(JsonPrimitive("1.0.0"))))
                        put("clientInfo", buildJsonObject {
                            put("name", "TNT Android")
                            put("version", "1.0.0")
                        })
                    },
                )
            }
            // 订阅根频道，若快照包含终端列表则作为根状态事件交给上层。
            val snapshot = runCatching {
                peer.request("subscribe", buildJsonObject { put("channel", "ahp-root://") })
            }.getOrNull()
            if (snapshot is JsonObject && snapshot["terminals"] != null) {
                _events.emit("root/state" to snapshot)
            }
        }
    }

    /** 发起 Noise XX 握手：生成密钥并发送第一条握手帧。 */
    private fun startE2eeHandshake(webSocket: WebSocket) {
        try {
            val hs = E2eeHandshake(E2eeChannel.generateKeyPair(), initiator = true)
            synchronized(cryptoLock) {
                handshake = hs
                session = null
            }
            val first = Base64.getEncoder().encodeToString(hs.write())
            if (!webSocket.send(first)) throw E2eeException("failed to send handshake")
            // 握手超时保护：长时间未完成时关闭连接并触发重连。
            handshakeTimeout?.cancel()
            handshakeTimeout = scope.launch {
                delay(E2EE_HANDSHAKE_TIMEOUT_MS)
                val pending = synchronized(cryptoLock) { socket === webSocket && session == null }
                if (pending) failConnection(webSocket)
            }
        } catch (e: Exception) {
            failConnection(webSocket)
        }
    }

    /** 处理一条入站文本：明文直通；加密模式处理握手或解密 JSON 载荷。 */
    private fun handleIncomingText(webSocket: WebSocket, text: String) {
        if (!useE2ee) {
            scope.launch { runCatching { peer.handleIncoming(text) } }
            return
        }
        var plaintext: String? = null
        var ready = false
        try {
            synchronized(cryptoLock) {
                val hs = handshake
                if (hs != null) {
                    // 握手阶段：读取主机响应，回送第三条握手消息并建立传输会话。
                    hs.read(Base64.getDecoder().decode(text))
                    if (!hs.isComplete) {
                        val finalFrame = Base64.getEncoder().encodeToString(hs.write())
                        if (!webSocket.send(finalFrame)) throw E2eeException("failed to send handshake")
                    }
                    if (hs.isComplete) {
                        val established = hs.toSession()
                        val expected = expectedHostKey
                        // 校验主机静态公钥与配对记录一致，防止中间人替换。
                        if (expected != null && !established.remoteStaticKey().contentEquals(expected)) {
                            throw E2eeException("host public key mismatch")
                        }
                        session = established
                        handshake = null
                        ready = true
                    }
                    return@synchronized
                }
                val active = session ?: throw E2eeException("encrypted session not ready")
                val ciphertext = Base64.getDecoder().decode(text)
                plaintext = active.decrypt(ciphertext).toString(Charsets.UTF_8)
            }
        } catch (e: Exception) {
            failConnection(webSocket)
            return
        }
        if (ready) {
            markReady(webSocket)
        } else {
            plaintext?.let { payload ->
                scope.launch { runCatching { peer.handleIncoming(payload) } }
            }
        }
    }

    /** 加密握手或解密失败时关闭连接并清理状态。 */
    private fun failConnection(webSocket: WebSocket) {
        runCatching { webSocket.close(1002, "e2ee handshake failed") }
        peer.failAll(IOException("AHP encrypted channel failed"))
        shutdownState(webSocket)
    }

    /** 重置连接与加密状态，并广播离线。 */
    private fun shutdownState(webSocket: WebSocket) {
        val current = synchronized(cryptoLock) {
            if (socket === webSocket) {
                handshake = null
                session = null
                true
            } else {
                false
            }
        }
        if (!current) return
        handshakeTimeout?.cancel()
        handshakeTimeout = null
        connected = false
        scope.launch { _state.emit(false) }
    }

    /** 断开连接、取消事件收集并让未完成请求失败。 */
    fun disconnect() {
        runCatching { socket?.close(1000, null) }
        socket = null
        handshakeTimeout?.cancel()
        handshakeTimeout = null
        synchronized(cryptoLock) {
            handshake = null
            session = null
        }
        connected = false
        eventJob?.cancel()
        eventJob = null
        peer.failAll(IOException("AHP connection closed"))
        scope.launch { _state.emit(false) }
    }

    /** 关闭客户端（等同断开）。 */
    fun close() = disconnect()

    /** 获取主机会话列表并解析为 [RemoteSession]。 */
    suspend fun listSessions(): List<RemoteSession> {
        val result = peer.request("listSessions", buildJsonObject { put("channel", "ahp-root://") })
        val root = result?.jsonObject ?: return emptyList()
        val items = root["items"]?.jsonArray
            ?: root["sessions"]?.jsonArray
            ?: root["chats"]?.jsonArray
            ?: return emptyList()
        return items.mapNotNull { el -> (el as? JsonObject)?.let { parseRemoteSession(it) } }
    }

    /** 在主机上创建会话（可选初始提示词），返回会话 ID。 */
    suspend fun createSession(prompt: String? = null): String? {
        val result = peer.request(
            "createSession",
            buildJsonObject {
                put("channel", "ahp-root://")
                if (prompt != null) put("prompt", prompt)
            },
        )
        val obj = result?.jsonObject ?: return null
        val session = obj["session"] as? JsonObject ?: obj
        return idFromSessionObject(session)
    }

    /** 订阅指定聊天的实时事件。 */
    suspend fun subscribeChat(chatId: String) {
        runCatching {
            peer.request("subscribe", buildJsonObject { put("channel", "ahp-chat:/$chatId") })
        }
    }

    /** 向指定通道派发动作，附带客户端序号。 */
    private suspend fun dispatch(channel: String, action: JsonObject): JsonElement? =
        peer.request(
            "dispatchAction",
            buildJsonObject {
                put("channel", channel)
                put("clientSeq", System.currentTimeMillis())
                put("action", action)
            },
        )

    // 构造聊天/会话通道名。
    private fun chatChannel(chatId: String): String = "ahp-chat:/$chatId"
    /** 构造指定会话的 AHP 会话通道名。 */
    private fun sessionChannel(sessionId: String): String = "ahp-session:/$sessionId"

    /** 向聊天发送文本消息和附件。 */
    suspend fun sendMessage(
        chatId: String,
        text: String,
        attachments: List<OutgoingAttachment> = emptyList(),
    ) {
        dispatch(chatChannel(chatId), buildJsonObject {
            put("type", "sendMessage")
            put("text", text)
            if (attachments.isNotEmpty()) {
                put("attachments", buildJsonArray {
                    attachments.forEach { attachment ->
                        add(buildJsonObject {
                            put("name", attachment.name)
                            put("mime", attachment.mime)
                            put("dataBase64", attachment.dataBase64)
                        })
                    }
                })
            }
        })
    }

    /** 发送心跳请求（忽略失败）。 */
    suspend fun ping() {
        runCatching { peer.request("ping", buildJsonObject { put("channel", "ahp-root://") }) }
    }

    /** 请求停止当前回合。 */
    suspend fun stopTurn(chatId: String) {
        dispatch(chatChannel(chatId), buildJsonObject { put("type", "stopTurn") })
    }

    /** 取消聊天中的回合。 */
    suspend fun cancel(chatId: String, turnId: String? = null) {
        dispatch(chatChannel(chatId), buildJsonObject {
            put("type", "cancel")
            if (turnId != null) put("turnId", turnId)
        })
    }

    /** 提交用户对输入请求的回答。 */
    suspend fun completeInput(
        chatId: String,
        requestId: String,
        answers: Map<String, String>,
        response: String = "submitted",
        notes: Map<String, String> = emptyMap(),
    ) {
        dispatch(chatChannel(chatId), buildJsonObject {
            put("type", "completeInput")
            put("requestId", requestId)
            put("response", response)
            put("answers", buildJsonObject {
                answers.forEach { (questionId, value) ->
                    put(questionId, buildJsonObject {
                        put("state", "answered")
                        put("value", buildJsonObject {
                            put("kind", "text")
                            put("value", value)
                        })
                        // 可选备注：Air 每个回答都允许附一条 note。
                        notes[questionId]?.takeIf { it.isNotBlank() }?.let { put("note", it) }
                    })
                }
            })
        })
    }

    /** 提交工具调用确认结果（批准/拒绝及可选项）。 */
    suspend fun confirm(
        chatId: String,
        turnId: String,
        toolCallId: String,
        approved: Boolean,
        selectedOptionId: String? = null,
        reasonMessage: String? = null,
        editedToolInput: String? = null,
    ) {
        dispatch(chatChannel(chatId), buildJsonObject {
            put("type", "confirm")
            put("turnId", turnId)
            put("toolCallId", toolCallId)
            put("approved", approved)
            if (selectedOptionId != null) put("selectedOptionId", selectedOptionId)
            if (reasonMessage != null) put("reasonMessage", reasonMessage)
            // Air 的审批允许在放行前编辑工具入参。
            if (editedToolInput != null) put("editedToolInput", editedToolInput)
        })
    }

    /** 更新会话配置。 */
    suspend fun configure(sessionId: String, config: JsonObject, replace: Boolean = false) {
        dispatch(sessionChannel(sessionId), buildJsonObject {
            put("type", "configure")
            put("config", config)
            put("replace", replace)
        })
    }

    /** 重命名会话。 */
    suspend fun rename(sessionId: String, title: String) {
        dispatch(sessionChannel(sessionId), buildJsonObject {
            put("type", "rename")
            put("title", title)
        })
    }

    /** 上报排队或引导消息到服务端（AHP 动作 queueMessage）。 */
    suspend fun queueMessage(chatId: String, text: String, steering: Boolean = false) {
        dispatch(chatChannel(chatId), buildJsonObject {
            put("type", "queueMessage")
            put("kind", if (steering) "steering" else "queued")
            put("message", buildJsonObject { put("text", text) })
        })
    }

    /** 移除服务端记录的一条待发消息（AHP 动作 removePendingMessage）。 */
    suspend fun removePendingMessage(chatId: String, id: String) {
        dispatch(chatChannel(chatId), buildJsonObject {
            put("type", "removePendingMessage")
            put("id", id)
        })
    }

    /** 调整服务端队列顺序（AHP 动作 reorderQueue）。 */
    suspend fun reorderQueue(chatId: String, order: List<String>) {
        dispatch(chatChannel(chatId), buildJsonObject {
            put("type", "reorderQueue")
            put("order", kotlinx.serialization.json.JsonArray(order.map { kotlinx.serialization.json.JsonPrimitive(it) }))
        })
    }

    /** 设置会话已读状态（对应 Air 的 setRead）。 */
    suspend fun setRead(sessionId: String, read: Boolean) {
        dispatch(sessionChannel(sessionId), buildJsonObject {
            put("type", "setRead")
            put("isRead", read)
        })
    }

    /** 设置会话级提示词偏好（模型 / 模式 / 强度），对应 setPreference。 */
    suspend fun setPreference(sessionId: String, preference: JsonObject) {
        dispatch(sessionChannel(sessionId), buildJsonObject {
            put("type", "setPreference")
            put("preference", preference)
        })
    }

    /** 将会话标记为完成（归档），对应 markDone。 */
    suspend fun markDone(sessionId: String) {
        dispatch(sessionChannel(sessionId), buildJsonObject { put("type", "markDone") })
    }

    /** 重新打开已归档会话，对应 reopen。 */
    suspend fun reopen(sessionId: String) {
        dispatch(sessionChannel(sessionId), buildJsonObject { put("type", "reopen") })
    }

    /** 设置会话归档状态。 */
    suspend fun setArchived(sessionId: String, archived: Boolean) {
        dispatch(sessionChannel(sessionId), buildJsonObject {
            put("type", "setArchived")
            put("isArchived", archived)
        })
    }

    /** 读取资源内容，可按聊天/会话/根通道定位。 */
    suspend fun resourceRead(
        uri: String,
        sessionId: String? = null,
        chatId: String? = null,
        path: String? = null,
    ): JsonElement? {
        val channel = when {
            chatId != null -> chatChannel(chatId)
            sessionId != null -> sessionChannel(sessionId)
            else -> "ahp-root://"
        }
        return dispatch(channel, buildJsonObject {
            put("type", "resourceRead")
            put("uri", uri)
            if (path != null) put("path", path)
        })
    }

    /** 取消订阅指定聊天。 */
    suspend fun unsubscribeChat(chatId: String) {
        runCatching { peer.request("unsubscribe", buildJsonObject { put("channel", "ahp-chat:/$chatId") }) }
    }

    /** 销毁指定会话。 */
    suspend fun disposeSession(chatId: String) {
        runCatching { peer.request("disposeSession", buildJsonObject { put("channel", "ahp-chat:/$chatId") }) }
    }

    /** 请求重连并回放指定动作序号，失败时返回 null。 */
    suspend fun reconnectWith(actions: List<Long> = emptyList()): JsonObject? =
        runCatching {
            peer.request(
                "reconnect",
                buildJsonObject {
                    put("channel", "ahp-root://")
                    put("actions", kotlinx.serialization.json.JsonArray(actions.map { JsonPrimitive(it) }))
                },
            )?.jsonObject
        }.getOrNull()

    /** 拉取指定聊天的历史轮次。 */
    suspend fun fetchTurns(chatId: String): JsonObject? {
        val result = peer.request("fetchTurns", buildJsonObject { put("channel", "ahp-chat:/$chatId") })
        return result?.jsonObject
    }
}

/** 远端会话摘要：标题、仓库、状态、智能体、模型与更新时间。 */
data class RemoteSession(
    val id: String,
    val title: String,
    val repo: String,
    val status: String,
    val agent: String,
    val model: String,
    val updatedAt: Long,
)

/** 返回多个候选键中首个非空字符串。 */
private fun JsonObject.firstString(vararg keys: String): String? {
    for (key in keys) {
        val value = this[key]?.jsonPrimitive?.contentOrNull
        if (!value.isNullOrBlank()) return value
    }
    return null
}

/** 从资源 URI 或通道名中提取 UUID。 */
internal fun resourceUuid(value: String?): String? {
    val raw = value?.trim()?.takeIf { it.isNotEmpty() } ?: return null
    if (raw.startsWith("ahp-chat:/") || raw.startsWith("ahp-session:/")) {
        return raw.substringAfterLast(":/").substringBefore("/").ifBlank { null }
    }
    return raw
}

/** 将时间戳解析为毫秒：支持数字与 ISO 时间字符串。 */
internal fun parseTimestampMillis(el: JsonElement?): Long? {
    val raw = el?.jsonPrimitive?.contentOrNull?.trim()?.takeIf { it.isNotEmpty() } ?: return null
    raw.toLongOrNull()?.let { return it }
    raw.toDoubleOrNull()?.let { return it.toLong() }
    return runCatching { java.time.OffsetDateTime.parse(raw).toInstant().toEpochMilli() }
        .recoverCatching { java.time.Instant.parse(raw).toEpochMilli() }
        .getOrNull()
}

/** 从会话对象中提取会话 ID（兼容多种字段与资源 URI）。 */
internal fun idFromSessionObject(o: JsonObject): String? =
    o.firstString("id", "sessionUuid", "sessionId", "uuid")
        ?: resourceUuid(o.firstString("resource", "channel"))

/** 解析会话状态字符串：兼容文本状态与位掩码数值状态。 */
internal fun statusStringOf(o: JsonObject): String {
    val rawStatus = o["status"]
    val text = rawStatus?.jsonPrimitive?.contentOrNull
    if (text != null && text.toIntOrNull() == null) return text
    val code = text?.toIntOrNull()
        ?: o["statusValue"]?.jsonPrimitive?.contentOrNull?.toIntOrNull()
    if (code != null) {
        // 根据位掩码判断输入等待、运行、失败或空闲。
        return when {
            code and 16 != 0 -> "waiting_for_input"
            code and 8 != 0 -> "running"
            code and 2 != 0 -> "failed"
            else -> "idle"
        }
    }
    return o.firstString("activity") ?: "idle"
}

/** 将 JSON 对象解析为远端会话摘要。 */
internal fun parseRemoteSession(o: JsonObject): RemoteSession? {
    val id = idFromSessionObject(o) ?: return null
    val project = o["project"] as? JsonObject
    val meta = o["meta"] as? JsonObject
    val updatedAt = parseTimestampMillis(o["updatedAt"])
        ?: parseTimestampMillis(o["modifiedAt"])
        ?: parseTimestampMillis(o["createdAt"])
        ?: 0L
    return RemoteSession(
        id = id,
        title = o.firstString("title") ?: "Task",
        repo = o.firstString("repo")
            ?: project?.firstString("displayName", "name")
            ?: resourceUuid(project?.firstString("uri"))
            ?: "",
        status = statusStringOf(o),
        agent = o.firstString("agent", "provider") ?: "claude-code",
        model = o.firstString("model") ?: meta?.firstString("model") ?: "",
        updatedAt = updatedAt,
    )
}
