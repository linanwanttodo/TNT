package com.barezen.tnt.protocol

// 遥测客户端：仅上报用量计数（智能体、模型、请求数和令牌数），不上报任何消息内容。

import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonArray
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import java.net.HttpURLConnection
import java.net.URL

/**
 * 仅上报用量计数：智能体 ID、模型 ID 和令牌数量。
 * 绝不上报会话标题、消息、提示词、代码或文件路径。
 */
/** 遥测客户端：向 `/api/telemetry/batch` 批量上报用量统计。 */
class TelemetryClient(private val baseUrl: String = AuthClient.DEFAULT_BASE_URL) {

    /** 单条遥测汇总数据：智能体、模型、请求次数与输入/输出令牌数。 */
    data class Entry(val agentId: String, val modelId: String, val requests: Int, val tokensIn: Long, val tokensOut: Long)

    /** 在 IO 线程中批量上报当日用量，空列表直接跳过。 */
    suspend fun report(installationId: String, clientVersion: String, os: String, entries: List<Entry>) =
        withContext(Dispatchers.IO) {
            if (entries.isEmpty()) return@withContext
            // 组装包含安装 ID、版本、系统、日期和明细列表的请求体。
            val body = buildJsonObject {
                put("installationId", installationId)
                put("clientVersion", clientVersion)
                put("os", os)
                put("day", java.text.SimpleDateFormat("yyyy-MM-dd", java.util.Locale.US).format(java.util.Date()))
                put("entries", buildJsonArray {
                    entries.forEach { e ->
                        add(buildJsonObject {
                            put("agentId", e.agentId)
                            put("modelId", e.modelId)
                            put("requests", e.requests)
                            put("tokensIn", e.tokensIn)
                            put("tokensOut", e.tokensOut)
                        })
                    }
                })
            }
            // 发送请求并忽略网络异常，不影响主流程。
            runCatching {
                val conn = (URL(baseUrl.trimEnd('/') + "/api/telemetry/batch").openConnection() as HttpURLConnection).apply {
                    requestMethod = "POST"
                    doOutput = true
                    connectTimeout = 8_000
                    readTimeout = 12_000
                    setRequestProperty("Content-Type", "application/json")
                }
                conn.outputStream.use { it.write(body.toString().toByteArray()) }
                conn.responseCode
                conn.disconnect()
            }
        }
}
