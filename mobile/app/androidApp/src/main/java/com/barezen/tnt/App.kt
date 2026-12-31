package com.barezen.tnt

// 应用根 Composable：初始化全局状态存储，处理权限申请、主题与语言切换、返回键导航，并在各路由页面之间切换。

import android.Manifest
import android.app.Activity
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.animation.Crossfade
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalView
import java.util.Locale
import androidx.compose.ui.unit.dp
import androidx.core.view.WindowCompat
import com.barezen.tnt.model.Appearance
import com.barezen.tnt.store.TntStore
import com.barezen.tnt.store.Route
import com.barezen.tnt.ui.TntDialogHost
import com.barezen.tnt.ui.TntSheetHost
import com.barezen.tnt.ui.components.TntSnackbarHost
import com.barezen.tnt.ui.screens.AutomationsScreen
import com.barezen.tnt.ui.screens.ChatScreen
import com.barezen.tnt.ui.screens.FeedbackScreen
import com.barezen.tnt.ui.screens.FileViewerScreen
import com.barezen.tnt.ui.screens.HomeScreen
import com.barezen.tnt.ui.screens.ManageHostsScreen
import com.barezen.tnt.ui.screens.NotificationSettingsScreen
import com.barezen.tnt.ui.screens.OnboardingScreen
import com.barezen.tnt.ui.screens.ProjectScreen
import com.barezen.tnt.ui.screens.SearchScreen
import com.barezen.tnt.ui.screens.SettingsScreen
import com.barezen.tnt.ui.screens.SshHostDetailScreen
import com.barezen.tnt.ui.screens.SubagentChatScreen
import com.barezen.tnt.ui.screens.TerminalScreen
import com.barezen.tnt.ui.theme.TntTheme
import com.barezen.tnt.ui.theme.LocalTntColors

@Composable
/** 根界面入口：连接 [TntStore] 与 Compose 界面，并统一处理附件选择、权限申请、主题、语言、返回键和弹窗/提示条。 */
fun App(
    deepLinkSessionId: String? = null,
    onDeepLinkConsumed: () -> Unit = {},
) {
    // 创建全局状态存储（随组合生命周期保留）。
    val context = LocalContext.current
    val store = remember { TntStore(context) }
    val state = store.state
    // 处理通知点击深链：登录态就绪后打开目标会话并清空待处理参数。
    LaunchedEffect(deepLinkSessionId, state.loggedIn) {
        if (!deepLinkSessionId.isNullOrBlank() && state.loggedIn) {
            store.openChatFromNotification(deepLinkSessionId)
            onDeepLinkConsumed()
        }
    }
    // 注册系统文件/图片选择器，回调交给状态存储处理。
    val attachmentPicker = rememberLauncherForActivityResult(ActivityResultContracts.GetContent()) { uri ->
        store.onAttachmentPicked(uri)
    }
    // 注册录音权限申请结果回调。
    val voicePermission = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { granted ->
        store.onVoicePermissionResult(granted)
    }
    // 注册通知权限申请结果回调（Android 13+）。
    val notificationPermission = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { granted ->
        store.onNotificationPermissionResult(granted)
    }
    // 把附件选择器启动函数注册到状态存储，供其他界面触发。
    LaunchedEffect(Unit) {
        store.registerAttachmentPicker { mime -> attachmentPicker.launch(mime) }
    }
    // 监听语音权限请求序号变化，需要时弹出录音权限申请。
    LaunchedEffect(state.voicePermissionRequestSeq) {
        if (state.voicePermissionRequestSeq > 0L && state.voicePermissionTarget != null) {
            voicePermission.launch(Manifest.permission.RECORD_AUDIO)
        }
    }
    // 监听通知权限请求序号变化，需要时弹出通知权限申请。
    LaunchedEffect(state.notificationPermissionRequestSeq) {
        if (state.notificationPermissionRequestSeq > 0L && android.os.Build.VERSION.SDK_INT >= android.os.Build.VERSION_CODES.TIRAMISU) {
            notificationPermission.launch(Manifest.permission.POST_NOTIFICATIONS)
        }
    }
    // 根据系统深色模式与用户外观偏好解析当前是否使用深色主题。
    val systemDark = isSystemInDarkTheme()
    val dark = when (state.settings.appearance) {
        Appearance.System -> systemDark
        Appearance.Dark -> true
        Appearance.Light -> false
    }
    // 按用户选择的语言创建本地化 Context，使界面文案跟随语言设置。
    val language = state.settings.language
    val localizedContext = remember(language) {
        val config = android.content.res.Configuration(context.resources.configuration)
        config.setLocale(Locale(language))
        context.createConfigurationContext(config)
    }
    // 向子树注入本地化 Context 与配置。
    CompositionLocalProvider(
        LocalContext provides localizedContext,
        LocalConfiguration provides localizedContext.resources.configuration,
    ) {
    // 应用 TNT 主题与深浅配色，并同步系统栏图标的明暗样式。
    TntTheme(dark = dark) {
        val colors = LocalTntColors.current
        val view = LocalView.current
        val activity = context as? Activity
        // 同步状态栏/导航栏图标颜色以匹配当前主题。
        SideEffect {
            if (activity != null) {
                val controller = WindowCompat.getInsetsController(activity.window, view)
                controller.isAppearanceLightStatusBars = !dark
                controller.isAppearanceLightNavigationBars = !dark
            }
        }
        // 拦截系统返回键：优先交给状态存储处理（关闭弹窗或返回上一页），未处理时退出 Activity。
        BackHandler(enabled = state.loggedIn || state.sheet != null || state.dialog != null) {
            val handled = store.back()
            if (!handled) activity?.finish()
        }
        // 根容器：铺满全屏、使用主题背景色并避让系统安全区域。
        Box(
            Modifier
                .fillMaxSize()
                .background(colors.background)
                .windowInsetsPadding(WindowInsets.safeDrawing),
        ) {
            // 未登录时显示引导/登录页。
            if (!state.loggedIn) {
                OnboardingScreen(store)
            } else {
                // 已登录时根据当前路由淡入切换到对应页面。
                Crossfade(
                    targetState = state.currentRoute,
                    animationSpec = tween(durationMillis = 160),
                    label = "screen",
                ) { route ->
                    // 按路由分发到各功能页面。
                    when (route) {
                        is Route.Home -> HomeScreen(store)
                        is Route.Project -> ProjectScreen(store, route.projectId)
                        is Route.Chat -> ChatScreen(store, route.sessionId)
                        is Route.Settings -> SettingsScreen(store)
                        is Route.NotificationSettings -> NotificationSettingsScreen(store)
                        is Route.ManageHosts -> ManageHostsScreen(store)
                        is Route.Search -> SearchScreen(store)
                        is Route.Automations -> AutomationsScreen(store)
                        is Route.Feedback -> FeedbackScreen(store)
                        is Route.FileViewer -> FileViewerScreen(store, route)
                        is Route.Terminal -> TerminalScreen(store, route)
                        is Route.Subagent -> SubagentChatScreen(store, route.sessionId, route.subagentId)
                        is Route.SshHostDetail -> SshHostDetailScreen(store, route.hostId)
                    }
                }
            }
            // 有活动底部面板时显示面板宿主。
            if (state.sheet != null) {
                TntSheetHost(store)
            }
            // 有活动对话框时显示对话框宿主。
            if (state.dialog != null) {
                TntDialogHost(store)
            }
            // 有提示条消息时在底部居中显示，执行操作后关闭。
            state.snackbar?.let { snackbar ->
                Box(Modifier.align(Alignment.BottomCenter).padding(bottom = 88.dp)) {
                    TntSnackbarHost(
                        text = snackbar.text,
                        actionLabel = snackbar.actionLabel,
                        onAction = {
                            snackbar.onAction?.invoke()
                            store.dismissSnackbar()
                        },
                    )
                }
            }
        }
    }
    }
}
