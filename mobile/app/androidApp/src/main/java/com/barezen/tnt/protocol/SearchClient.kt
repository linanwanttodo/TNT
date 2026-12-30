package com.barezen.tnt.protocol

// 搜索接口客户端：调用 GET /api/search 获取服务端任务搜索结果并归一化字段。

import com.barezen.tnt.model.SessionStatus
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.contentOrNull
import java.net.HttpURLConnection
import java.net.URL
import java.net.URLEncoder

/** 服务端搜索返回的单条任务结果。 */
data class SearchResult(
    val id: String,
    val title: String,
    val repo: String,
    val repoOwner: String = "",
    val status: SessionStatus = SessionStatus.Idle,
    val agentId: String = "claude-code",
    val modelId: String? = null,
    val archived: Boolean = false,
    val updatedAt: Long = 0L,
    val snippet: String = "",
)

/** 搜索接口请求失败时抛出的异常。 */
class SearchException(message: String) : Exception(message)

/** 任务搜索接口客户端，风格与 [VcsClient] 保持一致。 */
class SearchClient(
    private val baseUrl: String = AuthClient.DEFAULT_BASE_URL,
    private val token: String? = null,
) {

    /** 在 IO 线程按关键字请求搜索接口并解析为结果列表。 */
    suspend fun search(query: String): List<SearchResult> = withContext(Dispatchers.IO) {
        val q = query.trim()
        if (q.isEmpty()) return@withContext emptyList()
        val root = get("/api/search?q=" + URLEncoder.encode(q, "UTF-8"))
        // 兼容接口直接返回数组，或使用 results/sessions/items/data 包装对象。
        val array = when (root) {
            is JsonArray -> root
            is JsonObject -> (root["results"] as? JsonArray)
                ?: (root["sessions"] as? JsonArray)
                ?: (root["items"] as? JsonArray)
                ?: (root["data"] as? JsonArray)
                ?: JsonArray(emptyList())
            else -> JsonArray(emptyList())
        }
        array.mapNotNull { el -> (el as? JsonObject)?.let(::parseResult) }
    }

    /** 将单条搜索结果 JSON 解析为 [SearchResult]，缺少会话 ID 时返回 null。 */
    private fun parseResult(o: JsonObject): SearchResult? {
        // 允许结果对象嵌套 session 字段。
        val sessionObj = (o["session"] as? JsonObject) ?: o
        val id = idFromSessionObject(sessionObj) ?: return null
        val project = sessionObj["project"] as? JsonObject
        val meta = sessionObj["meta"] as? JsonObject
        // 仓库名兼容 repo/repository 以及嵌套 project 对象的多个别名字段。
        val repo = sessionObj.str("repo") ?: sessionObj.str("repository")
            ?: project?.str("displayName") ?: project?.str("name") ?: ""
        val owner = sessionObj.str("repoOwner") ?: sessionObj.str("owner")
            ?: project?.str("owner") ?: ""
        val title = sessionObj.str("title") ?: sessionObj.str("name") ?: "Task"
        // 更新时间优先取 updatedAt，其次 modifiedAt/createdAt。
        val updatedAt = parseTimestampMillis(sessionObj["updatedAt"])
            ?: parseTimestampMillis(sessionObj["modifiedAt"])
            ?: parseTimestampMillis(sessionObj["createdAt"])
            ?: 0L
        return SearchResult(
            id = id,
            title = title,
            repo = repo,
            repoOwner = owner,
            status = parseStatus(statusStringOf(sessionObj)),
            agentId = sessionObj.str("agent") ?: sessionObj.str("provider") ?: "claude-code",
            modelId = sessionObj.str("model") ?: meta?.str("model"),
            archived = sessionObj.bool("isArchived") ?: sessionObj.bool("archived") ?: false,
            updatedAt = updatedAt,
            snippet = sessionObj.str("snippet")
                ?: sessionObj.str("description")
                ?: sessionObj.str("summary")
                ?: "",
        )
    }

    /** 将服务端状态字符串归一化为本地 [SessionStatus]。 */
    private fun parseStatus(raw: String): SessionStatus = when (
        raw.trim().lowercase().replace('-', '_').replace(' ', '_')
    ) {
        "running", "in_progress", "inprogress" -> SessionStatus.Running
        "waiting_for_input", "waitingforinput" -> SessionStatus.WaitingForInput
        "needs_approval", "needsapproval" -> SessionStatus.NeedsApproval
        "done", "completed", "complete" -> SessionStatus.Done
        "failed", "error" -> SessionStatus.Failed
        "archived" -> SessionStatus.Archived
        else -> SessionStatus.Idle
    }

    /** 在 IO 线程发送 GET 请求并解析 JSON，失败时抛出 [SearchException]。 */
    private suspend fun get(path: String): JsonElement = withContext(Dispatchers.IO) {
        val conn = (URL(baseUrl.trimEnd('/') + path).openConnection() as HttpURLConnection).apply {
            requestMethod = "GET"
            connectTimeout = 5_000
            readTimeout = 10_000
            setRequestProperty("Accept", "application/json")
            // 已登录时携带 Bearer 令牌访问搜索接口。
            if (!token.isNullOrBlank()) setRequestProperty("Authorization", "Bearer $token")
        }
        try {
            // 非 2xx 响应优先读取服务端 error 字段，空响应返回空对象。
            val code = conn.responseCode
            val stream = if (code in 200..299) conn.inputStream else conn.errorStream
            val text = stream?.bufferedReader()?.use { it.readText() }.orEmpty()
            if (code !in 200..299) {
                val message = runCatching {
                    (Json.parseToJsonElement(text) as? JsonObject)?.str("error")
                }.getOrNull() ?: "Request failed ($code)"
                throw SearchException(message)
            }
            if (text.isBlank()) JsonObject(emptyMap()) else Json.parseToJsonElement(text)
        } catch (e: SearchException) {
            throw e
        } catch (e: Exception) {
            throw SearchException("Cannot reach server")
        } finally {
            conn.disconnect()
        }
    }

    /** 读取 JSON 字符串字段，缺失或为 null 时返回 null。 */
    private fun JsonObject.str(key: String): String? {
        val value = this[key] ?: return null
        if (value is JsonNull) return null
        return (value as? JsonPrimitive)?.contentOrNull
    }

    /** 读取 JSON 布尔字段，缺失或无法解析时返回 null。 */
    private fun JsonObject.bool(key: String): Boolean? {
        val value = this[key] ?: return null
        if (value is JsonNull) return null
        return (value as? JsonPrimitive)?.contentOrNull?.toBooleanStrictOrNull()
    }
}
