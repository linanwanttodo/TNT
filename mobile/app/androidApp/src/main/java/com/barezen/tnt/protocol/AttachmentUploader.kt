package com.barezen.tnt.protocol

// 附件上传器：读取用户选择的 content URI 元信息并编码为 Base64，供消息附件字段使用。

import android.content.Context
import android.net.Uri
import android.provider.OpenableColumns
import android.util.Base64
import com.barezen.tnt.R
import com.barezen.tnt.model.Attachment
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import java.io.ByteArrayOutputStream
import java.io.InputStream

/** 附件读取或校验失败时抛出的异常；[tooLarge] 标记是否为超出大小限制。 */
class AttachmentException(message: String, val tooLarge: Boolean = false) : Exception(message)

/** 准备发送的附件：文件名、MIME 类型和 Base64 内容。 */
data class OutgoingAttachment(
    val name: String,
    val mime: String,
    val dataBase64: String,
)

/** 读取所选 content URI 的元信息，并编码为 `sendMessage` 的附件数组所需格式。 */
class AttachmentUploader(private val context: Context) {

    /** 在 IO 线程中查询附件名称、大小和 MIME，并校验图片类型与文件大小限制。 */
    suspend fun describe(uri: Uri, id: String): Attachment = withContext(Dispatchers.IO) {
        val resolver = context.contentResolver
        var name: String? = null
        var size: Long? = null
        // 查询系统内容提供者获取显示名称和大小。
        resolver.query(uri, arrayOf(OpenableColumns.DISPLAY_NAME, OpenableColumns.SIZE), null, null, null)?.use { cursor ->
            if (cursor.moveToFirst()) {
                val nameIndex = cursor.getColumnIndex(OpenableColumns.DISPLAY_NAME)
                if (nameIndex >= 0) name = cursor.getString(nameIndex)
                val sizeIndex = cursor.getColumnIndex(OpenableColumns.SIZE)
                if (sizeIndex >= 0 && !cursor.isNull(sizeIndex)) size = cursor.getLong(sizeIndex)
            }
        }
        // 补全文件名与 MIME 类型；图片仅允许常见格式，否则报错。
        val resolvedName = name ?: uri.lastPathSegment?.substringAfterLast('/') ?: "attachment"
        val mime = resolver.getType(uri) ?: guessMime(resolvedName)
        val isImage = mime.startsWith("image/")
        if (isImage && mime !in IMAGE_MIMES) {
            throw AttachmentException(context.getString(R.string.ij_tnt_chat_input_attachments_image_read_error))
        }
        // 图片与普通文件使用不同的大小上限，并拒绝空文件。
        val limit = if (isImage) IMAGE_MAX_BYTES else MAX_BYTES
        if (size != null && size > limit) {
            val mb = (limit / (1024L * 1024L)).toInt()
            throw AttachmentException(
                context.getString(R.string.chat_input_image_sources_file_too_large, resolvedName, mb),
                tooLarge = true,
            )
        }
        if (size != null && size == 0L) {
            throw AttachmentException(context.getString(R.string.ij_tnt_chat_input_attachments_file_empty, resolvedName))
        }
        // 构造本地附件描述。
        Attachment(
            id = id,
            name = resolvedName,
            mimeType = mime,
            bytes = size,
            isImage = isImage,
            uri = uri.toString(),
        )
    }

    /** 在 IO 线程中读取附件内容并编码为 Base64，同时按读取进度回调 0~1 的比例。 */
    suspend fun encode(attachment: Attachment, onProgress: ((Float) -> Unit)? = null): OutgoingAttachment = withContext(Dispatchers.IO) {
        val raw = attachment.uri ?: throw AttachmentException("Attachment has no content URI")
        val uri = Uri.parse(raw)
        val limit = if (attachment.isImage) IMAGE_MAX_BYTES else MAX_BYTES
        val bytes = context.contentResolver.openInputStream(uri)?.use { readCapped(it, attachment, limit, onProgress) }
            ?: throw AttachmentException("Cannot open ${attachment.name}")
        OutgoingAttachment(
            name = attachment.name,
            mime = attachment.mimeType,
            dataBase64 = Base64.encodeToString(bytes, Base64.NO_WRAP),
        )
    }

    /** 依次编码全部待发送附件。 */
    suspend fun encodeAll(attachments: List<Attachment>): List<OutgoingAttachment> {
        val result = mutableListOf<OutgoingAttachment>()
        for (attachment in attachments) {
            result += encode(attachment)
        }
        return result
    }

    /** 分块读取输入流并限制最大字节数，超过上限时抛出超限异常；读取过程中按百分比节流回调进度。 */
    private fun readCapped(
        input: InputStream,
        attachment: Attachment,
        limit: Long,
        onProgress: ((Float) -> Unit)?,
    ): ByteArray {
        val out = ByteArrayOutputStream()
        val buffer = ByteArray(16 * 1024)
        var total = 0L
        val totalBytes = attachment.bytes?.takeIf { it > 0L }
        var lastPercent = -1
        while (true) {
            val read = input.read(buffer)
            if (read < 0) break
            total += read
            if (total > limit) {
                val mb = (limit / (1024L * 1024L)).toInt()
                throw AttachmentException(
                    context.getString(R.string.chat_input_image_sources_file_too_large, attachment.name, mb),
                    tooLarge = true,
                )
            }
            out.write(buffer, 0, read)
            // 已知文件大小时按 5% 的步长回报进度，避免过于频繁地刷新界面状态。
            if (totalBytes != null) {
                val fraction = (total.toFloat() / totalBytes.toFloat()).coerceIn(0f, 1f)
                val percent = (fraction * 100).toInt()
                if (percent >= lastPercent + 5) {
                    lastPercent = percent
                    onProgress?.invoke(fraction)
                }
            }
        }
        onProgress?.invoke(1f)
        return out.toByteArray()
    }

    /** 根据扩展名猜测 MIME 类型，无法识别时回退为二进制流。 */
    private fun guessMime(name: String): String = when (name.substringAfterLast('.', "").lowercase()) {
        "png" -> "image/png"
        "jpg", "jpeg" -> "image/jpeg"
        "webp" -> "image/webp"
        "gif" -> "image/gif"
        "md" -> "text/markdown"
        "txt" -> "text/plain"
        "json" -> "application/json"
        "pdf" -> "application/pdf"
        else -> "application/octet-stream"
    }

    /** 附件大小与允许的图片 MIME 常量。 */
    companion object {
        const val MAX_BYTES = 5L * 1024 * 1024
        const val IMAGE_MAX_BYTES = 4L * 1024 * 1024
        val IMAGE_MIMES = setOf("image/png", "image/jpeg", "image/gif", "image/webp")
    }
}
