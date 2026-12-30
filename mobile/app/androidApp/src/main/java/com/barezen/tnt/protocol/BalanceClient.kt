package com.barezen.tnt.protocol

import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import java.net.HttpURLConnection
import java.net.URL

/** 各模型厂商余额/额度来源：使用用户自己的 API Key 在本地直连查询。 */
enum class BalanceProvider(val id: String, val label: String, val hint: String) {
    DeepSeek("deepseek", "DeepSeek 余额", "https://api.deepseek.com/user/balance"),
    OpenAI("openai", "OpenAI 额度", "需要 Organization Admin Key（/v1/organization/costs）"),
    Anthropic("anthropic", "Anthropic 额度", "需要 Admin Key（/v1/organizations/credits）"),
    Moonshot("moonshot", "Kimi / Moonshot 余额", "https://api.moonshot.cn/v1/users/me/balance"),
    SiliconFlow("siliconflow", "SiliconFlow 余额", "https://api.siliconflow.cn/v1/user/info");

    companion object {
        fun of(id: String): BalanceProvider = entries.firstOrNull { it.id == id } ?: DeepSeek
    }
}

/** 余额查询客户端：直连各家接口，返回可读文本（金额或错误信息）。 */
class BalanceClient {

    suspend fun fetch(provider: String, apiKey: String): String = withContext(Dispatchers.IO) {
        when (BalanceProvider.of(provider)) {
            BalanceProvider.DeepSeek -> deepSeek(apiKey)
            BalanceProvider.Moonshot -> getJson("https://api.moonshot.cn/v1/users/me/balance", apiKey) { root ->
                val data = root["data"]?.jsonObject
                val amount = data?.get("available_balance")?.jsonPrimitive?.contentOrNull ?: "0"
                "¥$amount"
            }
            BalanceProvider.SiliconFlow -> getJson("https://api.siliconflow.cn/v1/user/info", apiKey) { root ->
                val data = root["data"]?.jsonObject
                val balance = data?.get("balance")?.jsonPrimitive?.contentOrNull
                val charge = data?.get("chargeBalance")?.jsonPrimitive?.contentOrNull
                "¥${balance ?: charge ?: "0"}"
            }
            BalanceProvider.OpenAI -> openAi(token = apiKey)
            BalanceProvider.Anthropic -> anthropic(apiKey)
        }
    }

    /** DeepSeek 官方余额接口 /user/balance。 */
    private fun deepSeek(apiKey: String): String = getJson("https://api.deepseek.com/user/balance", apiKey) { root ->
        val infos = root["balance_infos"]?.jsonArray
        val parts = infos?.mapNotNull { el ->
            val o = el.jsonObject
            val currency = o["currency"]?.jsonPrimitive?.contentOrNull ?: ""
            val total = o["total_balance"]?.jsonPrimitive?.contentOrNull ?: "0"
            if (currency.uppercase() == "CNY") "¥$total" else "$currency $total"
        }.orEmpty()
        (if (parts.isEmpty()) listOf("¥0") else parts).joinToString(" / ")
    }

    /** OpenAI 组织用量：需要 Admin Key，未提供时给出可读提示。 */
    private fun openAi(token: String): String {
        val url = "https://api.openai.com/v1/organization/costs?limit=1"
        return runCatching {
            val conn = open(url, token, mapOf("Content-Type" to "application/json"))
            val code = conn.responseCode
            val text = (if (code in 200..299) conn.inputStream else conn.errorStream)?.bufferedReader()?.readText().orEmpty()
            conn.disconnect()
            if (code !in 200..299) return "查询失败（$code）：请使用 Organization Admin Key"
            val root = Json.parseToJsonElement(text).jsonObject
            val amount = root["data"]?.jsonArray?.firstOrNull()?.jsonObject
                ?.get("results")?.jsonArray?.firstOrNull()?.jsonObject
                ?.get("amount")?.jsonObject
                ?.get("value")?.jsonPrimitive?.contentOrNull ?: "0"
            "已用 \\$$amount"
        }.getOrElse { "网络错误：${it.message ?: "未知"}" }
    }

    /** Anthropic 额度：需要 Admin Key，官方目前只提供管理员级用量接口。 */
    private fun anthropic(apiKey: String): String {
        return runCatching {
            val conn = open("https://api.anthropic.com/v1/organizations/credits", apiKey, mapOf("anthropic-version" to "2023-06-01"))
            val code = conn.responseCode
            val text = (if (code in 200..299) conn.inputStream else conn.errorStream)?.bufferedReader()?.readText().orEmpty()
            conn.disconnect()
            if (code !in 200..299) return "查询失败（$code）：需要 Admin Key"
            val root = Json.parseToJsonElement(text).jsonObject
            val remaining = root["remaining_credit"]?.jsonPrimitive?.contentOrNull ?: root["credits"]?.jsonPrimitive?.contentOrNull
            if (remaining != null) "剩余 \\$$remaining" else "已连接"
        }.getOrElse { "网络错误：${it.message ?: "未知"}" }
    }

    private fun open(url: String, apiKey: String, headers: Map<String, String>): HttpURLConnection =
        (URL(url).openConnection() as HttpURLConnection).apply {
            requestMethod = "GET"
            connectTimeout = 10_000
            readTimeout = 15_000
            setRequestProperty("Authorization", "Bearer $apiKey")
            headers.forEach { (k, v) -> setRequestProperty(k, v) }
        }

    private fun getJson(url: String, apiKey: String, parse: (JsonObject) -> String): String {
        return runCatching {
            val conn = open(url, apiKey, emptyMap())
            val code = conn.responseCode
            val text = (if (code in 200..299) conn.inputStream else conn.errorStream)?.bufferedReader()?.readText().orEmpty()
            conn.disconnect()
            if (code !in 200..299) return "查询失败（$code）：请检查密钥"
            parse(Json.parseToJsonElement(text).jsonObject)
        }.getOrElse { "网络错误：${it.message ?: "未知"}" }
    }
}
