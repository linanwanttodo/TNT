package com.barezen.tnt

// 应用入口：承载整个 Compose 界面的 Activity，并处理通知点击深链。

import android.content.Intent
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue

/** 主 Activity：开启边到边显示、挂载根 Composable，并把通知深链会话 ID 传给界面。 */
class MainActivity : ComponentActivity() {
    // 通知点击携带的会话 ID，等待登录态就绪后打开对应聊天
    private var pendingSessionId by mutableStateOf<String?>(null)

    /** 创建界面时启用沉浸式布局，读取深链参数并挂载根 Composable。 */
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()
        // 冷启动时读取通知或外部意图带来的深链参数
        pendingSessionId = intent?.getStringExtra(EXTRA_SESSION_ID)
        setContent {
            App(
                deepLinkSessionId = pendingSessionId,
                onDeepLinkConsumed = { pendingSessionId = null },
            )
        }
    }

    /** 应用已存活时接收到新的通知点击意图，更新待打开的会话 ID。 */
    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        // 应用已存活时点击通知，通过 onNewIntent 接收新的会话 ID
        setIntent(intent)
        intent.getStringExtra(EXTRA_SESSION_ID)?.let { pendingSessionId = it }
    }

    /** 常量定义：通知深链传递会话 ID 的 Extra 键。 */
    companion object {
        const val EXTRA_SESSION_ID = "sessionId"
    }
}
