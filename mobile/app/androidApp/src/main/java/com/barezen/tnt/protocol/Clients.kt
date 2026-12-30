package com.barezen.tnt.protocol

// 协议客户端集合：JSON-RPC 对端实现、ACP/AHP 客户端以及 TntPair REST 客户端。

import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.SharedFlow
import kotlinx.coroutines.flow.asSharedFlow
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import kotlinx.serialization.encodeToString
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.encodeToJsonElement
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put
import java.io.IOException
import java.net.HttpURLConnection
import java.net.URL
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.atomic.AtomicLong

/** ACP（智能体标准输入输出）与 AHP（主机 RPC）会话共用的传输抽象。 */
interface RpcChannel {
    /** 发送一条完整的消息文本。 */
    suspend fun send(text: String)
}

/** 远端返回 JSON-RPC 错误时抛出的异常，包含错误码与附加数据。 */
class RpcRemoteException(val code: Int, message: String, val data: JsonElement? = null) : Exception(message)

/**
 * 双向 JSON-RPC 2.0 对端：跟踪发出的请求、分发收到的通知（方法与参数），
 * 对无法处理的入站请求回复 METHOD_NOT_FOUND。
 */
class JsonRpcPeer(private val channel: RpcChannel) {
    // 请求自增 ID、待响应请求表、发送互斥锁和事件流。
    private val nextId = AtomicLong(1)
    private val pending = ConcurrentHashMap<Long, CompletableDeferred<JsonElement?>>()
    private val mutex = Mutex()
    private val _events = MutableSharedFlow<Pair<String, JsonElement?>>(extraBufferCapacity = 128)
    val events: SharedFlow<Pair<String, JsonElement?>> = _events.asSharedFlow()

    /** 发送 JSON-RPC 请求并挂起等待对应响应。 */
    suspend fun request(method: String, params: JsonElement? = null): JsonElement? {
        val id = nextId.getAndIncrement()
        val deferred = CompletableDeferred<JsonElement?>()
        pending[id] = deferred
        val message = JsonRpc.request(id, method, params)
        // 发送请求并等待响应；异常时清理未完成请求。
        try {
            mutex.withLock { channel.send(JsonRpc.encode(message)) }
            return deferred.await()
        } catch (e: Throwable) {
            pending.remove(id)
            throw e
        }
    }

    /** 发送单向 JSON-RPC 通知。 */
    suspend fun notify(method: String, params: JsonElement? = null) {
        val message = JsonRpc.notification(method, params)
        mutex.withLock { channel.send(JsonRpc.encode(message)) }
    }

    /** 处理一条入站消息：解析后按请求/通知分流。 */
    suspend fun handleIncoming(text: String) {
        val message = runCatching { JsonRpc.decode(text) }.getOrNull() ?: return
        val method = JsonRpc.methodOf(message)
        val id = JsonRpc.idOf(message)
        // 根据是否存在 method 与 id 区分入站通知、入站请求和响应。
        when {
            // 入站请求或通知：请求回复 METHOD_NOT_FOUND，通知则广播事件。
            method != null -> {
                if (id != null) {
                    val error = JsonRpc.error(id, RpcErrors.METHOD_NOT_FOUND, "Method not found: $method")
                    runCatching { mutex.withLock { channel.send(JsonRpc.encode(error)) } }
                }
                _events.emit(method to message["params"])
            }
            // 这是对发出请求的响应：完成或异常完成对应的等待者。
            id != null -> {
                val waiter = pending.remove(id) ?: return
                if (JsonRpc.isError(message)) {
                    val err = message["error"]!!.jsonObject
                    val code = err["code"]?.jsonPrimitive?.content?.toIntOrNull() ?: RpcErrors.INTERNAL_ERROR
                    val msg = err["message"]?.jsonPrimitive?.content ?: "JSON-RPC error"
                    waiter.completeExceptionally(RpcRemoteException(code, msg, err["data"]))
                } else {
                    waiter.complete(JsonRpc.resultOf(message))
                }
            }
        }
    }

    /** 以指定异常结束所有未完成的请求（用于连接关闭）。 */
    fun failAll(cause: Throwable) {
        pending.values.forEach { it.completeExceptionally(cause) }
        pending.clear()
    }
}

/** ACP 客户端：通过标准输入输出帧与智能体进程进行 JSON-RPC 通信。 */
class AcpClient(channel: RpcChannel) : AutoCloseable {
    val peer = JsonRpcPeer(channel)

    /** 初始化 ACP 会话并上报协议版本与客户端能力。 */
    suspend fun initialize(protocolVersion: Int = 1, clientCapabilities: JsonObject = buildJsonObject { }): JsonElement? =
        peer.request(
            AcpMethods.INITIALIZE,
            buildJsonObject {
                put("protocolVersion", protocolVersion)
                put("clientCapabilities", clientCapabilities)
            },
        )

    /** 使用指定的认证方式认证。 */
    suspend fun authenticate(methodId: String): JsonElement? =
        peer.request(AcpMethods.AUTHENTICATE, buildJsonObject { put("methodId", methodId) })

    /** 在指定工作目录创建新的 ACP 会话。 */
    suspend fun createSession(cwd: String, mcpServers: JsonElement = JsonNull): JsonElement? =
        peer.request(
            AcpMethods.SESSION_CREATE,
            buildJsonObject {
                put("cwd", cwd)
                put("mcpServers", mcpServers)
            },
        )

    /** 加载已有的 ACP 会话。 */
    suspend fun loadSession(sessionId: String, cwd: String): JsonElement? =
        peer.request(AcpMethods.SESSION_LOAD, buildJsonObject {
            put("sessionId", sessionId)
            put("cwd", cwd)
        })

    /** 向会话发送提示内容块。 */
    suspend fun prompt(sessionId: String, blocks: List<JsonObject>): JsonElement? =
        peer.request(
            AcpMethods.SESSION_PROMPT,
            buildJsonObject {
                put("sessionId", sessionId)
                put("prompt", kotlinx.serialization.json.JsonArray(blocks))
            },
        )

    /** 通知取消指定会话。 */
    suspend fun cancel(sessionId: String) {
        peer.notify(AcpMethods.SESSION_CANCEL, buildJsonObject { put("sessionId", sessionId) })
    }

    /** 设置会话模式。 */
    suspend fun setMode(sessionId: String, modeId: String): JsonElement? =
        peer.request(AcpMethods.SESSION_SET_MODE, buildJsonObject {
            put("sessionId", sessionId)
            put("modeId", modeId)
        })

    /** 设置会话配置项。 */
    suspend fun setConfigOption(sessionId: String, configId: String, value: String): JsonElement? =
        peer.request(AcpMethods.SESSION_SET_CONFIG_OPTION, buildJsonObject {
            put("sessionId", sessionId)
            put("configId", configId)
            put("value", value)
        })

    /** 提交工具调用审批结果。 */
    suspend fun approveToolCall(sessionId: String, toolCallId: String, optionId: String): JsonElement? =
        peer.request(AcpMethods.CHAT_TOOL_CALL_APPROVE, buildJsonObject {
            put("sessionId", sessionId)
            put("toolCallId", toolCallId)
            put("optionId", optionId)
        })

    /** 提交用户输入请求的回答。 */
    suspend fun answerInput(sessionId: String, requestId: String, answers: JsonObject): JsonElement? =
        peer.request(AcpMethods.CHAT_INPUT_ANSWER, buildJsonObject {
            put("sessionId", sessionId)
            put("requestId", requestId)
            put("answers", answers)
        })

    /** 转发入站消息给内部 JSON-RPC 对端处理。 */
    suspend fun handleIncoming(text: String) = peer.handleIncoming(text)

    /** 关闭客户端并使所有待处理请求失败。 */
    override fun close() = peer.failAll(IOException("ACP connection closed"))
}

/** AHP 客户端：用于已认证的手机与 TNT 主机通道。 */
class AhpClient(channel: RpcChannel) : AutoCloseable {
    // 底层 JSON-RPC 对端。
    val peer = JsonRpcPeer(channel)

    /** 发送 AHP 初始化参数。 */
    suspend fun initialize(params: AhpInitializeParams): JsonElement? =
        peer.request(AhpMethods.INITIALIZE, TntJson.encodeToJsonElement(AhpInitializeParams.serializer(), params))

    /** 订阅主机状态事件（可选指定根路径）。 */
    suspend fun subscribe(root: String? = null): JsonElement? =
        peer.request(AhpMethods.SUBSCRIBE, buildJsonObject { if (root != null) put("root", root) })

    /** 取消订阅。 */
    suspend fun unsubscribe(root: String? = null): JsonElement? =
        peer.request(AhpMethods.UNSUBSCRIBE, buildJsonObject { if (root != null) put("root", root) })

    /** 请求重连。 */
    suspend fun reconnect(): JsonElement? = peer.request(AhpMethods.RECONNECT)

    /** 发送心跳。 */
    suspend fun ping(): JsonElement? = peer.request(AhpMethods.PING)

    /** 拉取会话列表。 */
    suspend fun listSessions(): JsonElement? = peer.request(AhpMethods.LIST_SESSIONS)

    /** 拉取指定会话/聊天的历史轮次。 */
    suspend fun fetchTurns(sessionId: String, chatId: String? = null, fromTurn: Int? = null): JsonElement? =
        peer.request(AhpMethods.FETCH_TURNS, buildJsonObject {
            put("sessionId", sessionId)
            if (chatId != null) put("chatId", chatId)
            if (fromTurn != null) put("fromTurn", fromTurn)
        })

    /** 创建新会话。 */
    suspend fun createSession(params: JsonObject): JsonElement? = peer.request(AhpMethods.CREATE_SESSION, params)

    /** 销毁会话。 */
    suspend fun disposeSession(sessionId: String): JsonElement? =
        peer.request(AhpMethods.DISPOSE_SESSION, buildJsonObject { put("sessionId", sessionId) })

    /** 向主机派发动作。 */
    suspend fun dispatchAction(params: AhpDispatchActionParams): JsonElement? =
        peer.request(AhpMethods.DISPATCH_ACTION, TntJson.encodeToJsonElement(AhpDispatchActionParams.serializer(), params))

    /** 控制会话（如停止、审批等）。 */
    suspend fun controlSession(sessionId: String, action: String, payload: JsonObject = buildJsonObject { }): JsonElement? =
        peer.request(AhpMethods.CONTROL_SESSION, buildJsonObject {
            put("sessionId", sessionId)
            put("action", action)
            put("payload", payload)
        })

    /** 请求主机打开项目目录。 */
    suspend fun openProject(path: String): JsonElement? =
        peer.request(AhpMethods.OPEN_PROJECT, buildJsonObject { put("path", path) })

    /** 转发入站消息给内部 JSON-RPC 对端处理。 */
    suspend fun handleIncoming(text: String) = peer.handleIncoming(text)

    /** 关闭客户端并使所有待处理请求失败。 */
    override fun close() = peer.failAll(IOException("AHP connection closed"))
}

/** TntPair 中继 REST 客户端：设备发现、连接请求与认证。 */
class TntPairClient(
    private val baseUrl: String,
    private val accessToken: (suspend () -> String?)? = null,
) {
    /** 发现可连接的设备。 */
    suspend fun discoverDevices(): JsonElement? = request("GET", TntPairPaths.DEVICES)
    /** 列出已配对机器。 */
    suspend fun listMachines(): JsonElement? = request("GET", TntPairPaths.MACHINES)
    /** 创建设备连接请求。 */
    suspend fun createConnectRequest(body: JsonObject): JsonElement? = request("POST", TntPairPaths.CONNECT_REQUESTS, body)
    /** 使用配对信息认证。 */
    suspend fun authenticate(body: JsonObject): JsonElement? = request("POST", TntPairPaths.AUTH, body)
    /** 查询连接请求状态。 */
    suspend fun connectRequestStatus(id: String): JsonElement? = request("GET", "${TntPairPaths.CONNECT_REQUESTS}/$id")

    /** 根据主题生成对应的 WebSocket 地址。 */
    fun webSocketUrl(topic: String): String {
        val wsBase = baseUrl.replaceFirst("https://", "wss://").replaceFirst("http://", "ws://")
        return wsBase.trimEnd('/') + TntPairPaths.WEB_TOPICS_PREFIX + topic
    }

    /** 在 IO 线程发送 REST 请求并返回解析后的 JSON，非 2xx 抛出异常。 */
    private suspend fun request(method: String, path: String, body: JsonObject? = null): JsonElement? =
        withContext(Dispatchers.IO) {
            val connection = (URL(baseUrl.trimEnd('/') + path).openConnection() as HttpURLConnection).apply {
                requestMethod = method
                connectTimeout = 15_000
                readTimeout = 30_000
                setRequestProperty("Accept", "application/json")
                if (body != null) {
                    doOutput = true
                    setRequestProperty("Content-Type", "application/json")
                }
                accessToken?.let { token -> token()?.let { setRequestProperty("Authorization", "Bearer $it") } }
            }
            // 获取令牌后写入请求体并读取响应。
            try {
                if (body != null) {
                    connection.outputStream.use { it.write(JsonRpc.encode(body).toByteArray()) }
                }
                // 非 2xx 响应抛出异常，空响应返回 null。
                val code = connection.responseCode
                val stream = if (code in 200..299) connection.inputStream else connection.errorStream
                val text = stream?.bufferedReader()?.use { it.readText() }.orEmpty()
                if (code !in 200..299) throw IOException("TntPair HTTP $code: $text")
                if (text.isBlank()) null else TntJson.parseToJsonElement(text)
            } finally {
                connection.disconnect()
            }
        }
}
