package com.barezen.tnt.push

// 推送注册器：缓存 FCM 令牌、异步获取令牌并向服务端登记设备。

import android.content.Context
import android.os.Build
import com.google.firebase.messaging.FirebaseMessaging
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import java.net.HttpURLConnection
import java.net.URL

/**
 * 推送令牌与设备注册的集中管理：
 * - 保存 FCM 令牌到本地偏好；
 * - 登录后向服务端 POST /api/devices/register 登记设备；
 * - 未打包 google-services.json 时 Firebase 不可用，所有操作静默降级。
 */
object PushRegistrar {
    // 与 TntStore 共用的偏好文件名
    private const val PREFS = "tnt_prefs"
    private const val KEY_PUSH_TOKEN = "fcm_token"
    private const val KEY_REGISTERED_TOKEN = "push_registered_token"

    /** 读取本地缓存的 FCM 令牌。 */
    fun cachedToken(context: Context): String? =
        context.applicationContext.getSharedPreferences(PREFS, Context.MODE_PRIVATE)
            .getString(KEY_PUSH_TOKEN, null)

    /** 写入 FCM 令牌到本地偏好。 */
    fun storeToken(context: Context, token: String) {
        context.applicationContext.getSharedPreferences(PREFS, Context.MODE_PRIVATE)
            .edit().putString(KEY_PUSH_TOKEN, token).apply()
    }

    /**
     * 异步获取 FCM 令牌，失败时回退到本地缓存。
     * 未配置 Firebase 时 FirebaseMessaging.getInstance() 会抛异常，这里统一捕获。
     */
    fun fetchToken(context: Context, onResult: (String?) -> Unit) {
        val appContext = context.applicationContext
        runCatching {
            FirebaseMessaging.getInstance().token.addOnCompleteListener { task ->
                // 成功则缓存新令牌，失败则回退到已缓存令牌
                val token = if (task.isSuccessful) task.result else null
                if (!token.isNullOrBlank()) {
                    storeToken(appContext, token)
                    onResult(token)
                } else {
                    onResult(cachedToken(appContext))
                }
            }
        }.onFailure {
            // Firebase 未初始化（缺少 google-services.json）时静默降级
            onResult(cachedToken(appContext))
        }
    }

    /**
     * 向服务端登记设备推送令牌。
     * @return 是否注册成功；令牌为空或请求失败返回 false。
     */
    suspend fun register(
        context: Context,
        baseUrl: String,
        deviceId: String,
        displayName: String,
        pushToken: String,
        authToken: String?,
    ): Boolean = withContext(Dispatchers.IO) {
        if (pushToken.isBlank()) return@withContext false
        val appContext = context.applicationContext
        val conn = runCatching {
            (URL(baseUrl.trimEnd('/') + "/api/devices/register").openConnection() as HttpURLConnection).apply {
                requestMethod = "POST"
                doOutput = true
                connectTimeout = 10_000
                readTimeout = 15_000
                setRequestProperty("Content-Type", "application/json")
                if (!authToken.isNullOrBlank()) setRequestProperty("Authorization", "Bearer $authToken")
            }
        }.getOrNull() ?: return@withContext false
        try {
            // 构造注册请求体：设备标识、显示名、平台、推送令牌与最近活跃时间
            val body = buildJsonObject {
                put("deviceId", deviceId)
                put("displayName", displayName)
                put("platform", "android")
                put("token", pushToken)
                put("lastSeen", System.currentTimeMillis() / 1000)
            }
            conn.outputStream.use { it.write(body.toString().toByteArray()) }
            val ok = conn.responseCode in 200..299
            // 注册成功后记录已上报的令牌，便于后续判断是否需要重报
            if (ok) {
                appContext.getSharedPreferences(PREFS, Context.MODE_PRIVATE)
                    .edit().putString(KEY_REGISTERED_TOKEN, pushToken).apply()
            }
            ok
        } catch (e: Exception) {
            false
        } finally {
            conn.disconnect()
        }
    }

    /** 生成设备的展示名称，供注册请求使用。 */
    fun deviceDisplayName(): String =
        listOf(Build.MANUFACTURER, Build.MODEL).filter { it.isNotBlank() }.joinToString(" ")
            .ifBlank { "Android device" }
}
