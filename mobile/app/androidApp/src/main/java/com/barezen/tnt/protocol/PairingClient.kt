package com.barezen.tnt.protocol

// 配对客户端：通过 TntPair 中继接口完成机器/设备发现、配对码申请、状态查询与中继会话解析。

import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put
import java.net.HttpURLConnection
import java.net.URL
import java.net.URLEncoder

/** 配对接口请求失败时抛出的异常。 */
class PairingException(message: String) : Exception(message)

/** 配对主机信息：机器 ID、名称、平台、在线状态及其 IDE 列表。 */
data class PairingMachine(
    val machineId: String,
    val name: String,
    val platform: String,
    val online: Boolean,
    val ides: List<PairingIde>,
)

/** 主机上的 IDE 实例信息：ID、名称、项目列表与在线状态。 */
data class PairingIde(
    val ideInstanceId: String,
    val name: String,
    val projects: List<String>,
    val online: Boolean,
)

/** 已注册的移动设备信息。 */
data class PairingDevice(
    val deviceId: String,
    val displayName: String,
    val platform: String,
)

/** 配对码响应：配对码、过期秒数、中继地址与二维码内容。 */
data class PairingCode(
    val code: String,
    val expiresInSeconds: Int,
    val relayUrl: String,
    val qrPayload: String,
)

/** 配对状态阶段：等待、已配对、被拒绝、已过期或未知。 */
enum class PairingPhase { Waiting, Paired, Rejected, Expired, Unknown }

/** 解析后的配对状态：阶段、原始值、机器/IDE 标识和中继会话授权。 */
data class PairingStatus(
    val phase: PairingPhase,
    val raw: String,
    val machineId: String? = null,
    val ideInstanceId: String? = null,
    val relaySession: RelaySessionGrant? = null,
    val hostPublicKey: String? = null,
)

/** 中继会话授权：会话 ID、中继地址、令牌、过期时间和协议。 */
data class RelaySessionGrant(
    val sid: String,
    val relayUrl: String,
    val token: String,
    val expiresAt: Long,
    val protocol: String,
)

/** 连接请求：请求 ID、机器、IDE 实例与中继会话授权。 */
data class ConnectRequest(
    val requestId: String,
    val machineId: String,
    val ideInstanceId: String,
    val relaySession: RelaySessionGrant?,
)

/** TntPair 中继 API（`/link-pair/v0`）的 REST 客户端。 */
class PairingClient(private val baseUrl: String = DEFAULT_BASE_URL) {

    /** 获取可配对机器列表。 */
    suspend fun listMachines(): List<PairingMachine> {
        val root = get("/link-pair/v0/machines")
        val array = root.asArray("machines")
        return array.mapNotNull { it as? JsonObject }.map(::parseMachine)
    }

    /** 获取已注册设备列表。 */
    suspend fun listDevices(): List<PairingDevice> {
        val root = get("/link-pair/v0/devices")
        val array = root.asArray("devices")
        return array.mapNotNull { it as? JsonObject }.mapNotNull { obj ->
            val id = obj.str("deviceId") ?: obj.str("id") ?: return@mapNotNull null
            PairingDevice(
                deviceId = id,
                displayName = obj.str("displayName") ?: obj.str("name") ?: "",
                platform = obj.str("platform") ?: "",
            )
        }
    }

    /** 注册移动设备并返回设备 ID。 */
    suspend fun registerDevice(
        installationKey: String,
        platform: String,
        displayName: String,
        model: String,
    ): String {
        val root = post("/link-pair/v0/devices", buildJsonObject {
            put("installationKey", installationKey)
            put("platform", platform)
            put("displayName", displayName)
            put("model", model)
        })
        return root.str("deviceId") ?: root.str("id") ?: throw PairingException("Missing deviceId")
    }

    /** 申请配对码（可选指定主机或设备）。 */
    suspend fun requestPairingCode(hostId: String? = null, deviceId: String? = null): PairingCode {
        val root = post("/link-pair/v0/pairing", buildJsonObject {
            if (hostId != null) put("hostId", hostId)
            if (deviceId != null) put("deviceId", deviceId)
        })
        val code = root.str("code") ?: throw PairingException("Missing pairing code")
        return PairingCode(
            code = code,
            expiresInSeconds = root.int("expiresInSeconds") ?: 300,
            relayUrl = root.str("relayUrl") ?: "",
            qrPayload = root.str("qrPayload") ?: code,
        )
    }

    /** 查询指定配对码的当前配对状态。 */
    suspend fun pairingStatus(code: String): PairingStatus {
        val root = get("/link-pair/v0/pairing?code=${URLEncoder.encode(code, "UTF-8")}")
        return parseStatus(root as? JsonObject ?: JsonObject(emptyMap()), code)
    }

    /** 提交扫码得到的配对码，把本机登记为已配对设备。 */
    suspend fun claimPairing(
        code: String,
        deviceId: String,
        displayName: String,
        platform: String = "android",
        publicKey: String = "",
    ): Boolean {
        val payload = buildJsonObject {
            put("code", code)
            put("deviceId", deviceId)
            put("displayName", displayName)
            put("platform", platform)
            if (publicKey.isNotBlank()) put("publicKey", publicKey)
        }
        return runCatching { post("/link-pair/v0/pairing/claim", payload) }.isSuccess
    }

    /** 获取连接请求列表。 */
    suspend fun listConnectRequests(): List<ConnectRequest> {
        val root = get("/link-pair/v0/connect-requests")
        val array = root.asArray("requests", "connectRequests", "items")
        return array.mapNotNull { it as? JsonObject }.mapNotNull(::parseConnectRequest)
    }

    /** 创建到指定机器/IDE 的连接请求。 */
    suspend fun createConnectRequest(
        machineId: String,
        ideInstanceId: String,
        deviceId: String,
        protocol: String = "ahp",
    ): ConnectRequest {
        val root = post("/link-pair/v0/connect-requests", buildJsonObject {
            put("machineId", machineId)
            put("ideInstanceId", ideInstanceId)
            put("deviceId", deviceId)
            put("protocol", protocol)
        })
        return parseConnectRequest(root) ?: throw PairingException("Missing connect request")
    }

    /** 解析主机 JSON，兼容多种字段命名。 */
    private fun parseMachine(obj: JsonObject): PairingMachine {
        val machineId = obj.str("machineId") ?: obj.str("id") ?: ""
        val name = obj.str("name") ?: obj.str("displayName") ?: obj.str("hostname") ?: machineId
        val platform = obj.str("platform") ?: obj.str("os") ?: "linux"
        val online = obj.bool("online") ?: true
        // 解析该主机下的 IDE 实例及其项目列表。
        val ides = (obj["ides"] as? JsonArray)?.mapNotNull { it as? JsonObject }?.map { ide ->
            val ideId = ide.str("ideInstanceId") ?: ide.str("id") ?: ""
            val ideName = ide.str("name") ?: ide.str("ideName") ?: ide.str("productCode") ?: "IDE"
            val projects = (ide["projects"] as? JsonArray)?.mapNotNull { p ->
                when (p) {
                    is JsonPrimitive -> p.contentOrNull
                    is JsonObject -> p.str("displayName") ?: p.str("name") ?: p.str("projectId")
                    else -> null
                }
            }.orEmpty()
            PairingIde(
                ideInstanceId = ideId,
                name = ideName,
                projects = projects,
                online = ide.bool("online") ?: online,
            )
        }.orEmpty()
        return PairingMachine(machineId, name, platform, online, ides)
    }

    /** 解析配对状态响应，兼容嵌套与外层多种结构。 */
    private fun parseStatus(root: JsonObject, code: String): PairingStatus {
        val nested = (root["pairing"] as? JsonObject) ?: (root["status"] as? JsonObject)
        val pairings = root["pairings"] as? JsonObject
        val rawValue: String? = when {
            nested != null -> nested.str("status") ?: nested.str("state")
            pairings != null -> when (val entry = pairings[code]) {
                is JsonPrimitive -> entry.contentOrNull
                is JsonObject -> entry.str("status") ?: entry.str("state")
                else -> pairings.values.firstOrNull()?.let { element ->
                    when (element) {
                        is JsonPrimitive -> element.contentOrNull
                        is JsonObject -> element.str("status") ?: element.str("state")
                        else -> null
                    }
                }
            }
            else -> root.str("status") ?: root.str("state")
        }
        // 取出原始状态字符串并推断对应阶段。
        val raw = rawValue ?: "waiting"
        val source = nested ?: root
        val machineId = source.str("machineId")
        val ideInstanceId = source.str("ideInstanceId")
        val relay = (source["relaySession"] as? JsonObject)?.let(::parseRelaySession)
        // 主机公钥可能位于嵌套配对对象、顶层或 e2ee 对象中。
        val e2ee = root["e2ee"] as? JsonObject
        val hostPublicKey = nested?.str("hostPublicKey")
            ?: root.str("hostPublicKey")
            ?: e2ee?.str("hostPublicKey")
        return PairingStatus(
            // 将服务端状态字符串映射为配对阶段枚举。
            phase = when (raw.lowercase()) {
                "paired", "approved", "accepted", "completed", "connected", "success" -> PairingPhase.Paired
                "rejected", "denied", "declined", "failed" -> PairingPhase.Rejected
                "expired", "timed_out", "timeout" -> PairingPhase.Expired
                "waiting", "pending", "pairing", "created" -> PairingPhase.Waiting
                else -> PairingPhase.Unknown
            },
            raw = raw,
            machineId = machineId,
            ideInstanceId = ideInstanceId,
            relaySession = relay,
            hostPublicKey = hostPublicKey,
        )
    }

    /** 解析连接请求对象，标识全空时返回 null。 */
    private fun parseConnectRequest(obj: JsonObject?): ConnectRequest? {
        if (obj == null) return null
        val requestId = obj.str("requestId") ?: obj.str("id") ?: ""
        val machineId = obj.str("machineId") ?: ""
        val ideInstanceId = obj.str("ideInstanceId") ?: ""
        val relay = (obj["relaySession"] as? JsonObject)?.let(::parseRelaySession)
        if (requestId.isEmpty() && machineId.isEmpty()) return null
        return ConnectRequest(requestId, machineId, ideInstanceId, relay)
    }

    /** 解析中继会话授权对象。 */
    private fun parseRelaySession(obj: JsonObject): RelaySessionGrant = RelaySessionGrant(
        sid = obj.str("sid") ?: "",
        relayUrl = obj.str("relayUrl") ?: "",
        token = obj.str("token") ?: "",
        expiresAt = obj.long("expiresAt") ?: 0L,
        protocol = obj.str("protocol") ?: "ahp",
    )

    /** 发送 GET 请求并返回 JSON。 */
    private suspend fun get(path: String): JsonElement = request("GET", path)

    /** 发送 POST 请求并保证返回 JSON 对象。 */
    private suspend fun post(path: String, body: JsonObject): JsonObject =
        request("POST", path, body) as? JsonObject ?: JsonObject(emptyMap())

    /** 在 IO 线程发送 HTTP 请求，处理错误信息与网络异常。 */
    private suspend fun request(method: String, path: String, body: JsonObject? = null): JsonElement =
        withContext(Dispatchers.IO) {
            val conn = (URL(baseUrl.trimEnd('/') + path).openConnection() as HttpURLConnection).apply {
                requestMethod = method
                connectTimeout = 5_000
                readTimeout = 10_000
                setRequestProperty("Accept", "application/json")
                if (body != null) {
                    doOutput = true
                    setRequestProperty("Content-Type", "application/json")
                }
            }
            try {
                // 写入请求体并读取响应文本。
                if (body != null) conn.outputStream.use { it.write(body.toString().toByteArray()) }
                val code = conn.responseCode
                val stream = if (code in 200..299) conn.inputStream else conn.errorStream
                val text = stream?.bufferedReader()?.use { it.readText() }.orEmpty()
                // 非 2xx 时优先解析服务端 error 字段作为异常信息。
                if (code !in 200..299) {
                    val message = runCatching {
                        Json.parseToJsonElement(text).jsonObject["error"]?.jsonPrimitive?.contentOrNull
                    }.getOrNull() ?: "Pairing request failed ($code)"
                    throw PairingException(message)
                }
                if (text.isBlank()) JsonObject(emptyMap()) else Json.parseToJsonElement(text)
            } catch (e: PairingException) {
                throw e
            } catch (e: Exception) {
                throw PairingException("Cannot reach server")
            } finally {
                conn.disconnect()
            }
        }

    /** 从数组或包装对象中提取列表，支持多个候选键。 */
    private fun JsonElement.asArray(vararg keys: String): List<JsonElement> = when (this) {
        is JsonArray -> this
        is JsonObject -> {
            for (key in keys) {
                val value = this[key]
                if (value is JsonArray) return value
                if (value is JsonObject) return value.values.toList()
            }
            emptyList()
        }
        else -> emptyList()
    }

    /** 读取 JSON 字符串字段。 */
    private fun JsonObject.str(key: String): String? {
        val value = this[key] ?: return null
        if (value is JsonNull) return null
        return (value as? JsonPrimitive)?.contentOrNull
    }

    // 读取整数、长整数与布尔字段的辅助函数。
    private fun JsonObject.int(key: String): Int? = str(key)?.toIntOrNull()
    /** 读取长整数字段。 */
    private fun JsonObject.long(key: String): Long? = str(key)?.toLongOrNull()
    /** 读取布尔字段（兼容 true/false、1/0、yes/no）。 */
    private fun JsonObject.bool(key: String): Boolean? = when (str(key)?.lowercase()) {
        "true", "1", "yes" -> true
        "false", "0", "no" -> false
        else -> null
    }

    /** 默认服务端地址。 */
    companion object {
        const val DEFAULT_BASE_URL = "https://tnt.linanwanttodo.dpdns.org:8443"
    }
}
