package com.barezen.tnt.store

// 离线队列补发 Worker：网络恢复后在后台通过 AHP 连接补发本地排队消息。

import android.content.Context
import androidx.work.BackoffPolicy
import androidx.work.Constraints
import androidx.work.CoroutineWorker
import androidx.work.ExistingWorkPolicy
import androidx.work.NetworkType
import androidx.work.OneTimeWorkRequestBuilder
import androidx.work.WorkManager
import androidx.work.WorkerParameters
import com.barezen.tnt.protocol.AhpLiveClient
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.withTimeoutOrNull
import java.util.concurrent.TimeUnit

/**
 * 离线队列后台刷新 Worker：
 * 网络恢复（NetworkType.CONNECTED 约束满足）后读取本地持久化的待发送队列，
 * 通过 AHP WebSocket 逐条补发，并把已发送的消息从快照中移除。
 */
class QueueFlushWorker(
    appContext: Context,
    params: WorkerParameters,
) : CoroutineWorker(appContext, params) {

    /** 执行后台补发：读取本地队列，在线建连后逐条发送并更新快照。 */
    override suspend fun doWork(): Result {
        // 前台进程已处于在线连接时由 TntStore 自行 flush，避免重复发送
        if (TntStore.foregroundLiveConnected) return Result.success()
        val persistence = LocalPersistence(applicationContext)
        // 读取持久化快照，无快照或没有待发送队列时直接结束
        val snapshot = persistence.load() ?: return Result.success()
        val pending = snapshot.sessions.filter { it.queued.isNotEmpty() }
        if (pending.isEmpty()) return Result.success()
        // 后台 Worker 使用独立的协程作用域与 AHP 连接
        val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
        // 与前台一致：开启加密通道且已配对主机含公钥时使用 Noise XX，否则回退明文。
        val prefs = applicationContext.getSharedPreferences("tnt_prefs", Context.MODE_PRIVATE)
        val encrypted = prefs.getBoolean("encrypted_channel", true)
        val hostKey = prefs.getString("paired_hosts", null)
            ?.lineSequence()
            ?.mapNotNull { line -> line.split("|").getOrNull(9)?.ifBlank { null } }
            ?.firstOrNull()
        val client = AhpLiveClient(DEFAULT_SERVER_URL, scope, hostKey, encrypted)
        return try {
            client.connect()
            // 等待连接建立，超时则交给 WorkManager 退避重试
            val connected = withTimeoutOrNull(CONNECT_TIMEOUT_MS) {
                client.connectionState.first { it }
            } ?: return Result.retry()
            // 建连后先执行 AHP 初始化握手（忽略失败，后续发送仍会尝试）
            runCatching { client.reconnectWith() }
            // 逐条补发队列消息，记录成功发送的消息 id
            val sentIds = mutableSetOf<String>()
            // 失败消息记录：id -> (新的尝试次数, 错误信息, 下次可重试时间)。
            val failedUpdates = mutableMapOf<String, Triple<Int, String, Long>>()
            var failed = false
            val nowMs = System.currentTimeMillis()
            for (session in pending) {
                for (item in session.queued) {
                    // 尚未到重试时间（指数退避）的消息跳过。
                    val nextAt = item.nextAttemptAt
                    if (nextAt != null && nextAt > nowMs) continue
                    val result = runCatching { client.sendMessage(session.id, item.text) }
                    if (result.isFailure) {
                        failed = true
                        val attempt = item.attemptCount + 1
                        // 指数退避：2^attempt 秒，上限 5 分钟。
                        val delayMs = (1000L shl attempt.coerceAtMost(8)).coerceAtMost(300_000L)
                        val message = result.exceptionOrNull()?.message ?: "send failed"
                        failedUpdates[item.id] = Triple(attempt, message, nowMs + delayMs)
                        break
                    }
                    sentIds += item.id
                }
                if (failed) break
            }
            // 将已发送的消息从持久化快照中移除，并写入失败消息的重试状态。
            if (sentIds.isNotEmpty() || failedUpdates.isNotEmpty()) {
                val applyRetry = { list: List<PersistedQueuedMessage> ->
                    list.map { item ->
                        val upd = failedUpdates[item.id]
                        if (upd == null) item else item.copy(
                            attemptCount = upd.first,
                            lastError = upd.second,
                            nextAttemptAt = upd.third,
                            status = "retrying",
                        )
                    }
                }
                val updated = snapshot.copy(
                    sessions = snapshot.sessions.map { s ->
                        s.copy(queued = applyRetry(s.queued).filterNot { it.id in sentIds })
                    },
                    queuedMessages = snapshot.queuedMessages
                        .mapValues { (_, list) -> applyRetry(list).filterNot { it.id in sentIds } }
                        .filterValues { it.isNotEmpty() },
                )
                persistence.save(updated)
            }
            // 有剩余未发送的消息则退避重试
            if (failed) Result.retry() else Result.success()
        } catch (e: Exception) {
            Result.retry()
        } finally {
            // 关闭连接并释放协程作用域
            runCatching { client.close() }
            scope.cancel()
        }
    }

    /** 任务名称、连接超时与调度入口。 */
    companion object {
        private const val WORK_NAME = "link-queue-flush"
        private const val CONNECT_TIMEOUT_MS = 15_000L

        /** 安排一次带“网络可用”约束的队列刷新任务。 */
        fun schedule(context: Context) {
            // 构造唯一任务：仅在网络连接时执行，失败指数退避
            val request = OneTimeWorkRequestBuilder<QueueFlushWorker>()
                .setConstraints(
                    Constraints.Builder()
                        .setRequiredNetworkType(NetworkType.CONNECTED)
                        .build(),
                )
                .setBackoffCriteria(BackoffPolicy.EXPONENTIAL, 30, TimeUnit.SECONDS)
                .build()
            // 使用 REPLACE 保证多次离线排队只保留最新一次任务
            WorkManager.getInstance(context.applicationContext)
                .enqueueUniqueWork(WORK_NAME, ExistingWorkPolicy.REPLACE, request)
        }
    }
}
