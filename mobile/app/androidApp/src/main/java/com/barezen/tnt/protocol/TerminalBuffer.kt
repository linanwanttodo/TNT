package com.barezen.tnt.protocol

// ANSI 终端缓冲区：解析 PTY 输出中的 ANSI/VT 转义序列，维护屏幕网格、回滚历史与光标位置，
// 供等宽终端渲染器绘制彩色文本与光标块。

// 回滚历史最大行数（超出后丢弃最旧的行）。
const val TERMINAL_SCROLLBACK_LINES = 2000

/** ANSI 颜色：默认色、调色板索引（0–255）或 24 位真彩色。 */
sealed interface TermColor {
    data object Default : TermColor
    data class Indexed(val index: Int) : TermColor
    data class Rgb(val r: Int, val g: Int, val b: Int) : TermColor
}

/** 单个字符的显示样式（SGR 状态）。 */
data class TermStyle(
    val fg: TermColor = TermColor.Default,
    val bg: TermColor = TermColor.Default,
    val bold: Boolean = false,
    val dim: Boolean = false,
    val italic: Boolean = false,
    val underline: Boolean = false,
    val inverse: Boolean = false,
    // OSC 8 超链接地址，null 表示无链接。
    val link: String? = null,
)

/** 终端单元格：一个字符及其样式。 */
data class TermCell(val ch: String, val style: TermStyle)

/** 终端渲染行：单元格列表。 */
data class TermLine(val cells: List<TermCell>)

/** 光标快照：位于完整行列表中的绝对行号与列号。 */
data class TermCursor(val row: Int, val col: Int)

/** ANSI 终端缓冲区：处理输出流、光标移动、SGR 样式、清屏与回滚截断。 */
class TerminalBuffer(
    var cols: Int = 80,
    var rows: Int = 24,
    private val scrollbackCap: Int = TERMINAL_SCROLLBACK_LINES,
) {
    // 当前屏幕网格、回滚历史、光标位置与当前样式。
    private val screen = MutableList(rows) { mutableListOf<TermCell>() }
    private val history = ArrayDeque<List<TermCell>>()
    private var cursorRow = 0
    private var cursorCol = 0
    private var style = TermStyle()
    private var cursorVisible = true
    private var savedCursor: Pair<Int, Int>? = null
    // 终端标题（OSC 0/2），供顶栏显示当前运行的程序。
    var title: String = ""
        private set
    // 备用屏幕：进入 1049h 时保存主屏与光标，退出时恢复。
    private var altSaved: Triple<MutableList<MutableList<TermCell>>, Int, Int>? = null
    // 滚动区域（DECSTBM）：top/bottom 为 0 起始的行号，用于局部滚动。
    private var scrollTop = 0
    private var scrollBottom = rows - 1
    // OSC 参数缓冲：收集 OSC 字符串直到 BEL 或 ST 结束。
    private val oscBuf = StringBuilder()
    // DCS 状态：吞掉 Sixel 等设备控制串，避免内容被当作正文打印。
    private var dcsEsc = false
    // 当前生效的 OSC 8 超链接地址。
    private var currentLink: String? = null

    // 解析器状态：普通、ESC、CSI、OSC 与字符集选择。
    private var state = STATE_NORMAL
    private val csiBuf = StringBuilder()
    private var oscEsc = false

    /** 解析并喂入一段 PTY 输出。 */
    fun feed(data: String) {
        for (ch in data) {
            when (state) {
                STATE_NORMAL -> handleNormal(ch)
                STATE_ESC -> handleEsc(ch)
                STATE_CSI -> handleCsiChar(ch)
                STATE_OSC -> handleOsc(ch)
                STATE_DCS -> handleDcs(ch)
                STATE_CHARSET -> state = STATE_NORMAL
            }
        }
    }

    /** 缓冲区是否为空（无回滚且屏幕无内容）。 */
    fun isEmpty(): Boolean = history.isEmpty() && screen.all { it.isEmpty() }

    /** 清空屏幕并将光标归位，保留回滚历史。 */
    fun clearScreen() {
        screen.forEach { it.clear() }
        cursorRow = 0
        cursorCol = 0
    }

    /** 清空屏幕与全部回滚历史。 */
    fun clearAll() {
        history.clear()
        clearScreen()
        savedCursor = null
    }

    /** 调整窗口尺寸：缩小时把顶部行推入回滚，放大时补充空行。 */
    fun resize(newCols: Int, newRows: Int) {
        cols = newCols.coerceIn(10, 500)
        val targetRows = newRows.coerceIn(4, 200)
        while (screen.size > targetRows) {
            history.addLast(screen.removeAt(0))
            trimHistory()
            if (cursorRow > 0) cursorRow--
        }
        while (screen.size < targetRows) screen.add(mutableListOf())
        rows = targetRows
        cursorRow = cursorRow.coerceIn(0, rows - 1)
        cursorCol = cursorCol.coerceIn(0, cols)
    }

    /** 返回用于渲染的完整行列表：回滚历史 + 当前屏幕。 */
    fun snapshot(): List<TermLine> {
        val out = ArrayList<TermLine>(history.size + screen.size)
        history.forEach { out.add(TermLine(it)) }
        screen.forEach { out.add(TermLine(it)) }
        return out
    }

    /** 返回当前光标位置（相对于 snapshot() 的行号）；光标隐藏时返回 null。 */
    fun cursor(): TermCursor? {
        if (!cursorVisible) return null
        return TermCursor(history.size + cursorRow, cursorCol)
    }

    /** 把全部回滚与屏幕内容转换为纯文本（行末空白会裁掉），供复制使用。 */
    fun plainText(): String {
        val builder = StringBuilder()
        history.forEach { line ->
            builder.append(cellsToText(line)).append('\n')
        }
        screen.forEachIndexed { index, line ->
            builder.append(cellsToText(line))
            if (index != screen.lastIndex) builder.append('\n')
        }
        return builder.toString().trimEnd()
    }

    /** 将一行单元格转为字符串并去掉尾部空白。 */
    private fun cellsToText(cells: List<TermCell>): String {
        val builder = StringBuilder(cells.size)
        cells.forEach { builder.append(it.ch) }
        return builder.toString().trimEnd()
    }

    /** 普通状态：处理控制字符与可打印字符。 */
    private fun handleNormal(ch: Char) {
        when {
            ch == '\u001b' -> state = STATE_ESC
            ch == '\r' -> cursorCol = 0
            ch == '\n' -> lineFeed()
            ch == '\b' -> if (cursorCol > 0) cursorCol--
            ch == '\t' -> cursorCol = ((cursorCol / 8) + 1) * 8
            ch.code >= 0x20 -> putChar(ch)
            // 其余控制字符忽略。
        }
    }

    /** ESC 状态：区分 CSI、OSC、字符集选择与两字节转义。 */
    private fun handleEsc(ch: Char) {
        when (ch) {
            '[' -> {
                csiBuf.clear()
                state = STATE_CSI
            }
            ']' -> {
                oscEsc = false
                state = STATE_OSC
            }
            'P' -> {
                // 设备控制串（含 Sixel）：进入吞字符状态直到 ST。
                dcsEsc = false
                state = STATE_DCS
            }
            '(', ')', '*', '+' -> state = STATE_CHARSET
            '7' -> {
                savedCursor = cursorRow to cursorCol
                state = STATE_NORMAL
            }
            '8' -> {
                savedCursor?.let { (r, c) ->
                    cursorRow = r.coerceIn(0, rows - 1)
                    cursorCol = c.coerceIn(0, cols)
                }
                state = STATE_NORMAL
            }
            'c' -> {
                clearAll()
                style = TermStyle()
                state = STATE_NORMAL
            }
            else -> state = STATE_NORMAL
        }
    }

    /** OSC 状态：等待字符串终止符（BEL 或 ESC \）。 */
    private fun handleOsc(ch: Char) {
        when {
            ch == '\u0007' -> finishOsc()
            ch == '\u001b' -> oscEsc = true
            oscEsc && ch == '\\' -> finishOsc()
            else -> {
                oscEsc = false
                oscBuf.append(ch)
            }
        }
    }

    /** 结束一次 OSC 解析：0/2 设置标题，其余序列忽略。 */
    private fun finishOsc() {
        val raw = oscBuf.toString()
        oscBuf.clear()
        state = STATE_NORMAL
        val sep = raw.indexOf(';')
        if (sep <= 0) return
        val code = raw.substring(0, sep)
        when (code) {
            "0", "2" -> title = raw.substring(sep + 1)
            "8" -> {
                // OSC 8 ; params ; uri：uri 为空表示关闭当前链接。
                val rest = raw.substring(sep + 1)
                val sep2 = rest.indexOf(';')
                val uri = if (sep2 >= 0) rest.substring(sep2 + 1) else ""
                currentLink = uri.ifEmpty { null }
            }
        }
    }

    /** DCS 状态：吞掉设备控制串字符直到 ST（ESC \\）或 BEL。 */
    private fun handleDcs(ch: Char) {
        when {
            ch == '\u001b' -> dcsEsc = true
            dcsEsc && ch == '\\' -> {
                dcsEsc = false
                state = STATE_NORMAL
            }
            else -> dcsEsc = false
        }
    }

    /** CSI 状态：收集参数字符直到终止字节，再执行对应操作。 */
    private fun handleCsiChar(ch: Char) {
        if (ch in '@'..'~') {
            handleCsi(csiBuf.toString(), ch)
            state = STATE_NORMAL
        } else if (csiBuf.length < 128) {
            csiBuf.append(ch)
        } else {
            state = STATE_NORMAL
        }
    }

    /** 在光标处写入一个字符，必要时换行。 */
    private fun putChar(ch: Char) {
        // 宽字符（CJK、全角符号）占两列，第二列用空单元格占位。
        val cells = if (isWideChar(ch)) listOf(ch.toString(), "") else listOf(ch.toString())
        for (shown in cells) {
            if (cursorCol >= cols) {
                cursorCol = 0
                lineFeed()
            }
            val line = screen[cursorRow]
            val cellStyle = if (currentLink != null && style.link != currentLink) style.copy(link = currentLink) else style
            val blank = TermCell(" ", cellStyle)
            while (line.size < cursorCol) line.add(blank)
            val cell = TermCell(shown, cellStyle)
            if (cursorCol < line.size) line[cursorCol] = cell else line.add(cell)
            cursorCol++
        }
    }

    /** 判断字符是否为占两列的宽字符（CJK 与全角符号）。 */
    private fun isWideChar(ch: Char): Boolean {
        val code = ch.code
        return (code in 0x1100..0x115F) || (code in 0x2E80..0xA4CF) ||
            (code in 0xAC00..0xD7A3) || (code in 0xF900..0xFAFF) ||
            (code in 0xFE30..0xFE6F) || (code in 0xFF00..0xFF60) ||
            (code in 0xFFE0..0xFFE6)
    }

    /** 换行：到达屏幕底部时把顶部一行滚入回滚历史。 */
    private fun lineFeed() {
        cursorRow++
        if (cursorRow >= rows) {
            val top = screen.removeAt(0)
            history.addLast(top)
            trimHistory()
            screen.add(mutableListOf())
            cursorRow = rows - 1
        }
    }

    /** 截断超出上限的回滚历史。 */
    private fun trimHistory() {
        while (history.size > scrollbackCap) history.removeFirst()
    }

    /** 解析并执行 CSI 转义序列。 */
    private fun handleCsi(raw: String, final: Char) {
        val isPrivate = raw.startsWith("?") || raw.startsWith(">") || raw.startsWith("!")
        val body = if (isPrivate) raw.substring(1) else raw
        val params = if (body.isEmpty()) emptyList() else body.split(';').map { part ->
            part.toIntOrNull() ?: 0
        }
        fun p(index: Int, def: Int = 1): Int = (params.getOrNull(index) ?: 0).let { if (it == 0) def else it }

        // 私有模式：光标显示/隐藏与备用屏幕切换。
        if (isPrivate) {
            if (final == 'h' || final == 'l') {
                val on = final == 'h'
                params.forEach { mode ->
                    when (mode) {
                        25 -> cursorVisible = on
                        47, 1047 -> if (on) enterAltScreen() else leaveAltScreen()
                        1049 -> if (on) {
                            savedCursor = cursorRow to cursorCol
                            enterAltScreen()
                        } else {
                            leaveAltScreen()
                            savedCursor?.let { (r, c) ->
                                cursorRow = r.coerceIn(0, rows - 1)
                                cursorCol = c.coerceIn(0, cols)
                            }
                        }
                    }
                }
            }
            return
        }

        when (final) {
            'm' -> applySgr(params)
            'A' -> cursorRow = (cursorRow - p(0)).coerceAtLeast(0)
            'B' -> cursorRow = (cursorRow + p(0)).coerceAtMost(rows - 1)
            'C' -> cursorCol = (cursorCol + p(0)).coerceAtMost(cols)
            'D' -> cursorCol = (cursorCol - p(0)).coerceAtLeast(0)
            'E' -> {
                cursorRow = (cursorRow + p(0)).coerceAtMost(rows - 1)
                cursorCol = 0
            }
            'F' -> {
                cursorRow = (cursorRow - p(0)).coerceAtLeast(0)
                cursorCol = 0
            }
            'G', '`' -> cursorCol = (p(0) - 1).coerceIn(0, cols)
            'd' -> cursorRow = (p(0) - 1).coerceIn(0, rows - 1)
            'H', 'f' -> {
                cursorRow = (p(0) - 1).coerceIn(0, rows - 1)
                cursorCol = (p(1) - 1).coerceIn(0, cols)
            }
            'J' -> eraseDisplay(params.getOrNull(0) ?: 0)
            'K' -> eraseLine(params.getOrNull(0) ?: 0)
            'P' -> deleteChars(p(0))
            '@' -> insertChars(p(0))
            'X' -> eraseChars(p(0))
            'L' -> insertLines(p(0))
            'M' -> deleteLines(p(0))
            'S' -> scrollUp(p(0))
            'T' -> scrollDown(p(0))
            'r' -> {
                // DECSTBM：设置滚动区域（缺省为整屏）。
                val top = (params.getOrNull(0) ?: 0).let { if (it <= 0) 1 else it } - 1
                val bottom = (params.getOrNull(1) ?: 0).let { if (it <= 0) rows else it } - 1
                scrollTop = top.coerceIn(0, rows - 1)
                scrollBottom = bottom.coerceIn(scrollTop, rows - 1)
                cursorRow = 0
                cursorCol = 0
            }
            's' -> savedCursor = cursorRow to cursorCol
            'u' -> savedCursor?.let { (r, c) ->
                cursorRow = r.coerceIn(0, rows - 1)
                cursorCol = c.coerceIn(0, cols)
            }
        }
    }

    /** 应用 SGR 样式序列（颜色、粗体、斜体、下划线、反显）。 */
    private fun applySgr(input: List<Int>) {
        val params = if (input.isEmpty()) listOf(0) else input
        var i = 0
        while (i < params.size) {
            val code = params[i]
            when (code) {
                0 -> style = TermStyle()
                1 -> style = style.copy(bold = true)
                2 -> style = style.copy(dim = true)
                3 -> style = style.copy(italic = true)
                4 -> style = style.copy(underline = true)
                7 -> style = style.copy(inverse = true)
                22 -> style = style.copy(bold = false, dim = false)
                23 -> style = style.copy(italic = false)
                24 -> style = style.copy(underline = false)
                27 -> style = style.copy(inverse = false)
                in 30..37 -> style = style.copy(fg = TermColor.Indexed(code - 30))
                in 90..97 -> style = style.copy(fg = TermColor.Indexed(code - 90 + 8))
                39 -> style = style.copy(fg = TermColor.Default)
                in 40..47 -> style = style.copy(bg = TermColor.Indexed(code - 40))
                in 100..107 -> style = style.copy(bg = TermColor.Indexed(code - 100 + 8))
                49 -> style = style.copy(bg = TermColor.Default)
                38, 48 -> {
                    val isFg = code == 38
                    when (params.getOrNull(i + 1)) {
                        5 -> {
                            val idx = (params.getOrNull(i + 2) ?: 0).coerceIn(0, 255)
                            style = if (isFg) style.copy(fg = TermColor.Indexed(idx)) else style.copy(bg = TermColor.Indexed(idx))
                            i += 2
                        }
                        2 -> {
                            if (i + 4 < params.size) {
                                val rgb = TermColor.Rgb(
                                    params[i + 2].coerceIn(0, 255),
                                    params[i + 3].coerceIn(0, 255),
                                    params[i + 4].coerceIn(0, 255),
                                )
                                style = if (isFg) style.copy(fg = rgb) else style.copy(bg = rgb)
                                i += 4
                            }
                        }
                    }
                }
            }
            i++
        }
    }

    /** 擦除显示区域：0 光标到末尾、1 开头到光标、2 整屏、3 整屏并清空回滚。 */
    private fun eraseDisplay(mode: Int) {
        when (mode) {
            0 -> {
                eraseLine(0)
                for (r in cursorRow + 1 until rows) screen[r].clear()
            }
            1 -> {
                for (r in 0 until cursorRow) screen[r].clear()
                eraseLine(1)
            }
            else -> {
                screen.forEach { it.clear() }
                if (mode == 3) history.clear()
            }
        }
    }

    /** 擦除当前行：0 光标到行尾、1 行首到光标、2 整行。 */
    private fun eraseLine(mode: Int) {
        val line = screen[cursorRow]
        when (mode) {
            0 -> if (cursorCol < line.size) {
                while (line.size > cursorCol) line.removeAt(line.size - 1)
            }
            1 -> {
                val end = cursorCol.coerceAtMost(line.size - 1)
                for (i in 0..end) if (i < line.size) line[i] = TermCell(" ", style)
            }
            else -> line.clear()
        }
    }

    /** 从光标处删除若干字符。 */
    private fun deleteChars(count: Int) {
        val line = screen[cursorRow]
        if (cursorCol >= line.size) return
        val end = (cursorCol + count).coerceAtMost(line.size)
        repeat(end - cursorCol) { line.removeAt(cursorCol) }
    }

    /** 在光标处插入若干空白单元格。 */
    private fun insertChars(count: Int) {
        val line = screen[cursorRow]
        while (line.size < cursorCol) line.add(TermCell(" ", TermStyle()))
        repeat(count) { line.add(cursorCol, TermCell(" ", style)) }
    }

    /** 从光标处擦除若干字符（替换为空格）。 */
    private fun eraseChars(count: Int) {
        val line = screen[cursorRow]
        for (i in cursorCol until (cursorCol + count).coerceAtMost(line.size)) {
            line[i] = TermCell(" ", style)
        }
    }

    /** 在光标行插入空行，底部行被挤出屏幕。 */
    private fun insertLines(count: Int) {
        repeat(count) { screen.add(cursorRow, mutableListOf()) }
        while (screen.size > rows) screen.removeAt(screen.size - 1)
    }

    /** 删除光标行并向下补充空行。 */
    private fun deleteLines(count: Int) {
        repeat(count) {
            if (cursorRow < screen.size) screen.removeAt(cursorRow)
            screen.add(mutableListOf())
        }
        while (screen.size > rows) screen.removeAt(screen.size - 1)
    }

    /** 向上滚动指定行数（顶部行进入回滚历史）。 */
    private fun scrollUp(count: Int) {
        repeat(count) {
            if (scrollTop == 0 && scrollBottom == rows - 1) {
                val top = screen.removeAt(0)
                history.addLast(top)
                trimHistory()
                screen.add(mutableListOf())
            } else {
                // 限定滚动区域：区域顶部行移入历史，区域底部补空行。
                val top = screen.removeAt(scrollTop)
                history.addLast(top)
                trimHistory()
                screen.add(scrollBottom, mutableListOf())
            }
        }
    }

    /** 向下滚动指定行数（区域顶部补空行，区域底部丢弃）。 */
    private fun scrollDown(count: Int) {
        repeat(count) {
            if (scrollTop == 0 && scrollBottom == rows - 1) {
                screen.add(0, mutableListOf())
                screen.removeAt(screen.size - 1)
            } else {
                screen.removeAt(scrollBottom)
                screen.add(scrollTop, mutableListOf())
            }
        }
    }

    /** 进入备用屏幕：保存主屏与光标位置，清空显示区域。 */
    private fun enterAltScreen() {
        if (altSaved != null) return
        val saved = MutableList(rows) { screen[it].toMutableList() }
        altSaved = Triple(saved, cursorRow, cursorCol)
        screen.forEach { it.clear() }
        cursorRow = 0
        cursorCol = 0
    }

    /** 退出备用屏幕：恢复此前保存的主屏内容与光标。 */
    private fun leaveAltScreen() {
        val saved = altSaved ?: return
        val (lines, r, c) = saved
        for (i in screen.indices) {
            screen[i].clear()
            if (i < lines.size) screen[i].addAll(lines[i])
        }
        cursorRow = r.coerceIn(0, rows - 1)
        cursorCol = c.coerceIn(0, cols)
        altSaved = null
    }

    private companion object {
        const val STATE_NORMAL = 0
        const val STATE_ESC = 1
        const val STATE_CSI = 2
        const val STATE_OSC = 3
        const val STATE_CHARSET = 4
        const val STATE_DCS = 5
    }
}
