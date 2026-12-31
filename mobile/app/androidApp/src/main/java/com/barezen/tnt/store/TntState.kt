package com.barezen.tnt.store

// 应用状态模型：定义导航路由、弹层/对话框、确认动作和全局 [TntState] 数据结构。

import androidx.compose.runtime.Immutable
import com.barezen.tnt.model.AgentInfo
import com.barezen.tnt.model.AppSettings
import com.barezen.tnt.model.Attachment
import com.barezen.tnt.model.DiscoveredHost
import com.barezen.tnt.model.ListOptions
import com.barezen.tnt.model.PairedHost
import com.barezen.tnt.model.ProjectInfo
import com.barezen.tnt.model.ReviewItem
import com.barezen.tnt.model.Session
import com.barezen.tnt.model.SnackbarMessage
import com.barezen.tnt.model.TerminalSession
import com.barezen.tnt.model.VcsStatus

/** 应用页面路由：主页、项目、会话、设置、通知、主机、搜索、自动化、反馈与文件查看。 */
sealed interface Route {
    /** 主页路由。 */
    data object Home : Route
    /** 项目详情页路由，携带项目 ID。 */
    data class Project(val projectId: String) : Route
    /** 会话聊天页路由，携带会话 ID。 */
    data class Chat(val sessionId: String) : Route
    /** 设置页路由。 */
    data object Settings : Route
    /** 通知设置页路由。 */
    data object NotificationSettings : Route
    /** 主机管理页路由。 */
    data object ManageHosts : Route
    /** 搜索页路由。 */
    data object Search : Route
    /** 自动化任务页路由。 */
    data object Automations : Route
    /** 反馈页路由。 */
    data object Feedback : Route
    /** 文件查看页路由：文件路径与可选的已加载内容。 */
    data class FileViewer(val path: String, val content: String? = null) : Route
    /** 终端页路由：终端会话 ID 与标题。 */
    data class Terminal(val terminalId: String, val title: String = "") : Route
    /** 子代理只读对话页路由：父会话 ID 与子代理 ID。 */
    data class Subagent(val sessionId: String, val subagentId: String) : Route
    /** 手机本地 SSH 主机监控详情页。 */
    data class SshHostDetail(val hostId: String) : Route
}

/** 会话配置弹层的分页：主设置、智能体、模型、模式。 */
enum class ConfigurePage { Main, Agent, Model, Mode, Option }

/** 任务详情弹层的标签页：大纲、变更、提交。 */
enum class DetailTab { Outline, Changes, Commits }

/** 输入草稿所属的目标类型：主页、项目或会话。 */
enum class TargetKind { Home, Project, Chat }

/** 输入目标标识：类型及可选的会话/项目 ID。 */
data class ComposerTarget(val kind: TargetKind, val id: String? = null)

/** 输入区附件错误提示：所属目标、错误文案以及是否为超出大小限制。 */
data class AttachmentError(
    val target: ComposerTarget,
    val message: String,
    val tooLarge: Boolean = false,
)

/** 底部弹层类型：配置、列表选项、附件来源、任务菜单/详情/工具、队列、配对等。 */
sealed interface TntSheet {
    /** 会话/草稿配置弹层。 */
    data class Configure(val sessionId: String?, val page: ConfigurePage = ConfigurePage.Main, val optionId: String? = null) : TntSheet
    /** 子代理列表弹层。 */
    data class Subagents(val sessionId: String) : TntSheet
    /** 任务列表选项弹层。 */
    data class ListOptionsSheet(val projectId: String? = null) : TntSheet
    /** 附件来源选择弹层。 */
    data class AttachmentSource(val target: ComposerTarget) : TntSheet
    /** 任务操作菜单弹层。 */
    data class TaskMenu(val sessionId: String) : TntSheet
    /** 任务详情弹层，可指定初始标签页。 */
    data class TaskDetails(val sessionId: String, val tab: DetailTab = DetailTab.Outline) : TntSheet
    /** 工具详情弹层。 */
    data class ToolDetail(val sessionId: String, val toolCallId: String) : TntSheet
    /** 队列弹层。 */
    data class Queue(val sessionId: String) : TntSheet
    /** 排队消息操作弹层。 */
    data class QueueMessageActions(val sessionId: String, val messageId: String) : TntSheet
    /** 设备配对弹层。 */
    data class Pairing(
        val hostId: String?,
        val hostName: String,
        val hostIcon: String,
        val code: String,
        val startedAt: Long,
    ) : TntSheet
    /** 远程页「+」弹层：先选 SSH/终端，SSH 再选主机后确认连接。 */
    data class RemoteAdd(val step: Int = 0, val hostId: String? = null) : TntSheet
    /** 环境选择弹层。 */
    data class EnvironmentPicker(val fromSettings: Boolean = false) : TntSheet
    /** 模型详情弹层。 */
    data class ModelDetails(val agentId: String, val modelId: String) : TntSheet
    /** 项目选择弹层。 */
    data class Projects(val selected: String? = null) : TntSheet
    /** PR 审查详情弹层。 */
    data class ReviewDetail(val reviewId: String) : TntSheet
    /** 会话用量弹层。 */
    data class SessionUsage(val sessionId: String) : TntSheet
    /** 余额来源设置弹层：添加/删除各厂商 API Key。 */
    data object BalanceSettings : TntSheet
    /** 主页 '+' 菜单弹层：新建会话或新建终端。 */
    data object HomeMenu : TntSheet
}

/** 对话框类型：重命名、确认、提示、浏览器不可用、语音失败、队列消息重命名和新任务错误。 */
sealed interface TntDialog {
    /** 重命名任务对话框。 */
    data class RenameTask(val sessionId: String, val currentTitle: String) : TntDialog
    /** 确认对话框：标题、消息、按钮文案、危险样式、动作类型与载荷。 */
    data class Confirm(
        val title: String,
        val message: String,
        val confirmLabel: String,
        val cancelLabel: String = "Cancel",
        val danger: Boolean = false,
        val action: ConfirmAction,
        val payload: String? = null,
    ) : TntDialog
    /** 普通提示对话框。 */
    data class Alert(val title: String, val message: String, val buttonLabel: String = "OK") : TntDialog
    /** 浏览器不可用提示。 */
    data object BrowserUnavailable : TntDialog
    /** 语音采集失败提示。 */
    data class VoiceFailed(val message: String = "Try again. If microphone access is disabled, allow it in Settings.") : TntDialog
    /** 重命名排队消息对话框。 */
    data class RenameQueueMessage(val sessionId: String, val messageId: String, val currentText: String) : TntDialog
    /** 新建任务失败提示。 */
    data class NewTaskError(val message: String) : TntDialog
}

/** 确认对话框中可执行的操作类型。 */
enum class ConfirmAction {
    LogOut,
    ResetPairings,
    ForgetHost,
    DeleteTask,
    ArchiveTask,
    UnarchiveTask,
    ClearQueue,
    DeleteQueueMessage,
    StopTurn,
    ResetListOptions,
}

/** 消息发送方式：直接发送、加入队列或引导当前回合。 */
enum class SendMode { Send, Queue, Steer }

/** 语音采集状态：目标输入、录音/转写标志和开始时间。 */
data class VoiceCaptureState(
    val target: ComposerTarget? = null,
    val recording: Boolean = false,
    val transcribing: Boolean = false,
    val startedAt: Long = 0L,
)

/** 设备配对运行时状态：主机信息、配对码、过期时间与状态。 */
data class PairingRuntimeState(
    val hostId: String? = null,
    val hostName: String = "",
    val hostIcon: String = "desktop",
    val code: String = "",
    val startedAt: Long = 0L,
    val expiresAt: Long = 0L,
    val status: String = "waiting",
)

/** 全局界面状态：导航栈、登录态、设置、智能体、项目、会话、主机、弹层、草稿和权限状态。 */
@Immutable
data class TntState(
    val loggedIn: Boolean = false,
    val tab: com.barezen.tnt.model.TntTab = com.barezen.tnt.model.TntTab.Review,
    val routes: List<Route> = listOf(Route.Home),
    val settings: AppSettings = AppSettings(),
    val listOptions: ListOptions = ListOptions(),
    // 仓库工作分组中已折叠的仓库集合。
    val collapsedRepos: Set<String> = emptySet(),
    val agents: List<AgentInfo> = emptyList(),
    val projects: List<ProjectInfo> = emptyList(),
    val sessions: List<Session> = emptyList(),
    // 服务端报告的桌面终端会话列表（root/terminalsChanged）。
    val terminals: List<TerminalSession> = emptyList(),
    // 正在展示离线磁盘缓存的会话集合，重连并成功刷新后移除。
    val offlineCachedSessions: Set<String> = emptySet(),
    val reviewPrs: List<ReviewItem> = emptyList(),
    // 已配置的余额来源与最近一次查询结果（按 provider id）。
    val balances: List<com.barezen.tnt.model.BalanceAccount> = emptyList(),
    val balanceResults: Map<String, String> = emptyMap(),
    val vcsStatus: VcsStatus? = null,
    val reviewLoading: Boolean = false,
    val reviewLoaded: Boolean = false,
    val reviewError: String? = null,
    val hosts: List<PairedHost> = emptyList(),
    // 手机本地 SSH 监控主机配置与实时采集结果（仅本机存储，不经过服务端）。
    val sshHosts: List<com.barezen.tnt.ssh.SshHost> = emptyList(),
    val sshData: Map<String, com.barezen.tnt.ssh.SshHostData> = emptyMap(),
    // 手机本地保存的每主机历史采样（最近若干条，用于绘制时序曲线）。
    val sshHistory: Map<String, List<com.barezen.tnt.ssh.SshSample>> = emptyMap(),
    /** 当前选中的已配对主机 ID。 */
    val selectedHostId: String? = null,
    val discoveredHosts: List<DiscoveredHost> = emptyList(),
    val sheet: TntSheet? = null,
    val dialog: TntDialog? = null,
    val snackbar: SnackbarMessage? = null,
    val searchQuery: String = "",
    val searchActive: Boolean = false,
    // 搜索页结果列表、加载标记与结果来源（服务端或本地回退）。
    val searchResults: List<Session> = emptyList(),
    val searchLoading: Boolean = false,
    val searchFromServer: Boolean = false,
    val homeDraft: String = "",
    val homeAttachments: List<Attachment> = emptyList(),
    val projectDrafts: Map<String, String> = emptyMap(),
    val projectAttachments: Map<String, List<Attachment>> = emptyMap(),
    val chatAttachments: Map<String, List<Attachment>> = emptyMap(),
    val draftAgentId: String = "claude-code",
    val draftModelId: String = "claude-opus-5-5",
    val draftEffort: String = "High",
    val draftMode: String = "",
    val draftUltracode: Boolean = false,
    val selectedRepoCard: String? = null,
    val voice: VoiceCaptureState = VoiceCaptureState(),
    val voicePermissionTarget: ComposerTarget? = null,
    val voicePermissionRequestSeq: Long = 0L,
    val pairing: PairingRuntimeState? = null,
    val notificationPermissionGranted: Boolean = true,
    val notificationPermissionRequestSeq: Long = 0L,
    val refreshing: Boolean = false,
    val lastAttachmentError: String? = null,
    // 输入区附件错误提示（按目标匹配显示）与每个附件的上传进度（0~1）。
    val attachmentError: AttachmentError? = null,
    val attachmentProgress: Map<String, Float> = emptyMap(),
    val splashDone: Boolean = false,
    val attachCounter: Long = 0L,
) {
    /** 当前路由取导航栈栈顶。 */
    val currentRoute: Route get() = routes.lastOrNull() ?: Route.Home
    /** 当前活动会话 ID：优先当前聊天路由，其次各相关弹层。 */
    val activeSessionId: String?
        get() = (currentRoute as? Route.Chat)?.sessionId
            ?: (sheet as? TntSheet.TaskDetails)?.sessionId
            ?: (sheet as? TntSheet.Queue)?.sessionId
            ?: (sheet as? TntSheet.TaskMenu)?.sessionId
    /** 当前是否使用深色主题（按外观设置解析）。 */
    val darkTheme: Boolean
        get() = when (settings.appearance) {
            com.barezen.tnt.model.Appearance.Dark -> true
            com.barezen.tnt.model.Appearance.Light -> false
            com.barezen.tnt.model.Appearance.System -> false
        }
}
