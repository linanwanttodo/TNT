package com.barezen.tnt.protocol

// 反馈接口客户端：把用户提交的反馈内容以 JSON 形式发送到服务端。

import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import java.net.HttpURLConnection
import java.net.URL

/** 反馈客户端：向 `POST /api/feedback` 发送用户反馈；服务器不可达时返回 false。 */
class FeedbackClient(private val baseUrl: String = AuthClient.DEFAULT_BASE_URL) {

    /** 在 IO 线程中提交反馈内容，返回是否发送成功。 */
    suspend fun send(
        comment: String,
        email: String = "",
        name: String = "",
        appVersion: String = "",
        os: String = "",
        device: String = "",
    ): Boolean = withContext(Dispatchers.IO) {
        // 组装反馈请求体（评论、邮箱、姓名、版本、系统、设备）。
        val body = buildJsonObject {
            put("comment", comment)
            put("email", email)
            put("name", name)
            put("appVersion", appVersion)
            put("os", os)
            put("device", device)
        }
        // 创建 HTTP 连接，失败时返回 false。
        val conn = runCatching {
            (URL(baseUrl.trimEnd('/') + "/api/feedback").openConnection() as HttpURLConnection).apply {
                requestMethod = "POST"
                doOutput = true
                connectTimeout = 8_000
                readTimeout = 12_000
                setRequestProperty("Content-Type", "application/json")
            }
        }.getOrNull() ?: return@withContext false
        // 写入 JSON 请求体并检查响应码是否为 2xx。
        try {
            conn.outputStream.use { it.write(body.toString().toByteArray()) }
            conn.responseCode in 200..299
        // 网络异常时返回 false。
        } catch (e: Exception) {
            false
        } finally {
            conn.disconnect()
        }
    }
}
