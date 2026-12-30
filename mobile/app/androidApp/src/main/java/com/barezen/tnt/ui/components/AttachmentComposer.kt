package com.barezen.tnt.ui.components

// 输入区附件组件：图片缩略图预览、移除按钮、大小展示、上传进度与超限错误提示。

import android.graphics.ImageDecoder
import android.net.Uri
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.produceState
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.barezen.tnt.R
import com.barezen.tnt.model.Attachment
import com.barezen.tnt.store.ComposerTarget
import com.barezen.tnt.store.TntStore
import com.barezen.tnt.ui.TntIcon
import com.barezen.tnt.ui.theme.TntType
import com.barezen.tnt.ui.theme.LocalTntColors
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import java.util.Locale

/** 输入区附件面板：在输入卡片上方展示错误提示与可横向滚动的附件卡片列表。 */
@Composable
fun ComposerAttachmentPanel(
    store: TntStore,
    target: ComposerTarget,
    attachments: List<Attachment>,
    modifier: Modifier = Modifier,
) {
    val state = store.state
    // 仅展示属于当前输入目标的附件错误提示。
    val error = state.attachmentError?.takeIf { it.target == target }
    // 没有附件也没有错误时不占用任何空间。
    if (attachments.isEmpty() && error == null) return
    Column(modifier.fillMaxWidth().padding(bottom = 8.dp)) {
        if (error != null) {
            AttachmentErrorBanner(
                message = error.message,
                onDismiss = { store.clearAttachmentError() },
            )
            if (attachments.isNotEmpty()) {
                TntSpacer(height = 8.dp)
            }
        }
        if (attachments.isNotEmpty()) {
            LazyRow(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                items(attachments, key = { it.id }) { attachment ->
                    val progress = state.attachmentProgress[attachment.id]
                    AttachmentChip(
                        attachment = attachment,
                        progress = progress,
                        // 上传过程中隐藏移除按钮，避免与发送中的附件状态冲突。
                        onRemove = if (progress == null) {
                            { store.removeAttachment(target, attachment.id) }
                        } else {
                            null
                        },
                    )
                }
            }
        }
    }
}

/** 输入区附件错误提示条：危险色调背景、错误图标与关闭按钮，用于展示超限等错误。 */
@Composable
fun AttachmentErrorBanner(
    message: String,
    onDismiss: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = LocalTntColors.current
    Row(
        modifier = modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(12.dp))
            .background(colors.dangerSoft)
            .border(1.dp, colors.danger.copy(alpha = 0.35f), RoundedCornerShape(12.dp))
            .padding(start = 10.dp, end = 4.dp, top = 6.dp, bottom = 6.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        TntIcon("error_outline", size = 18.dp, tint = colors.dangerText)
        TntSpacer(width = 8.dp)
        TntText(
            text = message,
            style = TntType.bodySmall,
            color = colors.dangerText,
            maxLines = 3,
            modifier = Modifier.weight(1f),
        )
        TntIconButton(
            icon = "close_small",
            onClick = onDismiss,
            size = 30.dp,
            iconSize = 14.dp,
            tint = colors.dangerText,
            contentDescription = stringResource(R.string.attachment_error_dismiss),
        )
    }
}

/** 附件卡片：左侧缩略图（图片显示真实预览）与移除按钮，右侧展示文件名、大小或上传进度。 */
@Composable
fun AttachmentChip(
    attachment: Attachment,
    modifier: Modifier = Modifier,
    progress: Float? = null,
    onRemove: (() -> Unit)? = null,
) {
    val colors = LocalTntColors.current
    val uploading = progress != null
    // 图片附件异步解码为缩略图，非图片附件使用通用文件图标。
    val thumbnail = if (attachment.isImage) rememberAttachmentThumbnail(attachment.uri) else null
    val sizeText = formatAttachmentSize(attachment.bytes) ?: stringResource(R.string.attachment_size_unknown)
    Row(
        modifier = modifier
            .widthIn(max = 236.dp)
            .clip(RoundedCornerShape(12.dp))
            .background(colors.surface)
            .border(
                width = 1.dp,
                color = if (uploading) colors.accent.copy(alpha = 0.5f) else colors.inputBorder,
                shape = RoundedCornerShape(12.dp),
            )
            .padding(6.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(
            Modifier
                .size(52.dp)
                .clip(RoundedCornerShape(8.dp))
                .background(colors.surfaceRaised),
            contentAlignment = Alignment.Center,
        ) {
            if (thumbnail != null) {
                Image(
                    bitmap = thumbnail,
                    contentDescription = attachment.name,
                    modifier = Modifier.fillMaxSize(),
                    contentScale = ContentScale.Crop,
                )
            } else {
                TntIcon(
                    name = if (attachment.isImage) "file_types_image" else "ai_file",
                    size = 22.dp,
                    tint = colors.textSecondary,
                )
            }
            // 上传中：压暗缩略图并叠加旋转指示器与底部进度条。
            if (uploading) {
                val clamped = progress.coerceIn(0f, 1f)
                Box(
                    Modifier.fillMaxSize().background(Color.Black.copy(alpha = 0.5f)),
                    contentAlignment = Alignment.Center,
                ) {
                    Spinner(size = 18.dp, color = Color.White)
                }
                Box(
                    Modifier
                        .align(Alignment.BottomStart)
                        .fillMaxWidth(clamped)
                        .height(3.dp)
                        .background(colors.accent),
                )
            }
            // 移除按钮：位于缩略图右上角的圆形半透明按钮。
            if (onRemove != null && !uploading) {
                Box(
                    Modifier
                        .align(Alignment.TopEnd)
                        .size(20.dp)
                        .clip(CircleShape)
                        .background(Color.Black.copy(alpha = 0.55f))
                        .clickable(onClick = onRemove),
                    contentAlignment = Alignment.Center,
                ) {
                    TntIcon(
                        name = "close_small",
                        size = 12.dp,
                        tint = Color.White,
                        contentDescription = stringResource(R.string.attachment_remove),
                    )
                }
            }
        }
        TntSpacer(width = 8.dp)
        Column(Modifier.widthIn(max = 140.dp)) {
            TntText(
                text = attachment.name,
                style = TntType.labelSmall.copy(fontSize = 12.sp),
                color = colors.textPrimary,
                maxLines = 1,
            )
            TntSpacer(height = 2.dp)
            val statusText = if (uploading) {
                stringResource(R.string.attachment_uploading_progress, (progress.coerceIn(0f, 1f) * 100).toInt())
            } else {
                sizeText
            }
            TntText(
                text = statusText,
                style = TntType.labelSmall,
                color = if (uploading) colors.accent else colors.textSecondary,
                maxLines = 1,
            )
        }
    }
}

/** 异步解码 content URI 的图片为缩略图，解码失败时返回 null 回退为图标展示。 */
@Composable
private fun rememberAttachmentThumbnail(uri: String?): ImageBitmap? {
    val context = LocalContext.current
    val bitmap by produceState<ImageBitmap?>(initialValue = null, uri) {
        value = if (uri.isNullOrBlank()) {
            null
        } else {
            withContext(Dispatchers.IO) {
                runCatching {
                    val source = ImageDecoder.createSource(context.contentResolver, Uri.parse(uri))
                    ImageDecoder.decodeBitmap(source) { decoder, info, _ ->
                        // 限制缩略图最长边为 192px，避免大图占用过多内存。
                        val width = info.size.width.coerceAtLeast(1)
                        val height = info.size.height.coerceAtLeast(1)
                        val longest = maxOf(width, height)
                        if (longest > 192) {
                            val scale = 192f / longest
                            decoder.setTargetSize(
                                (width * scale).toInt().coerceAtLeast(1),
                                (height * scale).toInt().coerceAtLeast(1),
                            )
                        }
                        decoder.allocator = ImageDecoder.ALLOCATOR_SOFTWARE
                    }.asImageBitmap()
                }.getOrNull()
            }
        }
    }
    return bitmap
}

/** 把字节数格式化为人类可读的大小文本，未知大小时返回 null。 */
internal fun formatAttachmentSize(bytes: Long?): String? {
    if (bytes == null || bytes < 0) return null
    return when {
        bytes < 1024L -> "$bytes B"
        bytes < 1024L * 1024L -> String.format(Locale.US, "%.1f KB", bytes / 1024.0)
        else -> String.format(Locale.US, "%.1f MB", bytes / (1024.0 * 1024.0))
    }
}
