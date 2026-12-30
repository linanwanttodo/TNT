package com.barezen.tnt.protocol

// 自动化接口客户端：封装定时任务的增删改查与手动运行/执行记录查询请求。

import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.booleanOrNull
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.longOrNull
import kotlinx.serialization.json.put
import java.io.IOException
import java.net.HttpURLConnection
import java.net.URL

/** 自动化接口请求失败时抛出的异常。 */
class AutomationsException(message: String) : Exception(message)

/** 自动化任务：名称、提示词、仓库、CRON 表达式、启用状态和时间戳。 */
data class Automation(
    val id: String,
    val name: String,
    val prompt: String,
    val repo: String,
    val cron: String,
    val enabled: Boolean,
    val lastRun: Long,
    val nextRun: Long,
    val createdAt: Long,
    val updatedAt: Long,
)

/** 自动化执行记录：触发方式、状态、错误和起止时间。 */
data class AutomationRun(
    val id: String,
    val automationId: String,
    val sessionId: String,
    val trigger: String,
    val status: String,
    val error: String,
    val startedAt: Long,
    val finishedAt: Long,
)

/** 创建/更新自动化任务的表单草稿。 */
data class AutomationDraft(
    val name: String,
    val prompt: String,
    val repo: String,
    val cron: String,
    val enabled: Boolean,
)

/** 自动化接口客户端：对接 `/api/automations` 系列接口。 */
class AutomationsClient(
    private val baseUrl: String = AuthClient.DEFAULT_BASE_URL,
    private val token: String? = null,
) {

    /** 获取自动化任务列表。 */
    suspend fun list(): List<Automation> =
        request("GET", "/api/automations")["automations"]?.let(::parseAutomations).orEmpty()

    /** 创建自动化任务并返回服务端结果。 */
    suspend fun create(draft: AutomationDraft): Automation =
        parseAutomation(
            request("POST", "/api/automations", draft.toJson())["automation"]?.jsonObject
                ?: throw AutomationsException("Missing automation"),
        )

    /** 更新指定自动化任务。 */
    suspend fun update(id: String, draft: AutomationDraft): Automation =
        parseAutomation(
            request("PATCH", "/api/automations/$id", draft.toJson())["automation"]?.jsonObject
                ?: throw AutomationsException("Missing automation"),
        )

    /** 删除指定自动化任务。 */
    suspend fun delete(id: String) {
        request("DELETE", "/api/automations/$id")
    }

    /** 立即运行指定自动化任务。 */
    suspend fun run(id: String): AutomationRun =
        parseRun(
            request("POST", "/api/automations/$id/run")["run"]?.jsonObject
                ?: throw AutomationsException("Missing run"),
        )

    /** 获取指定自动化任务的执行记录。 */
    suspend fun runs(id: String): List<AutomationRun> =
        request("GET", "/api/automations/$id/runs")["runs"]?.let(::parseRuns).orEmpty()

    /** 将草稿转换为请求 JSON。 */
    private fun AutomationDraft.toJson(): JsonObject = buildJsonObject {
        put("name", name)
        put("prompt", prompt)
        put("repo", repo)
        put("cron", cron)
        put("enabled", enabled)
    }

    /** 在 IO 线程发送 HTTP 请求，统一处理鉴权、错误信息和网络异常。 */
    private suspend fun request(method: String, path: String, body: JsonObject? = null): JsonObject =
        withContext(Dispatchers.IO) {
            val conn = (URL(baseUrl.trimEnd('/') + path).openConnection() as HttpURLConnection).apply {
                requestMethod = method
                connectTimeout = 10_000
                readTimeout = 20_000
                setRequestProperty("Accept", "application/json")
                if (!token.isNullOrBlank()) setRequestProperty("Authorization", "Bearer $token")
                if (body != null) {
                    doOutput = true
                    setRequestProperty("Content-Type", "application/json")
                }
            }
            try {
                // 写入请求体并读取响应文本（成功读输入流，失败读错误流）。
                if (body != null) conn.outputStream.use { it.write(body.toString().toByteArray()) }
                val code = conn.responseCode
                val stream = if (code in 200..299) conn.inputStream else conn.errorStream
                val text = stream?.bufferedReader()?.readText().orEmpty()
                // 非 2xx 时优先解析服务端 error 字段作为异常信息。
                if (code !in 200..299) {
                    val message = runCatching {
                        Json.parseToJsonElement(text).jsonObject["error"]?.jsonPrimitive?.contentOrNull
                    }.getOrNull() ?: "Request failed ($code)"
                    throw AutomationsException(message)
                }
                // 空响应视为空对象，否则解析为 JSON 对象。
                if (text.isBlank()) buildJsonObject { } else Json.parseToJsonElement(text).jsonObject
            } catch (e: AutomationsException) {
                throw e
            } catch (e: IOException) {
                throw AutomationsException("Cannot reach server")
            } catch (e: Exception) {
                throw AutomationsException("Cannot reach server")
            } finally {
                conn.disconnect()
            }
        }

    /** 解析自动化任务数组。 */
    private fun parseAutomations(element: kotlinx.serialization.json.JsonElement): List<Automation> =
        (element as? JsonArray)?.mapNotNull { it as? JsonObject }?.map(::parseAutomation).orEmpty()

    /** 解析执行记录数组。 */
    private fun parseRuns(element: kotlinx.serialization.json.JsonElement): List<AutomationRun> =
        (element as? JsonArray)?.mapNotNull { it as? JsonObject }?.map(::parseRun).orEmpty()

    /** 将 JSON 对象解析为自动化任务模型。 */
    private fun parseAutomation(obj: JsonObject): Automation = Automation(
        id = obj.string("id"),
        name = obj.string("name"),
        prompt = obj.string("prompt"),
        repo = obj.string("repo"),
        cron = obj.string("cron"),
        enabled = obj["enabled"]?.jsonPrimitive?.booleanOrNull ?: true,
        lastRun = obj.long("lastRun"),
        nextRun = obj.long("nextRun"),
        createdAt = obj.long("createdAt"),
        updatedAt = obj.long("updatedAt"),
    )

    /** 将 JSON 对象解析为执行记录模型。 */
    private fun parseRun(obj: JsonObject): AutomationRun = AutomationRun(
        id = obj.string("id"),
        automationId = obj.string("automationId"),
        sessionId = obj.string("sessionId"),
        trigger = obj.string("trigger"),
        status = obj.string("status"),
        error = obj.string("error"),
        startedAt = obj.long("startedAt"),
        finishedAt = obj.long("finishedAt"),
    )

    /** 安全读取字符串字段，缺失或非字符串时返回空串。 */
    private fun JsonObject.string(key: String): String =
        this[key]?.jsonPrimitive?.contentOrNull.orEmpty()

    /** 安全读取长整型字段，缺失时返回 0。 */
    private fun JsonObject.long(key: String): Long =
        this[key]?.jsonPrimitive?.longOrNull ?: 0L
}
