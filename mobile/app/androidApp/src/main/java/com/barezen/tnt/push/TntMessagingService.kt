package com.barezen.tnt.push

// FCM 推送服务：接收并处理推送令牌更新与推送消息，点击通知可深链到对应会话。

import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import androidx.core.app.NotificationCompat
import androidx.core.app.NotificationManagerCompat
import com.barezen.tnt.MainActivity
import com.barezen.tnt.R
import com.barezen.tnt.protocol.AuthClient
import com.google.firebase.messaging.FirebaseMessagingService
import com.google.firebase.messaging.RemoteMessage
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.launch
import java.util.UUID

/**
 * FCM 推送接收服务。
 * 组件在清单中静态声明，未打包 google-services.json 时不会被系统触发，
 * 但代码与构建不依赖该配置文件。
 */
class TntMessagingService : FirebaseMessagingService() {

    /** 收到新的 FCM 令牌时缓存并重新向服务端登记设备。 */
    override fun onNewToken(token: String) {
        // 新令牌先写入本地缓存，保证下次登录/重试时可用
        PushRegistrar.storeToken(applicationContext, token)
        val prefs = getSharedPreferences("tnt_prefs", Context.MODE_PRIVATE)
        val authToken = prefs.getString("auth_token", null) ?: return
        // 以服务端可用为例，令牌变更时重新登记设备（设备 ID 缺失时退回安装 ID）
        val deviceId = prefs.getString("device_id", null)
            ?: prefs.getString("installation_id", null)
            ?: UUID.randomUUID().toString()
        val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
        scope.launch {
            // 重新调用 /api/devices/register 让服务端更新推送令牌
            runCatching {
                PushRegistrar.register(
                    context = applicationContext,
                    baseUrl = AuthClient.DEFAULT_BASE_URL,
                    deviceId = deviceId,
                    displayName = PushRegistrar.deviceDisplayName(),
                    pushToken = token,
                    authToken = authToken,
                )
            }
        }
    }

    /** 收到推送消息：优先读取通知载荷，否则读取 data 中的标题与正文并弹出本地通知。 */
    override fun onMessageReceived(message: RemoteMessage) {
        // 优先使用通知载荷，其次读取 data 中的标题/正文
        val data = message.data
        val title = message.notification?.title ?: data["title"] ?: "TNT"
        val body = message.notification?.body ?: data["body"] ?: data["message"] ?: return
        // 尝试从多种字段名中解析会话 ID，用于点击通知直达对应聊天
        val sessionId = data["sessionId"] ?: data["session"] ?: data["chatId"] ?: data["chat"]
        showNotification(applicationContext, title, body, sessionId)
    }

    /** 推送通知相关常量与通知展示辅助。 */
    companion object {
        const val PUSH_CHANNEL_ID = "push_updates"

        /** 弹出本地通知，并在点击时携带 sessionId 深链到对应会话。 */
        fun showNotification(context: Context, title: String, body: String, sessionId: String?) {
            val appContext = context.applicationContext
            // 确保通知渠道已创建（低优先级，避免打断用户）
            val system = appContext.getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager
            system.createNotificationChannel(
                NotificationChannel(PUSH_CHANNEL_ID, "Push updates", NotificationManager.IMPORTANCE_DEFAULT),
            )
            // 构造点击通知的跳转意图，把 sessionId 作为额外参数交给 MainActivity
            val intent = Intent(appContext, MainActivity::class.java).apply {
                flags = Intent.FLAG_ACTIVITY_SINGLE_TOP or Intent.FLAG_ACTIVITY_CLEAR_TOP
                if (!sessionId.isNullOrBlank()) putExtra(MainActivity.EXTRA_SESSION_ID, sessionId)
            }
            val pending = PendingIntent.getActivity(
                appContext,
                sessionId?.hashCode() ?: 0,
                intent,
                PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
            )
            // 组装通知；点击后自动消失
            val notification = NotificationCompat.Builder(appContext, PUSH_CHANNEL_ID)
                .setSmallIcon(R.drawable.ic_launcher_foreground)
                .setContentTitle(title)
                .setContentText(body)
                .setStyle(NotificationCompat.BigTextStyle().bigText(body))
                .setPriority(NotificationCompat.PRIORITY_DEFAULT)
                .setAutoCancel(true)
                .setContentIntent(pending)
                .build()
            runCatching {
                NotificationManagerCompat.from(appContext).notify(
                    (sessionId ?: title).hashCode(),
                    notification,
                )
            }
        }
    }
}
