package com.barezen.tnt.ui.screens

// 文件查看页面：支持本地图片预览、文本文件按行号展示以及复制内容。

import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.util.Base64
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalClipboardManager
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import com.barezen.tnt.R
import com.barezen.tnt.store.TntStore
import com.barezen.tnt.store.Route
import com.barezen.tnt.ui.components.TntEmptyState
import com.barezen.tnt.ui.components.TntIconButton
import com.barezen.tnt.ui.components.TntText
import com.barezen.tnt.ui.components.TntTopBar
import com.barezen.tnt.ui.theme.TntType
import com.barezen.tnt.ui.theme.LocalTntColors
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import java.io.File

// 文本文件最大可读取字节数（1 MB）。
private const val MAX_TEXT_BYTES = 1024L * 1024L

// 可预览的图片扩展名集合。
private val IMAGE_EXTENSIONS = setOf("png", "jpg", "jpeg", "gif", "webp", "bmp", "heic")

/** 根据路径扩展名判断是否为可预览的图片。 */
fun isImagePath(path: String): Boolean {
    val ext = path.substringBefore('?').substringAfterLast('.', "").lowercase()
    return ext in IMAGE_EXTENSIONS
}

/** 读取本地文本文件，超过大小上限或读取失败时返回 null。 */
private fun readLocalText(path: String): String? {
    val file = File(path)
    if (!file.isFile || file.length() > MAX_TEXT_BYTES) return null
    return runCatching { file.readText() }.getOrNull()
}

/** 解码图片：支持 file:// 路径、data URI、裸 Base64 内容以及本地文件路径。 */
private fun decodeImage(path: String, content: String?): Bitmap? {
    val raw = content?.trim().orEmpty()
    // 优先尝试从传入内容（文件路径、data URI 或 Base64）解码图片。
    if (raw.isNotEmpty()) {
        val isDataUri = raw.startsWith("data:image/")
        if (raw.startsWith("file://")) {
            runCatching { BitmapFactory.decodeFile(raw.removePrefix("file://")) }.getOrNull()?.let { return it }
        }
        if (isDataUri || (raw.length > 32 && raw.none { it.isWhitespace() } && !raw.startsWith("http"))) {
            val base64 = if (isDataUri) raw.substringAfter(',') else raw
            runCatching {
                val bytes = Base64.decode(base64, Base64.DEFAULT)
                BitmapFactory.decodeByteArray(bytes, 0, bytes.size)
            }.getOrNull()?.let { return it }
        }
    }
    // 内容不可用时回退到按路径读取本地图片文件。
    val local = path.removePrefix("file://")
    val file = File(local)
    if (file.isFile) {
        return runCatching { BitmapFactory.decodeFile(file.absolutePath) }.getOrNull()
    }
    return null
}

@Composable
/** 文件查看页：按文件类型展示图片、带行号的文本或空状态，并支持复制文本。 */
fun FileViewerScreen(store: TntStore, route: Route.FileViewer) {
    val colors = LocalTntColors.current
    val clipboard = LocalClipboardManager.current
    val path = route.path
    val isImage = isImagePath(path)
    val copiedLabel = stringResource(R.string.file_viewer_copied)

    // 异步加载文本内容（未随路由传入且非图片时）。
    val content by produceState<String?>(initialValue = route.content, path) {
        if (value == null && !isImage) {
            value = withContext(Dispatchers.IO) { readLocalText(path) }
        }
    }
    // 异步解码图片内容。
    val bitmap by produceState<Bitmap?>(initialValue = null, path, route.content) {
        if (isImage) {
            value = withContext(Dispatchers.IO) { decodeImage(path, route.content) }
        }
    }

    // 页面布局：顶部栏 + 内容区域。
    Column(Modifier.fillMaxSize()) {
        TntTopBar(
            title = path.substringAfterLast('/').ifBlank { path },
            subtitle = path,
            onBack = { store.back() },
            backContentDescription = stringResource(R.string.page_header_back),
            // 文本已加载时在顶部栏显示复制按钮。
            actions = {
                if (!isImage && content != null) {
                    TntIconButton(
                        icon = "copy",
                        onClick = {
                            clipboard.setText(AnnotatedString(content.orEmpty()))
                            store.showSnackbar(copiedLabel)
                        },
                        size = 40.dp,
                        iconSize = 18.dp,
                        contentDescription = stringResource(R.string.file_viewer_copy),
                    )
                }
            },
        )
        // 内容区域按类型分别渲染图片、带行号文本或空状态。
        when {
            isImage -> {
                val preview = bitmap
                // 图片预览：解码成功时铺满可用区域并按比例适配。
                if (preview != null) {
                    Box(
                        Modifier
                            .weight(1f)
                            .fillMaxWidth()
                            .background(colors.surfaceSunken)
                            .padding(12.dp),
                        contentAlignment = Alignment.Center,
                    ) {
                        Image(
                            bitmap = preview.asImageBitmap(),
                            contentDescription = path,
                            modifier = Modifier.fillMaxWidth(),
                            contentScale = ContentScale.Fit,
                        )
                    }
                // 图片无法解码时显示空状态。
                } else {
                    Box(Modifier.weight(1f).fillMaxWidth(), contentAlignment = Alignment.Center) {
                        TntEmptyState(
                            icon = "file_types_image",
                            title = stringResource(R.string.file_viewer_image_unavailable_title),
                            message = stringResource(R.string.file_viewer_image_unavailable_message, path),
                        )
                    }
                }
            }
            // Markdown 文件直接按富文本渲染（代码块、表格、公式、链接可点击）。
            content != null && (path.endsWith(".md", true) || path.endsWith(".markdown", true)) -> {
                val vertical = rememberScrollState()
                Column(
                    Modifier
                        .weight(1f)
                        .fillMaxWidth()
                        .verticalScroll(vertical)
                        .padding(horizontal = 16.dp, vertical = 10.dp),
                ) {
                    com.barezen.tnt.ui.components.TntMarkdown(
                        content = content.orEmpty(),
                        onOpenLink = { store.openMarkdownTarget(it) },
                    )
                }
            }
            // 文本展示：带行号的等宽字体，支持横向与纵向滚动。
            content != null -> {
                val lines = remember(content) { content.orEmpty().split("\n") }
                val vertical = rememberScrollState()
                val horizontal = rememberScrollState()
                Box(
                    Modifier
                        .weight(1f)
                        .fillMaxWidth()
                        .verticalScroll(vertical)
                        .horizontalScroll(horizontal),
                ) {
                    Column(Modifier.padding(top = 8.dp, bottom = 8.dp, end = 16.dp)) {
                        lines.forEachIndexed { index, line ->
                            Row {
                                TntText(
                                    text = (index + 1).toString(),
                                    style = TntType.monoSmall,
                                    color = colors.textTertiary,
                                    modifier = Modifier.width(52.dp).padding(end = 10.dp),
                                    textAlign = TextAlign.End,
                                    softWrap = false,
                                )
                                TntText(
                                    text = line.ifEmpty { " " },
                                    style = TntType.mono,
                                    color = colors.codeText,
                                    softWrap = false,
                                )
                            }
                        }
                    }
                }
            }
            // 内容不可用时显示空状态。
            else -> {
                Box(Modifier.weight(1f).fillMaxWidth(), contentAlignment = Alignment.Center) {
                    TntEmptyState(
                        icon = if (isImage) "file_types_image" else "file_types_text",
                        title = stringResource(R.string.file_viewer_empty_title),
                        message = stringResource(R.string.file_viewer_empty_message, path),
                    )
                }
            }
        }
    }
}
