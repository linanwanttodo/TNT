package com.barezen.tnt.protocol

// 版本控制客户端：获取 PR 列表、工作区变更状态并归一化各类状态字符串。

import com.barezen.tnt.model.ReviewCheck
import com.barezen.tnt.model.ReviewItem
import com.barezen.tnt.model.VcsFile
import com.barezen.tnt.model.VcsStatus
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.intOrNull
import kotlinx.serialization.json.jsonPrimitive
import java.net.HttpURLConnection
import java.net.URL

/** VCS 与 PR 接口客户端。 */
class VcsClient(private val baseUrl: String = AuthClient.DEFAULT_BASE_URL) {

    /** 在 IO 线程获取 PR 列表并解析为审查条目。 */
    suspend fun pullRequests(): List<ReviewItem> = withContext(Dispatchers.IO) {
        // 兼容接口返回数组，或包含 prs/pullRequests 包装对象两种格式。
        val root = get("/api/review/prs")
        val array = when (root) {
            is JsonArray -> root
            is JsonObject -> (root["prs"] as? JsonArray) ?: (root["pullRequests"] as? JsonArray) ?: JsonArray(emptyList())
            else -> JsonArray(emptyList())
        }
        array.mapNotNull { el -> (el as? JsonObject)?.let { parsePullRequest(it) } }
    }

    /** 获取当前工作区版本控制状态与文件变更列表。 */
    suspend fun status(): VcsStatus = withContext(Dispatchers.IO) {
        val root = get("/api/vcs/status") as? JsonObject ?: JsonObject(emptyMap())
        val files = (root["files"] as? JsonArray).orEmpty().mapNotNull { el ->
            val f = el as? JsonObject ?: return@mapNotNull null
            val path = f.str("path") ?: return@mapNotNull null
            VcsFile(
                path = path,
                oldPath = f.str("oldPath").orEmpty(),
                status = f.str("status").orEmpty(),
                staged = f.bool("staged") ?: false,
                additions = f.int("additions") ?: 0,
                deletions = f.int("deletions") ?: 0,
                untracked = f.bool("untracked") ?: false,
            )
        }
        VcsStatus(
            workspace = root.str("workspace").orEmpty(),
            isRepo = root.bool("isRepo") ?: false,
            branch = root.str("branch").orEmpty(),
            files = files,
        )
    }

    /** 将 PR JSON 解析为 [ReviewItem]，标题为空时返回 null。 */
    private fun parsePullRequest(o: JsonObject): ReviewItem? {
        val number = o.int("number") ?: 0
        val title = o.str("title").orEmpty().ifBlank { return null }
        val repo = o.str("repository") ?: o.str("repo") ?: ""
        val rawState = o.str("state") ?: o.str("prStatus") ?: o.str("status") ?: "open"
        // 解析检查项列表并统计通过数量。
        val checks = (o["checks"] as? JsonArray).orEmpty().mapNotNull { el ->
            val c = el as? JsonObject ?: return@mapNotNull null
            ReviewCheck(
                name = c.str("name") ?: return@mapNotNull null,
                status = normalizeCheckStatus(c.str("status") ?: c.str("conclusion") ?: ""),
                duration = c.str("duration").orEmpty(),
            )
        }
        // 优先使用服务端 ciStatus，否则根据检查项状态推断整体 CI 状态。
        val passed = checks.count { it.status == "passed" }
        val ciStatus = normalizeCiStatus(o.str("ciStatus") ?: o.str("checksStatus").orEmpty())
            ?: when {
                checks.isEmpty() -> "pending"
                checks.any { it.status == "failed" } -> "failing"
                checks.all { it.status == "passed" } -> "passing"
                checks.any { it.status == "running" } -> "running"
                else -> "queued"
            }
        // 更新时间优先取 updatedAt，其次 createdAt。
        val updatedAt = parseTimestampMillis(o["updatedAt"])
            ?: parseTimestampMillis(o["createdAt"])
            ?: 0L
        return ReviewItem(
            id = o.str("id")?.takeIf { it.isNotBlank() } ?: "pr-${repo.ifBlank { "repo" }}-$number",
            repo = repo,
            number = number,
            title = title,
            author = o.str("author").orEmpty(),
            branch = o.str("branch").orEmpty(),
            baseBranch = o.str("base") ?: o.str("baseBranch") ?: "",
            additions = o.int("additions") ?: 0,
            deletions = o.int("deletions") ?: 0,
            filesChanged = o.int("changedFiles") ?: o.int("filesChanged") ?: 0,
            prStatus = normalizePrState(rawState),
            ciStatus = ciStatus,
            checksPassed = o.int("checksPassed") ?: passed,
            checksTotal = o.int("checksTotal") ?: checks.size,
            updatedAt = updatedAt,
            description = o.str("body") ?: o.str("description") ?: "",
            checks = checks,
            url = o.str("url").orEmpty(),
        )
    }

    /** 归一化 PR 状态为展示用标题格式。 */
    private fun normalizePrState(raw: String): String = when (raw.trim().lowercase()) {
        "merged" -> "Merged"
        "closed" -> "Closed"
        "draft" -> "Draft"
        else -> "Open"
    }

    /** 将各平台检查状态归一化为 passed/failed/running/queued。 */
    private fun normalizeCheckStatus(raw: String): String = when (raw.trim().lowercase()) {
        "success", "passed", "passing", "completed" -> "passed"
        "failure", "failed", "failing", "error" -> "failed"
        "running", "in_progress" -> "running"
        "queued", "pending", "waiting" -> "queued"
        else -> raw.trim().lowercase()
    }

    /** 归一化整体 CI 状态，无法识别时返回 null。 */
    private fun normalizeCiStatus(raw: String): String? = when (raw.trim().lowercase()) {
        "passing", "success", "passed" -> "passing"
        "failing", "failure", "failed", "error" -> "failing"
        "pending", "queued", "waiting" -> "pending"
        "running", "in_progress" -> "running"
        else -> null
    }

    /** 在 IO 线程发送 GET 请求并解析 JSON，失败时抛出 [VcsException]。 */
    private suspend fun get(path: String): JsonElement = withContext(Dispatchers.IO) {
        val conn = (URL(baseUrl.trimEnd('/') + path).openConnection() as HttpURLConnection).apply {
            requestMethod = "GET"
            connectTimeout = 5_000
            readTimeout = 10_000
            setRequestProperty("Accept", "application/json")
        }
        try {
            // 非 2xx 响应抛出异常，空响应返回空对象。
            val code = conn.responseCode
            val stream = if (code in 200..299) conn.inputStream else conn.errorStream
            val text = stream?.bufferedReader()?.use { it.readText() }.orEmpty()
            if (code !in 200..299) throw VcsException("Request failed ($code)")
            if (text.isBlank()) JsonObject(emptyMap()) else Json.parseToJsonElement(text)
        } catch (e: VcsException) {
            throw e
        } catch (e: Exception) {
            throw VcsException("Cannot reach server")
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

    /** 读取 JSON 整数字段，兼容数字与字符串形式。 */
    private fun JsonObject.int(key: String): Int? {
        val value = this[key] ?: return null
        if (value is JsonNull) return null
        return (value as? JsonPrimitive)?.let { it.intOrNull ?: it.contentOrNull?.toIntOrNull() }
    }

    /** 读取 JSON 布尔字段。 */
    private fun JsonObject.bool(key: String): Boolean? {
        val value = this[key] ?: return null
        if (value is JsonNull) return null
        return (value as? JsonPrimitive)?.contentOrNull?.toBooleanStrictOrNull()
    }
}

/** VCS 接口请求失败时抛出的异常。 */
class VcsException(message: String) : Exception(message)
