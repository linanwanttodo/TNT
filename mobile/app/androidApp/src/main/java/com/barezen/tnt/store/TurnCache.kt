package com.barezen.tnt.store

// 会话轮次磁盘缓存：把拉取到的轮次快照按会话写入 JSON 文件，离线时仍可展示上次已知消息。

import android.content.Context
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import java.io.File

/** 轮次缓存：每个会话对应 filesDir/turn_cache 下的一个 JSON 文件。 */
class TurnCache(context: Context) {
    // 缓存目录：应用私有 filesDir 下的 turn_cache 子目录。
    private val dir = File(context.applicationContext.filesDir, DIR_NAME)

    /** 保存某会话的原始轮次快照 JSON，文件写入失败时静默忽略。 */
    suspend fun save(sessionId: String, snapshot: JsonObject) {
        withContext(Dispatchers.IO) {
            runCatching {
                dir.mkdirs()
                fileFor(sessionId).writeText(snapshot.toString())
            }
        }
    }

    /** 读取某会话缓存的轮次快照；文件缺失或内容损坏时返回 null。 */
    suspend fun load(sessionId: String): JsonObject? = withContext(Dispatchers.IO) {
        runCatching {
            val file = fileFor(sessionId)
            if (!file.exists()) return@runCatching null
            Json.parseToJsonElement(file.readText()) as? JsonObject
        }.getOrNull()
    }

    /** 生成会话对应的缓存文件，过滤文件名中的不安全字符以避免路径穿越。 */
    private fun fileFor(sessionId: String): File {
        val safe = sessionId.replace(Regex("[^A-Za-z0-9._-]"), "_")
        return File(dir, "$safe.json")
    }

    companion object {
        // 缓存目录名。
        private const val DIR_NAME = "turn_cache"
    }
}
