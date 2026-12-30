package com.barezen.tnt.store

// 本地持久化：将会话、草稿和队列快照序列化存入 SharedPreferences，并支持节流保存与恢复。

import android.content.Context
import com.barezen.tnt.model.Chat
import com.barezen.tnt.model.QueuedMessage
import com.barezen.tnt.model.ResponsePart
import com.barezen.tnt.model.Session
import com.barezen.tnt.model.SessionStatus
import com.barezen.tnt.model.Turn
import com.barezen.tnt.model.TurnState
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.serialization.Serializable
import kotlinx.serialization.decodeFromString
import kotlinx.serialization.encodeToString
import kotlinx.serialization.json.Json
import java.io.File

/** 持久化的单条对话消息：角色与文本。 */
@Serializable
data class PersistedTurn(val role: String, val text: String)

/** 持久化的排队消息：ID、文本和是否为引导消息。 */
@Serializable
data class PersistedQueuedMessage(
    val id: String,
    val text: String,
    val steering: Boolean = false,
    // 以下为 Air QueuedMessage 的持久化重试状态字段。
    val status: String = "pending",
    val attemptCount: Int = 0,
    val nextAttemptAt: Long? = null,
    val lastError: String? = null,
    val resumeRequested: Boolean = false,
    val deliveryAttempted: Boolean = false,
    val acknowledgedMessageId: String? = null,
    val deliveryBaselineUserMessageCount: Int? = null,
    val direct: Boolean = false,
    val agentId: String? = null,
    val filesUnavailable: Boolean = false,
    val waitedForTurn: Boolean = false,
    val sentNow: Boolean = false,
    val continued: Boolean = false,
)

/** 持久化的会话快照：基本信息、聊天 ID、历史轮次和排队消息。 */
@Serializable
data class PersistedSession(
    val id: String,
    val title: String,
    val repo: String,
    val agentId: String,
    val modelId: String? = null,
    val status: String,
    val updatedAt: Long,
    val chatId: String? = null,
    val turns: List<PersistedTurn> = emptyList(),
    val queued: List<PersistedQueuedMessage> = emptyList(),
)

/** 本地持久化的整体快照：版本、会话列表以及各类草稿与队列。 */
@Serializable
data class TntSnapshot(
    val version: Int = 1,
    val sessions: List<PersistedSession> = emptyList(),
    val homeDraft: String = "",
    val projectDrafts: Map<String, String> = emptyMap(),
    val chatDrafts: Map<String, String> = emptyMap(),
    val queuedMessages: Map<String, List<PersistedQueuedMessage>> = emptyMap(),
)

/** 本地持久化器：负责快照的保存、读取、节流写入和状态映射。 */
class LocalPersistence(context: Context) {
    // 共享偏好存储、IO 协程作用域和 JSON 序列化配置。
    private val prefs = context.applicationContext.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE)
    // 细粒度文件目录：按 Air 的文件命名分别落盘草稿与出站队列。
    private val stateDir = File(context.applicationContext.filesDir, "state")
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    private val json = Json {
        ignoreUnknownKeys = true
        encodeDefaults = false
    }
    // 节流保存所需的进行中任务、待写入快照和上次保存时间。
    private var saveJob: Job? = null
    private var pending: TntSnapshot? = null
    private var lastSaveAt = 0L

    /** 在 IO 线程中序列化并立即保存快照。 */
    suspend fun save(snapshot: TntSnapshot) {
        withContext(Dispatchers.IO) {
            val encoded = runCatching { json.encodeToString(snapshot) }.getOrNull() ?: return@withContext
            prefs.edit().putString(KEY_SNAPSHOT, encoded).apply()
            // 同时按 Air 的文件粒度写入草稿与出站队列，便于按文件恢复和排查。
            runCatching {
                stateDir.mkdirs()
                File(stateDir, FILE_DRAFTS).writeText(json.encodeToString(snapshot.chatDrafts))
                File(stateDir, FILE_OUTGOING).writeText(json.encodeToString(snapshot.queuedMessages))
            }
        }
    }

    /** 在 IO 线程中读取并反序列化本地快照，失败时返回 null。 */
    suspend fun load(): TntSnapshot? = withContext(Dispatchers.IO) {
        val raw = prefs.getString(KEY_SNAPSHOT, null) ?: return@withContext null
        runCatching { json.decodeFromString<TntSnapshot>(raw) }.getOrNull()
    }

    /** 读取按文件粒度保存的草稿与出站队列，文件缺失时返回空映射。 */
    suspend fun loadFiles(): Pair<Map<String, String>, Map<String, List<PersistedQueuedMessage>>> = withContext(Dispatchers.IO) {
        val drafts = runCatching {
            val f = File(stateDir, FILE_DRAFTS)
            if (f.exists()) json.decodeFromString<Map<String, String>>(f.readText()) else emptyMap()
        }.getOrDefault(emptyMap())
        val queued = runCatching {
            val f = File(stateDir, FILE_OUTGOING)
            if (f.exists()) json.decodeFromString<Map<String, List<PersistedQueuedMessage>>>(f.readText()) else emptyMap()
        }.getOrDefault(emptyMap())
        drafts to queued
    }

    /** 节流保存：合并短时间内的多次保存请求，最多每 400ms 写一次。 */
    fun saveThrottled(snapshot: TntSnapshot) {
        pending = snapshot
        // 已有保存任务在运行时直接返回，由该任务取走最新待写入快照。
        if (saveJob?.isActive == true) return
        saveJob = scope.launch {
            val wait = lastSaveAt + THROTTLE_MS - System.currentTimeMillis()
            if (wait > 0) delay(wait)
            val latest = pending ?: return@launch
            pending = null
            save(latest)
            lastSaveAt = System.currentTimeMillis()
        }
    }

    /** 立即写入待保存的快照并取消进行中的节流任务。 */
    suspend fun flush() {
        val latest = pending ?: return
        pending = null
        saveJob?.cancel()
        save(latest)
    }

    /** 偏好文件名、存储键与节流间隔。 */
    companion object {
        const val PREFS_NAME = "tnt_prefs"
        const val KEY_SNAPSHOT = "tnt_state_snapshot"
        private const val THROTTLE_MS = 400L
        // 文件粒度状态文件名：与 Air 的 session_drafts / outgoing_messages 对应。
        private const val FILE_DRAFTS = "session_drafts.json"
        private const val FILE_OUTGOING = "outgoing_messages.json"

        /** 从当前应用状态提取可持久化的快照（会话、聊天记录、草稿和队列）。 */
        fun snapshotOf(state: TntState): TntSnapshot {
            val chatDrafts = mutableMapOf<String, String>()
            val queued = mutableMapOf<String, List<PersistedQueuedMessage>>()
            // 遍历会话，收集每个活动聊天的草稿与排队消息。
            val sessions = state.sessions.map { session ->
                val chat = session.activeChat
                if (chat != null) {
                    if (chat.draft.isNotBlank()) chatDrafts[chat.id] = chat.draft
                    if (chat.queued.isNotEmpty()) {
                        queued[chat.id] = chat.queued.map { it.toPersisted() }
                    }
                }
                PersistedSession(
                    id = session.id,
                    title = session.title,
                    repo = session.repo,
                    agentId = session.agentId,
                    modelId = session.modelId,
                    status = session.status.name,
                    updatedAt = session.updatedAt,
                    chatId = chat?.id,
                    turns = chat?.turns.orEmpty().flatMap { it.toPersistedTurns() },
                    queued = chat?.queued.orEmpty().map { it.toPersisted() },
                )
            }
            // 组装整体快照并过滤空白草稿。
            return TntSnapshot(
                sessions = sessions,
                homeDraft = state.homeDraft,
                projectDrafts = state.projectDrafts.filterValues { it.isNotBlank() },
                chatDrafts = chatDrafts,
                queuedMessages = queued,
            )
        }

        /** 把持久化快照合并回应用状态：恢复会话、聊天记录、草稿和排队消息。 */
        fun applyTo(state: TntState, snapshot: TntSnapshot): TntState {
            // 逐个恢复会话，优先复用已有会话和聊天的数据。
            val restored = snapshot.sessions.map { persisted ->
                val existing = state.sessions.firstOrNull { it.id == persisted.id }
                val chatId = persisted.chatId
                    ?: existing?.activeChat?.id
                    ?: persisted.id
                val existingChat = existing?.chats?.firstOrNull { it.id == chatId }
                // 恢复对话轮次、排队消息和草稿。
                val turns = persisted.turns.toTurns(persisted.id, persisted.updatedAt)
                val queued = (snapshot.queuedMessages[chatId] ?: persisted.queued).map { it.toQueued() }
                val draft = snapshot.chatDrafts[chatId] ?: existingChat?.draft.orEmpty()
                val chat = (existingChat ?: Chat(id = chatId, title = persisted.title)).copy(
                    turns = if (turns.isNotEmpty()) turns else existingChat?.turns.orEmpty(),
                    queued = queued,
                    draft = draft,
                )
                val chats = existing?.chats?.map { if (it.id == chat.id) chat else it } ?: listOf(chat)
                val status = runCatching { SessionStatus.valueOf(persisted.status) }.getOrDefault(SessionStatus.Idle)
                val base = existing ?: Session(
                    id = persisted.id,
                    title = persisted.title,
                    repo = persisted.repo,
                    repoOwner = "",
                    projectId = state.projects.firstOrNull()?.id,
                    createdAt = persisted.updatedAt,
                )
                base.copy(
                    title = persisted.title,
                    repo = persisted.repo,
                    agentId = persisted.agentId,
                    modelId = persisted.modelId,
                    status = status,
                    updatedAt = persisted.updatedAt,
                    chats = chats.ifEmpty { listOf(chat) },
                    activeChatId = chat.id,
                )
            }
            // 合并恢复的会话与当前会话，并保留当前输入草稿。
            val merged = state.sessions.map { current ->
                restored.firstOrNull { it.id == current.id } ?: current
            } + restored.filter { restoredItem -> state.sessions.none { it.id == restoredItem.id } }
            return state.copy(
                sessions = merged,
                homeDraft = snapshot.homeDraft.ifBlank { state.homeDraft },
                projectDrafts = state.projectDrafts + snapshot.projectDrafts,
            )
        }

        /** 把一轮对话转换成持久化的用户/助手文本消息。 */
        private fun Turn.toPersistedTurns(): List<PersistedTurn> = buildList {
            userMessage?.takeIf { it.isNotBlank() }?.let { add(PersistedTurn("user", it)) }
            val assistant = parts.filterIsInstance<ResponsePart.Markdown>()
                .map { it.content }
                .filter { it.isNotBlank() }
                .joinToString("\n\n")
            if (assistant.isNotBlank()) add(PersistedTurn("assistant", assistant))
        }

        /** 把持久化消息列表还原为对话轮次。 */
        private fun List<PersistedTurn>.toTurns(sessionId: String, timestamp: Long): List<Turn> {
            val result = mutableListOf<Turn>()
            var pendingUser: String? = null
            // 按顺序把用户消息与助手回复配对成完整轮次，未配对用户消息单独成轮。
            forEachIndexed { index, turn ->
                when (turn.role) {
                    "user" -> pendingUser = listOfNotNull(pendingUser, turn.text).filter { it.isNotBlank() }.joinToString("\n\n")
                    "assistant" -> {
                        result += Turn(
                            id = "persisted-$sessionId-$index",
                            userMessage = pendingUser,
                            startedAt = timestamp,
                            state = TurnState.Completed,
                            parts = listOf(ResponsePart.Markdown("persisted-$sessionId-part-$index", turn.text)),
                        )
                        pendingUser = null
                    }
                }
            }
            pendingUser?.takeIf { it.isNotBlank() }?.let {
                result += Turn(
                    id = "persisted-$sessionId-user",
                    userMessage = it,
                    startedAt = timestamp,
                    state = TurnState.Completed,
                )
            }
            return result
        }
    }
}


/** 把排队消息转为持久化结构，保留 Air 的全部重试状态字段。 */
fun QueuedMessage.toPersisted(): PersistedQueuedMessage = PersistedQueuedMessage(
    id = id,
    text = text,
    steering = steering,
    status = status,
    attemptCount = attemptCount,
    nextAttemptAt = nextAttemptAt,
    lastError = lastError,
    resumeRequested = resumeRequested,
    deliveryAttempted = deliveryAttempted,
    acknowledgedMessageId = acknowledgedMessageId,
    deliveryBaselineUserMessageCount = deliveryBaselineUserMessageCount,
    direct = direct,
    agentId = agentId,
    filesUnavailable = filesUnavailable,
    waitedForTurn = waitedForTurn,
    sentNow = sentNow,
    continued = continued,
)

/** 把持久化队列消息还原为运行时结构。 */
fun PersistedQueuedMessage.toQueued(): QueuedMessage = QueuedMessage(
    id = id,
    text = text,
    steering = steering,
    status = status,
    attemptCount = attemptCount,
    nextAttemptAt = nextAttemptAt,
    lastError = lastError,
    resumeRequested = resumeRequested,
    deliveryAttempted = deliveryAttempted,
    acknowledgedMessageId = acknowledgedMessageId,
    deliveryBaselineUserMessageCount = deliveryBaselineUserMessageCount,
    direct = direct,
    agentId = agentId,
    filesUnavailable = filesUnavailable,
    waitedForTurn = waitedForTurn,
    sentNow = sentNow,
    continued = continued,
)
