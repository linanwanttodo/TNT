package com.barezen.tnt

// 本地通知管理器：定义通知渠道，按用户偏好与权限发送审批、输入、完成和失败提醒。

import android.Manifest
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.os.Build
import androidx.core.app.NotificationCompat
import androidx.core.app.NotificationManagerCompat
import androidx.core.content.ContextCompat
import com.barezen.tnt.model.NotificationPreferences
import java.util.concurrent.atomic.AtomicInteger

/** 通知管理器：负责创建 Android 通知渠道，并根据用户偏好和权限弹出通知。 */
class NotifyManager(
    context: Context,
    private val preferences: () -> NotificationPreferences,
) {
    /** 通知类型：对应不同渠道、重要级别及用户偏好开关。 */
    enum class Kind(val channelId: String, val channelName: String, val importance: Int, val preference: (NotificationPreferences) -> Boolean) {
        APPROVAL_NEEDED("approval_needed", "Approvals", NotificationManager.IMPORTANCE_HIGH, { it.approvalNeeded }),
        INPUT_REQUIRED("input_required", "Input requested", NotificationManager.IMPORTANCE_HIGH, { it.inputRequired }),
        AGENT_FINISHED("agent_finished", "Agent finished", NotificationManager.IMPORTANCE_DEFAULT, { it.agentFinished }),
        AGENT_FAILED("agent_failed", "Agent failed", NotificationManager.IMPORTANCE_DEFAULT, { it.agentFailed }),
    }

    // 系统通知管理器与自增的通知 ID。
    private val appContext = context.applicationContext
    private val manager = NotificationManagerCompat.from(appContext)
    private val ids = AtomicInteger(1000)

    // 初始化时创建全部通知渠道。
    init {
        createChannels()
    }

    /** 为每种通知类型注册对应的系统通知渠道。 */
    fun createChannels() {
        val system = appContext.getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager
        Kind.entries.forEach { kind ->
            val channel = NotificationChannel(kind.channelId, kind.channelName, kind.importance)
            system.createNotificationChannel(channel)
        }
    }

    /** 检查通知权限：Android 13+ 需要 POST_NOTIFICATIONS 权限，且系统通知总开关已开启。 */
    fun hasPermission(): Boolean {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU &&
            ContextCompat.checkSelfPermission(appContext, Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED
        ) return false
        return manager.areNotificationsEnabled()
    }

    /** 按偏好与权限发送一条本地通知，点击后回到主界面；携带 sessionId 时直达对应聊天。 */
    fun notify(kind: Kind, title: String, body: String, sessionId: String? = null) {
        val prefs = preferences()
        // 用户关闭了该类型通知时直接返回。
        if (!kind.preference(prefs)) return
        // 缺少通知权限时直接返回。
        if (!hasPermission()) return
        // 构建点击通知后返回主界面的 PendingIntent，并把会话 ID 作为深链参数附上。
        val intent = Intent(appContext, MainActivity::class.java).apply {
            flags = Intent.FLAG_ACTIVITY_SINGLE_TOP or Intent.FLAG_ACTIVITY_CLEAR_TOP
            if (!sessionId.isNullOrBlank()) putExtra(MainActivity.EXTRA_SESSION_ID, sessionId)
        }
        val pending = PendingIntent.getActivity(
            appContext,
            0,
            intent,
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
        )
        // 构建并发送通知，异常时静默忽略。
        val notification = NotificationCompat.Builder(appContext, kind.channelId)
            .setSmallIcon(R.drawable.ic_launcher_foreground)
            .setContentTitle(title)
            .setContentText(body)
            .setStyle(NotificationCompat.BigTextStyle().bigText(body))
            .setPriority(NotificationCompat.PRIORITY_DEFAULT)
            .setAutoCancel(true)
            .setContentIntent(pending)
            .build()
        runCatching { manager.notify(ids.incrementAndGet(), notification) }
    }
}
