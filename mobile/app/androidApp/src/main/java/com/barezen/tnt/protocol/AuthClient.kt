package com.barezen.tnt.protocol

// 账号接口客户端：封装登录、注册和获取当前用户信息的 HTTP 请求。

import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put
import java.io.IOException
import java.net.HttpURLConnection
import java.net.URL

/** 认证请求失败时抛出的异常，携带可读的错误信息。 */
class AuthException(message: String) : Exception(message)

/** 登录/注册成功后的会话信息：令牌、邮箱和用户名。 */
data class AuthSession(val token: String, val email: String, val name: String)

/** 账号接口客户端：对接 `/api/auth/login`、`/api/auth/register` 和 `/api/me`。 */
class AuthClient(private val baseUrl: String = DEFAULT_BASE_URL) {

    /** 使用邮箱和密码登录，返回解析后的会话信息。 */
    suspend fun login(email: String, password: String): AuthSession =
        post("/api/auth/login", buildJsonObject {
            put("email", email)
            put("password", password)
        }).let(::parseSession)

    /** 注册新账号（用户名为空时取邮箱前缀），返回会话信息。 */
    suspend fun register(email: String, password: String, name: String): AuthSession =
        post("/api/auth/register", buildJsonObject {
            put("email", email)
            put("password", password)
            put("name", name.ifBlank { email.substringBefore('@') })
        }).let(::parseSession)

    /** 携带 Bearer 令牌获取当前用户信息，失败时返回 null。 */
    suspend fun me(token: String): JsonObject? = withContext(Dispatchers.IO) {
        val conn = (URL(baseUrl.trimEnd('/') + "/api/me").openConnection() as HttpURLConnection).apply {
            requestMethod = "GET"
            setRequestProperty("Authorization", "Bearer $token")
            connectTimeout = 10_000
            readTimeout = 15_000
        }
        // 仅接受 2xx 响应并解析为 JSON 对象。
        try {
            if (conn.responseCode !in 200..299) return@withContext null
            Json.parseToJsonElement(conn.inputStream.bufferedReader().readText()).jsonObject
        } catch (e: IOException) {
            null
        } finally {
            conn.disconnect()
        }
    }

    /** 发送 JSON POST 请求；非 2xx 时抛出 [AuthException]，网络异常统一转换为不可达提示。 */
    private suspend fun post(path: String, body: JsonObject): JsonObject = withContext(Dispatchers.IO) {
        val conn = (URL(baseUrl.trimEnd('/') + path).openConnection() as HttpURLConnection).apply {
            requestMethod = "POST"
            doOutput = true
            connectTimeout = 10_000
            readTimeout = 20_000
            setRequestProperty("Content-Type", "application/json")
        }
        try {
            // 写入请求体并读取响应文本（成功读输入流，失败读错误流）。
            conn.outputStream.use { it.write(body.toString().toByteArray()) }
            val code = conn.responseCode
            val stream = if (code in 200..299) conn.inputStream else conn.errorStream
            val text = stream?.bufferedReader()?.readText().orEmpty()
            // 非 2xx 时优先解析服务端返回的 error 字段作为异常信息。
            if (code !in 200..299) {
                val message = runCatching {
                    Json.parseToJsonElement(text).jsonObject["error"]?.jsonPrimitive?.contentOrNull
                }.getOrNull() ?: "Request failed ($code)"
                throw AuthException(message)
            }
            Json.parseToJsonElement(text).jsonObject
        } catch (e: AuthException) {
            throw e
        } catch (e: Exception) {
            throw AuthException("Cannot reach server")
        } finally {
            conn.disconnect()
        }
    }

    /** 从响应 JSON 中提取 token 和用户信息，缺失 token 时视为失败。 */
    private fun parseSession(root: JsonObject): AuthSession {
        val token = root["token"]?.jsonPrimitive?.contentOrNull ?: throw AuthException("Missing token")
        val user = root["user"]?.jsonObject
        return AuthSession(
            token = token,
            email = user?.get("email")?.jsonPrimitive?.contentOrNull ?: "",
            name = user?.get("name")?.jsonPrimitive?.contentOrNull ?: "",
        )
    }

    /** 默认服务端地址。 */
    companion object {
        const val DEFAULT_BASE_URL = "https://tnt.linanwanttodo.dpdns.org:8443"
    }
}
