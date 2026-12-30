package com.barezen.tnt.model

// 应用领域模型：会话、聊天、轮次、工具调用、附件、设置、通知偏好和版本控制状态等数据结构。

import androidx.compose.runtime.Immutable

/** 主导航标签：评审、远程、数据。 */
enum class TntTab { Review, Remote, Data }

/** 外观模式：跟随系统、浅色、深色。 */
enum class Appearance { System, Light, Dark }

/** 会话状态枚举。 */
enum class SessionStatus {
    Running,
    WaitingForInput,
    NeedsApproval,
    Idle,
    Done,
    Failed,
    Archived,
}

/** PR 状态：打开、关闭、合并。 */
enum class PullRequestState { Open, Closed, Merged }

/** 对话轮次状态：流式输出、完成、取消、出错。 */
enum class TurnState { Streaming, Completed, Cancelled, Error }

/** 响应片段类型。 */
enum class PartKind { Markdown, Reasoning, ToolCall, Plan, Changes, Error, Notice, InputRequest, Attachment }

/** 工具调用状态。 */
enum class ToolStatus {
    Streaming,
    Running,
    PendingConfirmation,
    AuthRequired,
    Completed,
    PendingResultConfirmation,
    Cancelled,
    Denied,
}

/** 计划条目状态。 */
enum class PlanStatus { Pending, InProgress, Completed }

/** 输入请求类型：工具确认、聊天输入、计划审批。 */
enum class InputKind { ToolConfirmation, ChatInput, PlanApproval }

/** 智能体信息：ID、名称、图标、描述、模型列表与提供方。 */
@Immutable
data class AgentInfo(
    val id: String,
    val name: String,
    val icon: String,
    val description: String,
    val models: List<AgentModel>,
    val provider: String = id,
    val color: Long? = null,
    /** 该 Agent 支持的模式预设（真实连接时以 ACP configOptions 为准）。 */
    val modes: List<String> = emptyList(),
    /** 会话存储格式分组：同组 Agent 可互换，不同组在会话开始后不可切换。 */
    val format: String = id,
) {
    /** 默认模型：取标记为默认的模型，否则取第一个。 */
    val defaultModel: AgentModel get() = models.firstOrNull { it.isDefault } ?: models.first()
}

/** 模型信息：ID、名称、厂商、说明、默认标记、推理强度档位与视觉能力。 */
@Immutable
data class AgentModel(
    val id: String,
    val name: String,
    val vendor: String? = null,
    val details: String? = null,
    val isDefault: Boolean = false,
    val effortLevels: List<String> = defaultEfforts,
    val defaultEffort: String = "High",
    val supportsVision: Boolean = true,
) {
    /** 默认推理强度档位列表。 */
    companion object {
        val defaultEfforts = listOf("Low", "Medium", "High", "Extra High", "Max")
    }
}

/** 项目信息：ID、名称、所有者、提供方、图标、描述与分支。 */
@Immutable
data class ProjectInfo(
    val id: String,
    val name: String,
    val owner: String,
    val provider: String = "GitHub",
    val icon: String = "ai_cloud",
    val description: String = "",
    val branch: String = "main",
)

/** 变更文件：路径、增删行数、状态、diff 与删除标记。 */
@Immutable
data class ChangedFile(
    val path: String,
    val added: Int? = null,
    val removed: Int? = null,
    val status: String = "modified",
    val diff: List<DiffLine> = emptyList(),
    val deleted: Boolean = false,
) {
    /** 文件名（取路径最后一段）。 */
    val name: String get() = path.substringAfterLast('/')
    /** 所在目录（取路径最后一段之前的部分）。 */
    val dir: String get() = path.substringBeforeLast('/', "")
}

/** 单行 diff：类型、内容与新旧行号。 */
@Immutable
data class DiffLine(
    val kind: DiffKind,
    val content: String,
    val oldLine: Int? = null,
    val newLine: Int? = null,
)

/** diff 行类型：新增、删除、上下文、分块标题。 */
enum class DiffKind { Added, Removed, Context, Hunk }

/** 附件：ID、名称、MIME、大小、是否图片与 URI。 */
@Immutable
data class Attachment(
    val id: String,
    val name: String,
    val mimeType: String = "application/octet-stream",
    val bytes: Long? = null,
    val isImage: Boolean = false,
    val uri: String? = null,
)

/** 工具内容块：类型、文本、路径、语言与 diff。 */
@Immutable
data class ToolContent(
    val kind: String,
    val text: String? = null,
    val path: String? = null,
    val language: String? = null,
    val diff: List<DiffLine> = emptyList(),
)

/** 工具调用：名称、调用消息、状态、输入、内容、结果、确认与编辑。 */
@Immutable
data class ToolCall(
    val id: String,
    val toolName: String,
    val displayName: String,
    val invocationMessage: String,
    val status: ToolStatus,
    val intention: String? = null,
    val contributor: String? = null,
    val input: String? = null,
    val content: List<ToolContent> = emptyList(),
    val result: String? = null,
    val success: Boolean? = null,
    val pastTenseMessage: String? = null,
    val confirmed: Boolean = true,
    val edits: List<ChangedFile> = emptyList(),
    val confirmationTitle: String? = null,
    val options: List<ConfirmationOption> = emptyList(),
    val selectedOptionId: String? = null,
    val reason: String? = null,
    val editable: Boolean = false,
    val auth: AuthRequirement? = null,
)

/** 认证需求：类型、服务器名与工具名。 */
@Immutable
data class AuthRequirement(
    val kind: String = "mcp",
    val serverName: String = "MCP Server",
    val toolName: String? = null,
)

/** 确认选项：ID、标签与类型。 */
@Immutable
data class ConfirmationOption(
    val id: String,
    val label: String,
    val kind: String = "allow",
)

/** 计划条目：内容、状态与优先级。 */
@Immutable
data class PlanEntry(
    val content: String,
    val status: PlanStatus = PlanStatus.Pending,
    val priority: String = "medium",
)

/** 输入问题：ID、消息、标题、类型、选项与校验标记。 */
@Immutable
data class InputQuestion(
    val id: String,
    val message: String,
    val title: String? = null,
    val kind: String = "text",
    val options: List<String> = emptyList(),
    // 以下字段对齐 Air 的 ChatInputQuestion* 系列：选项对象、默认值、范围与自由输入开关。
    val optionItems: List<InputQuestionOption> = emptyList(),
    val required: Boolean = false,
    val multiple: Boolean = false,
    val allowFreeformInput: Boolean = false,
    val defaultValue: String? = null,
    val min: Double? = null,
    val max: Double? = null,
)

/** 输入问题的选项：ID、显示文本、说明与是否推荐（Air 的 ChatInputOption）。 */
@Immutable
data class InputQuestionOption(
    val id: String,
    val label: String,
    val description: String? = null,
    val recommended: Boolean = false,
)

/** 输入请求：类型、标题、工具调用 ID、问题、选项与回答状态。 */
@Immutable
data class InputRequest(
    val id: String,
    val kind: InputKind,
    val title: String,
    val message: String = "",
    val toolCallId: String? = null,
    // 以下字段对齐 Air 的 PendingConfirmation：原始工具输入、是否可编辑、涉及的文件改动。
    val toolInput: String? = null,
    val editable: Boolean = false,
    val edits: List<String> = emptyList(),
    val questions: List<InputQuestion> = emptyList(),
    val options: List<ConfirmationOption> = emptyList(),
    val answeredOptionId: String? = null,
    val answers: Map<String, String> = emptyMap(),
    val resolved: Boolean = false,
    val resolvedOutcome: String? = null,
)

/** 响应片段密封接口：消息、推理、工具、计划、变更、错误、提示、询问与附件。 */
@Immutable
sealed interface ResponsePart {
    val id: String
    val kind: PartKind

    /** Markdown 文本片段。 */
    @Immutable
    data class Markdown(override val id: String, val content: String) : ResponsePart {
        override val kind: PartKind get() = PartKind.Markdown
    }

    /** 推理过程片段。 */
    @Immutable
    data class Reasoning(override val id: String, val content: String, val complete: Boolean = true) : ResponsePart {
        override val kind: PartKind get() = PartKind.Reasoning
    }

    /** 工具调用片段。 */
    @Immutable
    data class Tool(override val id: String, val toolCall: ToolCall) : ResponsePart {
        override val kind: PartKind get() = PartKind.ToolCall
    }

    /** 计划片段。 */
    @Immutable
    data class Plan(override val id: String, val entries: List<PlanEntry>) : ResponsePart {
        override val kind: PartKind get() = PartKind.Plan
    }

    /** 文件变更片段。 */
    @Immutable
    data class Changes(
        override val id: String,
        val files: List<ChangedFile>,
        val counting: Boolean = false,
    ) : ResponsePart {
        override val kind: PartKind get() = PartKind.Changes
    }

    /** 错误片段。 */
    @Immutable
    data class Error(override val id: String, val message: String, val resumable: Boolean = false) : ResponsePart {
        override val kind: PartKind get() = PartKind.Error
    }

    /** 普通提示片段。 */
    @Immutable
    data class Notice(override val id: String, val text: String) : ResponsePart {
        override val kind: PartKind get() = PartKind.Notice
    }

    /** 输入询问片段。 */
    @Immutable
    data class Ask(override val id: String, val request: InputRequest) : ResponsePart {
        override val kind: PartKind get() = PartKind.InputRequest
    }

    /** 附件文件片段。 */
    @Immutable
    data class Files(override val id: String, val files: List<Attachment>) : ResponsePart {
        override val kind: PartKind get() = PartKind.Attachment
    }
}

/** 单轮对话：用户消息、附件、状态、响应片段与模型标签。 */
@Immutable
data class Turn(
    val id: String,
    val userMessage: String?,
    val userAttachments: List<Attachment> = emptyList(),
    val startedAt: Long,
    val durationMs: Long? = null,
    val state: TurnState = TurnState.Streaming,
    val parts: List<ResponsePart> = emptyList(),
    val modelLabel: String? = null,
) {
    /** 当前轮次是否仍在流式输出。 */
    val isActive: Boolean get() = state == TurnState.Streaming
}

/** 排队消息：ID、文本、附件与是否引导。 */
@Immutable
data class QueuedMessage(
    val id: String,
    val text: String,
    val attachments: List<Attachment> = emptyList(),
    val steering: Boolean = false,
    // 以下字段对齐 Air 的 QueuedMessage：重试与投递状态。
    val status: String = "pending",
    val attemptCount: Int = 0,
    val nextAttemptAt: Long? = null,
    val lastError: String? = null,
    val resumeRequested: Boolean = false,
    val deliveryAttempted: Boolean = false,
    val acknowledgedMessageId: String? = null,
    val deliveryBaselineUserMessageCount: Int? = null,
    val deliveryAnchor: String? = null,
    val direct: Boolean = false,
    val agentId: String? = null,
    val filesUnavailable: Boolean = false,
    val waitedForTurn: Boolean = false,
    val sentNow: Boolean = false,
    val continued: Boolean = false,
)

/** 子代理（ACP 子会话）：标题、状态与只读对话记录。 */
@Immutable
data class Subagent(
    val id: String,
    val turnId: String = "",
    val title: String = "",
    val description: String = "",
    val status: String = "running",
    val turns: List<Turn> = emptyList(),
)

/** 聊天会话：轮次、排队消息、草稿、待处理输入与引导状态。 */
@Immutable
data class Chat(
    val id: String,
    val title: String,
    val turns: List<Turn> = emptyList(),
    val queued: List<QueuedMessage> = emptyList(),
    val draft: String = "",
    val pendingInput: InputRequest? = null,
    val queuePaused: Boolean = false,
    val queuePauseReason: String? = null,
    val steering: String? = null,
    /** 本轮对话关联的子代理（ACP 子会话）。 */
    val subagents: List<Subagent> = emptyList(),
) {
    /** 当前进行中的轮次（最后一个且仍在流式的轮次）。 */
    val activeTurn: Turn? get() = turns.lastOrNull()?.takeIf { it.isActive }
    /** 当前聊天是否正在运行。 */
    val isRunning: Boolean get() = activeTurn != null
    /** 最后一个对话轮次。 */
    val lastTurn: Turn? get() = turns.lastOrNull()
}

/** 令牌用量：输入、输出、缓存读取、模型与轮次数。 */
@Immutable
data class TokenUsage(
    val inputTokens: Long = 0L,
    val outputTokens: Long = 0L,
    val cacheReadTokens: Long = 0L,
    val model: String? = null,
    val turns: Int = 0,
) {
    /** 输入与输出令牌总数。 */
    val totalTokens: Long get() = inputTokens + outputTokens
    /** 缓存命中率（0–100），无输入令牌时为 null。 */
    val cacheHitRate: Int?
        get() = if (inputTokens > 0L) ((cacheReadTokens * 100L) / inputTokens).toInt().coerceIn(0, 100) else null
}

/** 终端会话：由服务端 root/terminalsChanged 报告的桌面终端条目。 */
@Immutable
data class TerminalSession(
    val id: String,
    val title: String = "",
    val resource: String = "",
)

/** ACP 下发的会话配置项（模式 / 模型 / 开关等）。 */
@Immutable
data class SessionConfigValue(
    val id: String,
    val name: String,
    val description: String? = null,
)

@Immutable
data class SessionConfigOption(
    val id: String,
    val name: String,
    val type: String = "select",
    val currentValue: String = "",
    val options: List<SessionConfigValue> = emptyList(),
    val description: String? = null,
)

/** 会话：标题、仓库、状态、智能体/模型、变更、提交、用量等。 */
@Immutable
data class Session(
    val id: String,
    val title: String,
    val repo: String,
    val repoOwner: String,
    val projectId: String?,
    val status: SessionStatus = SessionStatus.Idle,
    val unread: Boolean = false,
    val archived: Boolean = false,
    val shared: Boolean = false,
    val createdAt: Long = 0L,
    val updatedAt: Long = 0L,
    val agentId: String = "claude-code",
    val modelId: String? = null,
    val effort: String? = null,
    val mode: String = "",
    val ultracode: Boolean = false,
    /** ACP 实时下发的配置项，非空时优先于本地预设。 */
    val configOptions: List<SessionConfigOption> = emptyList(),
    val added: Int = 0,
    val removed: Int = 0,
    val pullRequest: PullRequestState? = null,
    val pullRequestNumber: Int? = null,
    val workingDir: String = "",
    val chats: List<Chat> = emptyList(),
    val activeChatId: String? = null,
    val changes: List<ChangedFile> = emptyList(),
    val commits: List<CommitInfo> = emptyList(),
    val plan: List<PlanEntry> = emptyList(),
    val origin: String = "cloud",
    val directory: String? = null,
    val outcome: String? = null,
    val durationMs: Long? = null,
    val toolCallCount: Int = 0,
    val cost: Double? = null,
    val queuePaused: Boolean = false,
    val queuePauseReason: String? = null,
    val usage: TokenUsage? = null,
) {
    /** 当前活动聊天：按 activeChatId 查找，否则取第一个。 */
    val activeChat: Chat? get() = chats.firstOrNull { it.id == activeChatId } ?: chats.firstOrNull()
    /** 会话是否处于运行、等待输入或待审批状态。 */
    val isRunning: Boolean get() = status == SessionStatus.Running || status == SessionStatus.WaitingForInput || status == SessionStatus.NeedsApproval
    /** 带所有者前缀的仓库显示名。 */
    val displayRepo: String get() = if (repoOwner.isBlank()) repo else "$repoOwner/$repo"
}

/** 可选的权限模式列表。 */
val PermissionModes = listOf("Default", "Accept Edits", "Plan", "Bypass permissions", "Ask before running")

/** 未显式选择语言时按系统 locale 推断默认语言：中文环境用 zh，其余用 en。 */
fun systemLanguageCode(locale: java.util.Locale = java.util.Locale.getDefault()): String =
    if (locale.language.startsWith("zh")) "zh" else "en"

/** 按界面语言显示推理强度文案（中文时翻译）。 */
fun effortDisplay(effort: String, language: String): String =
    if (language.startsWith("zh")) {
        when (effort) {
            "Low" -> "低"
            "Medium" -> "中"
            "High" -> "高"
            "Extra High" -> "超高"
            "Max" -> "最高"
            else -> effort
        }
    } else {
        effort
    }

/** 提交信息：哈希、消息、作者、时间、增删行数与文件列表。 */
@Immutable
data class CommitInfo(
    val hash: String,
    val message: String,
    val author: String = "TNT Agent",
    val time: Long = 0L,
    val added: Int = 0,
    val removed: Int = 0,
    val files: List<String> = emptyList(),
)

/** 已配对主机：名称、IDE、平台、机器名、项目、在线状态与图标。 */
@Immutable
data class PairedHost(
    val id: String,
    val name: String,
    val ideName: String,
    val platform: String = "linux",
    val machineName: String,
    val projects: List<String> = emptyList(),
    val online: Boolean = true,
    val lastSeenAt: Long = 0L,
    val pairedAt: Long = 0L,
    val icon: String = "desktop",
    val hostPublicKey: String? = null,
)

/** 发现的可用主机：IDE、机器名、项目与在线状态。 */
@Immutable
data class DiscoveredHost(
    val id: String,
    val ideName: String,
    val machineName: String,
    val projects: List<String> = emptyList(),
    val online: Boolean = true,
    val icon: String = "desktop",
)

/** 通知偏好开关（审批、输入、完成、失败）。 */
@Immutable
data class NotificationPreferences(
    val approvalNeeded: Boolean = true,
    val inputRequired: Boolean = true,
    val agentFinished: Boolean = true,
    val agentFailed: Boolean = true,
)

/** 应用设置：外观、通知、语言、编辑器偏好、账户信息与遥测开关。 */
@Immutable
data class AppSettings(
    val appearance: Appearance = Appearance.System,
    val notifications: NotificationPreferences = NotificationPreferences(),
    val followUpQueue: Boolean = false,
    val collapseWorkWhenFinished: Boolean = true,
    val softWrap: Boolean = true,
    val showLineNumbers: Boolean = true,
    val webLinksInBrowser: Boolean = false,
    val language: String = systemLanguageCode(),
    val shakeForFeedback: Boolean = false,
    val environment: String = "Production",
    val signedInAs: String = "Darth Weirdo",
    val email: String = "darth.weirdo@example.com",
    val appVersion: String = "1.261202.1",
    val policyAccepted: Boolean = false,
    val telemetryEnabled: Boolean = true,
    val encryptedChannel: Boolean = true,
    // 终端字体大小（sp）以及是否在外部终端中打开会话。
    val terminalFontSize: Int = 14,
    val openTerminalExternally: Boolean = false,
)

/** 任务列表筛选与展示选项。 */
@Immutable
data class ListOptions(
    val groupBy: GroupBy = GroupBy.Repository,
    val archiveMode: String = "active",
    val sessionsVisible: Int = 5,
    val showUnread: Boolean = true,
    val showChanges: Boolean = true,
    val showCost: Boolean = false,
    val showTime: Boolean = true,
    val showRepositories: Boolean = false,
    val visibleStatuses: Set<SessionStatus> = setOf(
        SessionStatus.Running,
        SessionStatus.WaitingForInput,
        SessionStatus.NeedsApproval,
        SessionStatus.Idle,
        SessionStatus.Done,
        SessionStatus.Failed,
    ),
    val showArchived: Boolean = false,
    val showRunning: Boolean = true,
    val showFinished: Boolean = true,
    val showProblem: Boolean = true,
    val showWaitingForInput: Boolean = true,
    val repositoryFilter: String? = null,
)

/** 任务列表分组方式。 */
enum class GroupBy { Status, Date, Unread, Repository, None }

/** 底部提示条消息：ID、文本与可选操作。 */
@Immutable
data class SnackbarMessage(val id: Long, val text: String, val actionLabel: String? = null, val onAction: (() -> Unit)? = null)


/** PR 审查条目：仓库、编号、标题、作者、分支、增删、CI 状态、检查与描述。 */
@Immutable
data class ReviewItem(
    val id: String,
    val repo: String,
    val number: Int,
    val title: String,
    val author: String,
    val branch: String,
    val baseBranch: String,
    val additions: Int,
    val deletions: Int,
    val filesChanged: Int,
    val prStatus: String,
    val ciStatus: String,
    val checksPassed: Int,
    val checksTotal: Int,
    val updatedAt: Long,
    val description: String = "",
    val checks: List<ReviewCheck> = emptyList(),
    val url: String = "",
)

/** PR 检查项：名称、状态与耗时。 */
@Immutable
data class ReviewCheck(
    val name: String,
    val status: String,
    val duration: String = "",
)

/** 工作区文件变更：路径、原路径、状态、暂存与增删行数。 */
@Immutable
data class VcsFile(
    val path: String,
    val oldPath: String = "",
    val status: String = "",
    val staged: Boolean = false,
    val additions: Int = 0,
    val deletions: Int = 0,
    val untracked: Boolean = false,
)

/** 工作区版本控制状态：目录、是否仓库、分支与文件列表。 */
@Immutable
data class VcsStatus(
    val workspace: String = "",
    val isRepo: Boolean = false,
    val branch: String = "",
    val files: List<VcsFile> = emptyList(),
)


/** 本地保存的余额来源：厂商与用户自己的 API Key。 */
@Immutable
data class BalanceAccount(
    val id: String,
    val provider: String,
    val apiKey: String,
)
