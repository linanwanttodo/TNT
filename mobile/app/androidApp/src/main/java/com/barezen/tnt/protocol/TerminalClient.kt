package com.barezen.tnt.protocol

// 终端 WebSocket 客户端：连接 /ws/terminal 端点，收发 JSON 终端消息并支持窗口尺寸同步。

import kotlinx.serialization.json.Json
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.Response
import okhttp3.WebSocket
import okhttp3.WebSocketListener
import java.util.concurrent.TimeUnit

/** 终端连接状态：连接中、已连接、已断开、shell 已退出、服务不可用。 */
enum class TerminalConnectionState { Connecting, Connected, Disconnected, Exited, Unavailable }

/** 终端客户端：把 /ws/terminal 的 init/output/exit/error 消息转换为回调。 */
class TerminalClient(private val urlProvider: (cols: Int, rows: Int) -> String) {
    // 状态、初始化信息与输出回调（在 OkHttp 线程触发，调用方自行切回主线程）。
    var onState: ((TerminalConnectionState, String?) -> Unit)? = null
    var onInit: ((shell: String, cwd: String) -> Unit)? = null
    var onOutput: ((String) -> Unit)? = null

    private val http = OkHttpClient.Builder()
        .pingInterval(20, TimeUnit.SECONDS)
        .connectTimeout(10, TimeUnit.SECONDS)
        .readTimeout(0, TimeUnit.MILLISECONDS)
        .build()
    private var socket: WebSocket? = null
    private var cols = 80
    private var rows = 24
    private var exited = false
    private var closedByClient = false

    /** 建立到 /ws/terminal 的连接（会先关闭旧连接），并携带初始窗口尺寸。 */
    fun connect(cols: Int = this.cols, rows: Int = this.rows) {
        close()
        exited = false
        closedByClient = false
        this.cols = cols.coerceIn(20, 500)
        this.rows = rows.coerceIn(4, 200)
        onState?.invoke(TerminalConnectionState.Connecting, null)
        val request = Request.Builder().url(urlProvider(this.cols, this.rows)).build()
        val ws = http.newWebSocket(request, object : WebSocketListener() {
            // 握手成功：标记已连接。
            override fun onOpen(webSocket: WebSocket, response: Response) {
                if (socket !== webSocket) return
                onState?.invoke(TerminalConnectionState.Connected, null)
            }

            // 收到服务端消息：解析 JSON 终端消息并分发。
            override fun onMessage(webSocket: WebSocket, text: String) {
                if (socket !== webSocket) return
                handleMessage(text)
            }

            // 服务端请求关闭：回复正常关闭帧。
            override fun onClosing(webSocket: WebSocket, code: Int, reason: String) {
                webSocket.close(1000, null)
            }

            // 连接关闭：非主动关闭且非 shell 退出时标记断开。
            override fun onClosed(webSocket: WebSocket, code: Int, reason: String) {
                if (socket !== webSocket) return
                if (!exited && !closedByClient) {
                    onState?.invoke(TerminalConnectionState.Disconnected, reason.ifBlank { null })
                }
            }

            // 连接失败：标记终端服务不可用（如服务端未提供 /ws/terminal）。
            override fun onFailure(webSocket: WebSocket, t: Throwable, response: Response?) {
                if (socket !== webSocket) return
                val reason = response?.let { "HTTP ${it.code}" } ?: t.message
                onState?.invoke(TerminalConnectionState.Unavailable, reason)
                close()
            }
        })
        socket = ws
    }

    /** 向 PTY 发送原始按键数据（已包含回车、控制字符或转义序列）。 */
    fun sendInput(data: String) {
        if (data.isEmpty()) return
        val ws = socket ?: return
        runCatching {
            ws.send(buildJsonObject { put("type", "input"); put("data", data) }.toString())
        }
    }

    /** 通知服务端调整 PTY 窗口行列数。 */
    fun resize(cols: Int, rows: Int) {
        val nextCols = cols.coerceIn(20, 500)
        val nextRows = rows.coerceIn(4, 200)
        if (nextCols == this.cols && nextRows == this.rows) return
        this.cols = nextCols
        this.rows = nextRows
        val ws = socket ?: return
        runCatching {
            ws.send(
                buildJsonObject {
                    put("type", "resize")
                    put("cols", nextCols)
                    put("rows", nextRows)
                }.toString(),
            )
        }
    }

    /** 主动关闭连接，不再触发断开提示。 */
    fun close() {
        closedByClient = true
        val ws = socket
        socket = null
        runCatching { ws?.close(1000, null) }
    }

    /** 解析一条终端 WebSocket 文本消息。 */
    private fun handleMessage(text: String) {
        val obj = runCatching { Json.parseToJsonElement(text).jsonObject }.getOrNull()
        if (obj == null) {
            onOutput?.invoke(text)
            return
        }
        when (obj["type"]?.jsonPrimitive?.contentOrNull) {
            "init" -> onInit?.invoke(
                obj["shell"]?.jsonPrimitive?.contentOrNull.orEmpty(),
                obj["cwd"]?.jsonPrimitive?.contentOrNull.orEmpty(),
            )
            "output" -> onOutput?.invoke(obj["data"]?.jsonPrimitive?.contentOrNull.orEmpty())
            "error" -> onState?.invoke(TerminalConnectionState.Unavailable, obj["message"]?.jsonPrimitive?.contentOrNull)
            "exit" -> {
                exited = true
                val code = obj["code"]?.jsonPrimitive?.contentOrNull?.toIntOrNull()
                onState?.invoke(TerminalConnectionState.Exited, code?.toString() ?: "?")
            }
        }
    }
}
