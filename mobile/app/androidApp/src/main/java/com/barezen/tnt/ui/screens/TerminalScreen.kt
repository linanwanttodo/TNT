package com.barezen.tnt.ui.screens

// 内嵌终端页面：连接 /ws/terminal 端点，使用 ANSI 感知的等宽渲染器显示彩色输出与光标块，
// 提供 Ctrl/Alt/Esc/Tab/方向键软键盘栏、复制粘贴、清空、重连，并跟随终端字号设置。

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicText
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.platform.LocalClipboardManager
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.rememberTextMeasurer
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.barezen.tnt.R
import com.barezen.tnt.protocol.TermColor
import com.barezen.tnt.protocol.TermCursor
import com.barezen.tnt.protocol.TermLine
import com.barezen.tnt.protocol.TerminalBuffer
import com.barezen.tnt.protocol.TerminalClient
import com.barezen.tnt.protocol.TerminalConnectionState
import com.barezen.tnt.store.TntStore
import com.barezen.tnt.store.Route
import com.barezen.tnt.ui.components.TntEmptyState
import com.barezen.tnt.ui.components.TntIconButton
import com.barezen.tnt.ui.components.TntSpacer
import com.barezen.tnt.ui.components.TntText
import com.barezen.tnt.ui.components.TntTextButton
import com.barezen.tnt.ui.components.TntTopBar
import com.barezen.tnt.ui.components.linkClickable
import com.barezen.tnt.ui.theme.TntFontMono
import com.barezen.tnt.ui.theme.TntType
import com.barezen.tnt.ui.theme.LocalTntColors
import kotlinx.coroutines.launch

// 终端固定配色：深色背景、浅色正文与光标块。
private val TERM_BACKGROUND = Color(0xFF0B0E14)
private val TERM_FOREGROUND = Color(0xFFE6EDF3)
private val TERM_CURSOR = Color(0xFFE6EDF3)
private val TERM_CURSOR_TEXT = Color(0xFF0B0E14)

// ANSI 16 色标准调色板（适配深色终端背景）。
private val ANSI_PALETTE = listOf(
    Color(0xFF1E1E1E),
    Color(0xFFF14C4C),
    Color(0xFF23D18B),
    Color(0xFFF5F543),
    Color(0xFF3B8EEA),
    Color(0xFFD670D6),
    Color(0xFF29B8DB),
    Color(0xFFE5E5E5),
    Color(0xFF666666),
    Color(0xFFFF6E6E),
    Color(0xFF5CF2A8),
    Color(0xFFFFFF7C),
    Color(0xFF6CB6FF),
    Color(0xFFE89BE8),
    Color(0xFF5FE0F5),
    Color(0xFFFFFFFF),
)

/** 调色板索引转 Compose 颜色：前 16 色、6×6×6 色立方与 24 级灰度。 */
private fun indexedTermColor(index: Int): Color = when {
    index in 0..15 -> ANSI_PALETTE[index]
    index in 16..231 -> {
        val i = index - 16
        val r = i / 36
        val g = (i % 36) / 6
        val b = i % 6
        fun level(v: Int) = if (v == 0) 0 else 55 + v * 40
        Color(level(r), level(g), level(b))
    }
    index in 232..255 -> {
        val v = 8 + (index - 232) * 10
        Color(v, v, v)
    }
    else -> TERM_FOREGROUND
}

/** ANSI 颜色转 Compose 颜色，默认色使用回退颜色。 */
private fun resolveTermColor(color: TermColor, fallback: Color): Color = when (color) {
    TermColor.Default -> fallback
    is TermColor.Indexed -> indexedTermColor(color.index)
    is TermColor.Rgb -> Color(color.r, color.g, color.b)
}

/** 构建一行的富文本：应用 ANSI 颜色、粗体/斜体/下划线、反显与光标块。 */
private fun buildTerminalAnnotated(line: TermLine, row: Int, cursor: TermCursor?): AnnotatedString = buildAnnotatedString {
    val cells = line.cells
    val cursorHere = cursor != null && cursor.row == row
    if (cells.isEmpty() && !cursorHere) {
        append(" ")
        return@buildAnnotatedString
    }
    cells.forEachIndexed { col, cell ->
        val style = cell.style
        val isCursor = cursorHere && cursor?.col == col
        val fg = if (isCursor) {
            TERM_CURSOR_TEXT
        } else {
            val base = resolveTermColor(
                if (style.inverse) style.bg else style.fg,
                if (style.inverse) TERM_BACKGROUND else TERM_FOREGROUND,
            )
            if (style.dim) base.copy(alpha = 0.6f) else base
        }
        val bg = if (isCursor) {
            TERM_CURSOR
        } else {
            resolveTermColor(if (style.inverse) style.fg else style.bg, Color.Transparent)
        }
        withStyle(
            SpanStyle(
                color = fg,
                background = bg,
                fontWeight = if (style.bold) FontWeight.Bold else null,
                fontStyle = if (style.italic) FontStyle.Italic else null,
                textDecoration = if (style.underline) TextDecoration.Underline else null,
            ),
        ) { append(cell.ch) }
    }
    // 光标位于行尾或超出已有字符时补齐空白并绘制光标块。
    if (cursorHere && cursor != null && cursor.col >= cells.size) {
        if (cells.isNotEmpty() && cursor.col > cells.size) {
            repeat(cursor.col - cells.size) { append(" ") }
        }
        withStyle(SpanStyle(color = TERM_CURSOR_TEXT, background = TERM_CURSOR)) { append(" ") }
    }
}

/** 将字符转为 Ctrl 控制字符，无法转换时返回 null。 */
private fun controlSequence(ch: Char): Char? = when (ch) {
    in 'a'..'z' -> (ch - 'a' + 1).toChar()
    in 'A'..'Z' -> (ch - 'A' + 1).toChar()
    '[' -> '\u001b'
    '\\' -> '\u001c'
    ']' -> '\u001d'
    '^' -> '\u001e'
    '_' -> '\u001f'
    else -> null
}

@Composable
/** 终端页面：顶部工具栏 + 状态行 + ANSI 等宽输出区 + 软键盘按键栏 + 命令输入行。 */
fun TerminalScreen(store: TntStore, route: Route.Terminal) {
    val colors = LocalTntColors.current
    val clipboard = LocalClipboardManager.current
    val scope = rememberCoroutineScope()
    val defaultTitle = stringResource(R.string.terminal_title)
    val title = route.title.ifBlank { defaultTitle }
    val unavailableTitle = stringResource(R.string.terminal_unavailable_title)
    val unavailableMessage = stringResource(R.string.terminal_unavailable_message, store.terminalEndpoint)
    val retryLabel = stringResource(R.string.terminal_retry)
    val inputHint = stringResource(R.string.terminal_input_hint)
    val copyLabel = stringResource(R.string.terminal_copy)
    val pasteLabel = stringResource(R.string.terminal_paste)
    val clearLabel = stringResource(R.string.terminal_clear)
    val reconnectLabel = stringResource(R.string.terminal_reconnect)
    val copiedLabel = stringResource(R.string.terminal_copied)
    val pasteEmptyLabel = stringResource(R.string.terminal_paste_empty)
    val pastedLabel = stringResource(R.string.terminal_pasted)
    val notConnectedLabel = stringResource(R.string.terminal_not_connected)
    val fontSp = store.state.settings.terminalFontSize

    // 本地连接状态、终端缓冲区与页面级输入状态（仅在页面生命周期内保留）。
    val buffer = remember(route.terminalId) { TerminalBuffer() }
    var version by remember(route.terminalId) { mutableIntStateOf(0) }
    var status by remember(route.terminalId) { mutableStateOf(TerminalConnectionState.Connecting) }
    var detail by remember(route.terminalId) { mutableStateOf<String?>(null) }
    var shellName by remember(route.terminalId) { mutableStateOf("") }
    var workDir by remember(route.terminalId) { mutableStateOf("") }
    var input by remember(route.terminalId) { mutableStateOf("") }
    var ctrlActive by remember(route.terminalId) { mutableStateOf(false) }
    var altActive by remember(route.terminalId) { mutableStateOf(false) }
    var gridCols by remember(route.terminalId) { mutableIntStateOf(80) }
    var gridRows by remember(route.terminalId) { mutableIntStateOf(24) }
    val client = remember(route.terminalId) {
        TerminalClient { cols, rows -> store.terminalSocketUrl(cols, rows) }
    }
    val connected = status == TerminalConnectionState.Connected

    // 送出一段原始按键数据并复位修饰键。
    fun sendRaw(data: String) {
        ctrlActive = false
        altActive = false
        if (data.isNotEmpty()) client.sendInput(data)
    }

    // 发送输入框中的命令：Ctrl 转为控制字符、Alt 前置 ESC，否则补回车。
    fun submitInput() {
        if (!connected || input.isEmpty()) return
        val text = input
        input = ""
        val data = when {
            ctrlActive -> text.map { controlSequence(it) ?: it }.joinToString("")
            altActive -> "\u001b$text\r"
            else -> "$text\r"
        }
        sendRaw(data)
    }

    // 重新连接：清空输出与状态后再次建立 WebSocket 连接。
    fun reconnect() {
        buffer.clearAll()
        version += 1
        detail = null
        shellName = ""
        workDir = ""
        status = TerminalConnectionState.Connecting
        client.connect(gridCols, gridRows)
    }

    // 建立连接并绑定回调，离开页面时关闭连接。
    DisposableEffect(route.terminalId) {
        client.onState = { next, info ->
            scope.launch {
                status = next
                detail = info
            }
        }
        client.onInit = { shell, cwd ->
            scope.launch {
                shellName = shell
                workDir = cwd
            }
        }
        client.onOutput = { text ->
            scope.launch {
                buffer.feed(text)
                version += 1
            }
        }
        client.connect(gridCols, gridRows)
        onDispose { client.close() }
    }

    // 网格尺寸变化时调整缓冲区并通知服务端缩放 PTY。
    val onGridSize: (Int, Int) -> Unit = { cols, rows ->
        if (cols != gridCols || rows != gridRows) {
            gridCols = cols
            gridRows = rows
            buffer.resize(cols, rows)
            version += 1
            client.resize(cols, rows)
        }
    }

    Column(Modifier.fillMaxSize()) {
        TntTopBar(
            title = title,
            subtitle = when (status) {
                TerminalConnectionState.Connecting -> stringResource(R.string.terminal_connecting)
                TerminalConnectionState.Connected -> stringResource(R.string.terminal_connected)
                TerminalConnectionState.Exited -> stringResource(R.string.terminal_exited, detail ?: "?")
                TerminalConnectionState.Disconnected -> stringResource(R.string.terminal_disconnected)
                TerminalConnectionState.Unavailable -> stringResource(R.string.terminal_unavailable_title)
            },
            onBack = { store.back() },
            backContentDescription = stringResource(R.string.page_header_back),
        )
        // 工具栏：复制、粘贴、清空与重连。
        Row(
            Modifier
                .fillMaxWidth()
                .horizontalScroll(rememberScrollState())
                .padding(horizontal = 8.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            TntTextButton(
                text = copyLabel,
                onClick = {
                    clipboard.setText(AnnotatedString(buffer.plainText()))
                    store.showSnackbar(copiedLabel)
                },
            )
            TntTextButton(
                text = pasteLabel,
                onClick = {
                    val text = clipboard.getText()?.text.orEmpty()
                    if (text.isEmpty()) {
                        store.showSnackbar(pasteEmptyLabel)
                    } else if (!connected) {
                        store.showSnackbar(notConnectedLabel)
                    } else {
                        client.sendInput(text.replace("\r\n", "\r").replace("\n", "\r"))
                        store.showSnackbar(pastedLabel)
                    }
                },
            )
            TntTextButton(
                text = clearLabel,
                onClick = {
                    buffer.clearAll()
                    version += 1
                    if (connected) client.sendInput("\u000c")
                },
            )
            TntTextButton(text = reconnectLabel, onClick = { reconnect() })
        }
        // 连接状态行：状态圆点 + shell/目录/端点信息。
        Row(
            Modifier
                .fillMaxWidth()
                .padding(horizontal = 16.dp, vertical = 2.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            val dotColor = when (status) {
                TerminalConnectionState.Connected -> colors.success
                TerminalConnectionState.Connecting -> colors.warning
                else -> colors.textTertiary
            }
            Box(Modifier.size(8.dp).clip(CircleShape).background(dotColor))
            TntSpacer(width = 8.dp)
            val info = listOfNotNull(
                detail?.takeIf { it.isNotBlank() && status != TerminalConnectionState.Connected },
                shellName.takeIf { it.isNotBlank() },
                workDir.takeIf { it.isNotBlank() },
                store.terminalEndpoint.takeIf { shellName.isBlank() && workDir.isBlank() },
            ).joinToString(" · ")
            TntText(
                text = info,
                style = TntType.labelSmall,
                color = colors.textSecondary,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
        // 输出区域：服务不可用且没有输出时展示降级空状态，否则展示 ANSI 终端网格。
        Box(Modifier.weight(1f).fillMaxWidth().background(TERM_BACKGROUND)) {
            if (status == TerminalConnectionState.Unavailable && buffer.isEmpty()) {
                Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
                    TntEmptyState(
                        icon = "terminal",
                        title = unavailableTitle,
                        message = unavailableMessage,
                        actionLabel = retryLabel,
                        onAction = { reconnect() },
                    )
                }
            } else {
                TerminalSurface(
                    buffer = buffer,
                    version = version,
                    fontSp = fontSp,
                    onGridSize = onGridSize,
                    modifier = Modifier.fillMaxSize(),
                )
            }
        }
        // 软键盘按键栏：Ctrl/Alt 修饰键、Esc/Tab、方向键、退格与回车。
        Row(
            Modifier
                .fillMaxWidth()
                .background(colors.surface)
                .padding(vertical = 6.dp),
        ) {
            TerminalKeyBar(
                ctrl = ctrlActive,
                alt = altActive,
                onToggleCtrl = { ctrlActive = !ctrlActive },
                onToggleAlt = { altActive = !altActive },
                onKey = { sequence -> sendRaw(sequence) },
            )
        }
        // 底部命令输入行：输入框 + 发送按钮，未连接时禁用。
        Row(
            Modifier
                .fillMaxWidth()
                .background(colors.surface)
                .imePadding()
                .padding(horizontal = 12.dp, vertical = 8.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            TntText(text = "$", style = TntType.mono, color = colors.textSecondary)
            TntSpacer(width = 8.dp)
            Box(
                Modifier
                    .weight(1f)
                    .clip(RoundedCornerShape(18.dp))
                    .background(colors.surfaceSunken)
                    .border(0.5.dp, colors.inputBorder, RoundedCornerShape(18.dp))
                    .padding(horizontal = 12.dp, vertical = 10.dp),
            ) {
                if (input.isEmpty()) {
                    TntText(
                        text = if (connected) inputHint else notConnectedLabel,
                        style = TntType.monoSmall,
                        color = colors.textTertiary,
                        maxLines = 1,
                    )
                }
                BasicTextField(
                    value = input,
                    onValueChange = { input = it },
                    enabled = connected,
                    singleLine = true,
                    textStyle = TntType.monoSmall.copy(color = colors.textPrimary),
                    cursorBrush = SolidColor(colors.accent),
                    keyboardOptions = KeyboardOptions(imeAction = ImeAction.Send),
                    keyboardActions = KeyboardActions(onSend = { submitInput() }),
                    modifier = Modifier.fillMaxWidth(),
                )
            }
            TntSpacer(width = 6.dp)
            TntIconButton(
                icon = "ai_send",
                onClick = { submitInput() },
                enabled = connected && input.isNotEmpty(),
                contentDescription = stringResource(R.string.terminal_send),
                size = 40.dp,
                iconSize = 18.dp,
            )
        }
    }
}

@Composable
/** 终端输出渲染区：根据容器尺寸计算行列、渲染 ANSI 富文本行并自动滚动到底部。 */
private fun TerminalSurface(
    buffer: TerminalBuffer,
    version: Int,
    fontSp: Int,
    onGridSize: (cols: Int, rows: Int) -> Unit,
    modifier: Modifier = Modifier,
) {
    val density = LocalDensity.current
    val measurer = rememberTextMeasurer()
    val lineHeightSp = fontSp * 1.35f
    val textStyle = remember(fontSp) {
        TextStyle(fontFamily = TntFontMono, fontSize = fontSp.sp, lineHeight = lineHeightSp.sp)
    }
    val verticalState = rememberScrollState()
    val horizontalState = rememberScrollState()

    // 内容变化或尺寸变化后滚动到底部，保持最新输出可见。
    LaunchedEffect(version) {
        withFrameNanos { }
        runCatching { verticalState.scrollTo(verticalState.maxValue) }
    }

    BoxWithConstraints(modifier) {
        // 根据等宽字符宽度与行高计算可见行列数，用于 PTY 尺寸同步。
        val charWidthPx = remember(fontSp, textStyle) {
            measurer.measure("MMMMMMMMMM", style = textStyle, softWrap = false).size.width / 10f
        }
        val lineHeightPx = with(density) { lineHeightSp.sp.toPx() }
        val cols = if (constraints.maxWidth > 0 && charWidthPx > 0f) {
            (constraints.maxWidth / charWidthPx).toInt().coerceIn(20, 240)
        } else {
            80
        }
        val rows = if (constraints.maxHeight > 0 && lineHeightPx > 0f) {
            (constraints.maxHeight / lineHeightPx).toInt().coerceIn(4, 120)
        } else {
            24
        }
        LaunchedEffect(cols, rows) { onGridSize(cols, rows) }

        val lines = buffer.snapshot()
        val cursor = buffer.cursor()
        Column(
            Modifier
                .fillMaxSize()
                .verticalScroll(verticalState)
                .horizontalScroll(horizontalState)
                .padding(horizontal = 6.dp, vertical = 4.dp),
        ) {
            lines.forEachIndexed { row, line ->
                BasicText(
                    text = buildTerminalAnnotated(line, row, cursor),
                    style = textStyle,
                    color = { TERM_FOREGROUND },
                    softWrap = false,
                    maxLines = 1,
                )
            }
        }
    }
}

@Composable
/** 软键盘按键栏：横向滚动的修饰键与特殊按键。 */
private fun TerminalKeyBar(
    ctrl: Boolean,
    alt: Boolean,
    onToggleCtrl: () -> Unit,
    onToggleAlt: () -> Unit,
    onKey: (String) -> Unit,
) {
    Row(
        Modifier
            .fillMaxWidth()
            .horizontalScroll(rememberScrollState())
            .padding(horizontal = 8.dp),
        horizontalArrangement = Arrangement.spacedBy(6.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        TerminalKeyChip(label = stringResource(R.string.terminal_key_ctrl), active = ctrl, onClick = onToggleCtrl)
        TerminalKeyChip(label = stringResource(R.string.terminal_key_alt), active = alt, onClick = onToggleAlt)
        TerminalKeyChip(label = stringResource(R.string.terminal_key_esc), onClick = { onKey("\u001b") })
        TerminalKeyChip(label = stringResource(R.string.terminal_key_tab), onClick = { onKey("\t") })
        TerminalKeyChip(label = "↑", onClick = { onKey("\u001b[A") })
        TerminalKeyChip(label = "↓", onClick = { onKey("\u001b[B") })
        TerminalKeyChip(label = "←", onClick = { onKey("\u001b[D") })
        TerminalKeyChip(label = "→", onClick = { onKey("\u001b[C") })
        TerminalKeyChip(label = stringResource(R.string.terminal_key_backspace), onClick = { onKey("\u007f") })
        TerminalKeyChip(label = stringResource(R.string.terminal_key_enter), onClick = { onKey("\r") })
    }
}

@Composable
/** 终端按键胶囊：支持选中高亮（Ctrl/Alt 修饰键）。 */
private fun TerminalKeyChip(label: String, active: Boolean = false, onClick: () -> Unit) {
    val colors = LocalTntColors.current
    Box(
        Modifier
            .height(34.dp)
            .clip(RoundedCornerShape(8.dp))
            .background(if (active) colors.accent else colors.surfaceSunken)
            .border(0.5.dp, if (active) colors.accent else colors.inputBorder, RoundedCornerShape(8.dp))
            .linkClickable(onClick = onClick)
            .padding(horizontal = 12.dp),
        contentAlignment = Alignment.Center,
    ) {
        TntText(
            text = label,
            style = TntType.label,
            color = if (active) colors.onAccent else colors.textPrimary,
            maxLines = 1,
        )
    }
}
