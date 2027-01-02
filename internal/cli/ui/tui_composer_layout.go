// 输入框软换行 layout：光标定位、选区映射、鼠标点击与渲染共用同一份折行结果。
// 文本变化时只重排改变的逻辑行，渲染只构建可见窗口内的行。
package ui

import (
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/linanwanttodo/TNT/internal/cli/ui/theme"
	"github.com/linanwanttodo/TNT/internal/core/session"
	"github.com/mattn/go-runewidth"
)

// tuiComposerChunk 是逻辑行折出的一段；按行文本缓存，复用时不带逻辑行号。
type tuiComposerChunk struct {
	text     string
	startCol int
}

// tuiComposerLayout 是某一宽度下整个输入文本的视觉行，以及构建它的输入。
type tuiComposerLayout struct {
	width      int
	text       string
	lines      []string
	chunks     map[string][]tuiComposerChunk
	rows       []tuiComposerVisualLine
	texts      []string
	firstRows  []int
	lineStarts []int // 每个逻辑行在全文中的起始码点偏移
	lineRunes  []int // 每个逻辑行的码点数
}

func tuiRuneWidth(r rune) int {
	if r >= 0x20 && r <= 0x7e {
		return 1
	}
	return runewidth.RuneWidth(r)
}

// tuiWrapComposerLine 把一条逻辑行按显示宽度折成若干段。
func tuiWrapComposerLine(line string, width int) []tuiComposerChunk {
	runes := []rune(line)
	if len(runes) == 0 {
		return []tuiComposerChunk{{text: "", startCol: 0}}
	}
	out := make([]tuiComposerChunk, 0, 1)
	start := 0
	lineWidth := 0
	for i := 0; i < len(runes); i++ {
		charWidth := tuiRuneWidth(runes[i])
		if lineWidth+charWidth > width && i > start {
			out = append(out, tuiComposerChunk{text: string(runes[start:i]), startCol: start})
			start = i
			lineWidth = 0
		}
		lineWidth += charWidth
	}
	out = append(out, tuiComposerChunk{text: string(runes[start:]), startCol: start})
	return out
}

// composerLayout 返回当前文本与宽度下的视觉行；文本和宽度都没变时直接返回上次结果。
func (c *TUIChat) composerLayout() *tuiComposerLayout {
	width := maxInt(20, c.Props.Columns-4)
	text := c.inputBuffer().Text()
	prev := c.composerLayoutCache
	if prev != nil && prev.width == width && prev.text == text {
		return prev
	}
	lines := strings.Split(text, "\n")
	if prev == nil {
		prev = &tuiComposerLayout{width: width}
		c.composerLayoutCache = prev
	}
	if prev.width != width {
		prev.lines, prev.chunks = nil, nil
		prev.width = width
	}
	if !sameStringSlice(prev.lines, lines) {
		chunks := prev.chunks
		// 旧行文本只会在改回去时命中，条目涨到两倍就丢掉整张表。
		if chunks == nil || len(chunks) > 2*len(lines)+8 {
			chunks = make(map[string][]tuiComposerChunk, len(lines))
		}
		rows := prev.rows[:0]
		firstRows, lineStarts, lineRunes := prev.firstRows, prev.lineStarts, prev.lineRunes
		if cap(firstRows) < len(lines) {
			firstRows = make([]int, len(lines))
			lineStarts = make([]int, len(lines))
			lineRunes = make([]int, len(lines))
		} else {
			firstRows, lineStarts, lineRunes = firstRows[:len(lines)], lineStarts[:len(lines)], lineRunes[:len(lines)]
		}
		offset := 0
		for index, line := range lines {
			lineChunks, ok := chunks[line]
			if !ok {
				lineChunks = tuiWrapComposerLine(line, width)
				chunks[line] = lineChunks
			}
			firstRows[index] = len(rows)
			lineStarts[index] = offset
			runes := 0
			for _, chunk := range lineChunks {
				rows = append(rows, tuiComposerVisualLine{text: chunk.text, logical: index, startCol: chunk.startCol})
				runes += utf8.RuneCountInString(chunk.text)
			}
			lineRunes[index] = runes
			offset += runes + 1
		}
		if len(rows) == 0 {
			rows = append(rows, tuiComposerVisualLine{text: "", logical: 0, startCol: 0})
		}
		texts := prev.texts
		if cap(texts) < len(rows) {
			texts = make([]string, len(rows))
		} else {
			texts = texts[:len(rows)]
		}
		for i, row := range rows {
			texts[i] = row.text
		}
		prev.lines, prev.chunks, prev.rows, prev.texts = lines, chunks, rows, texts
		prev.firstRows, prev.lineStarts, prev.lineRunes = firstRows, lineStarts, lineRunes
	}
	prev.text = text
	return prev
}

// composerVisibleWindow 给出输入区可见的视觉行范围 [first,last)，让光标留在窗口内。
func (c *TUIChat) composerVisibleWindow(total, cursorVisual int) (int, int) {
	maxRows := maxInt(5, c.Props.Rows*3/10)
	if total <= maxRows {
		c.composerScroll = 0
		return 0, total
	}
	scroll := c.composerScroll
	if cursorVisual >= 0 {
		if cursorVisual < scroll {
			scroll = cursorVisual
		} else if cursorVisual >= scroll+maxRows {
			scroll = cursorVisual - maxRows + 1
		}
	}
	scroll = clampInt(scroll, 0, total-maxRows)
	c.composerScroll = scroll
	return scroll, scroll + maxRows
}

// composerInputRule 画输入区上下两条规则线；有滚出窗口的行时在两端标出隐藏行数。
func (c *TUIChat) composerInputRule(th theme.Theme, top, focused bool) string {
	mark := "↑ " + itoa(c.composerScroll)
	hidden := c.composerScroll
	if !top {
		hidden = len(c.composerLayout().rows) - c.composerScroll - c.composerInputLineCount
		mark = "↓ " + itoa(hidden)
	}
	if hidden <= 0 {
		if top && session.GetSessionFullMode() {
			return tuiFullComposerRule(th, c.Props.Columns, focused)
		}
		return tuiComposerRule(th, c.Props.Columns, focused)
	}
	width := maxInt(1, c.Props.Columns)
	rule := strings.Repeat("─", maxInt(1, width-compRunewidth(mark)-1))
	if top {
		rule = mark + " " + rule
	} else {
		rule = rule + " " + mark
	}
	color := th.Border.Default
	if focused {
		color = th.Accent
	}
	return tuiStyle(rule, color, false, false, false)
}

// cursorRow 返回逻辑位置所在视觉行与该行内的码点列；同一逻辑行的视觉行连续排列。
func (l *tuiComposerLayout) cursorRow(logicalRow, logicalCol int) (int, int) {
	if logicalRow < 0 || logicalRow >= len(l.firstRows) {
		return -1, 0
	}
	first := l.firstRows[logicalRow]
	end := len(l.rows)
	if logicalRow+1 < len(l.firstRows) {
		end = l.firstRows[logicalRow+1]
	}
	visual, col := -1, 0
	for index := first; index < end; index++ {
		line := l.rows[index]
		length := utf8.RuneCountInString(line.text)
		if logicalCol >= line.startCol && logicalCol <= line.startCol+length {
			if visual == -1 || logicalCol < line.startCol+length || index == len(l.rows)-1 {
				visual = index
				col = logicalCol - line.startCol
			}
		}
	}
	return visual, col
}

// startsWithSlashCommand 判断去掉前导空白后的输入是否以 "/" 开头。
func startsWithSlashCommand(text string) bool {
	for _, r := range text {
		if isSpaceRune(r) {
			continue
		}
		return r == '/'
	}
	return false
}

// tuiRunePrefix 返回 text 前 count 个码点组成的子串（count 超出时返回整串）。
func tuiRunePrefix(text string, count int) string {
	if count <= 0 {
		return ""
	}
	n := 0
	for i := range text {
		if n == count {
			return text[:i]
		}
		n++
	}
	return text
}

// tuiRuneByteIndex 返回 text 第 count 个码点处的字节下标（count 超出时返回 len(text)）。
func tuiRuneByteIndex(text string, count int) int {
	if count <= 0 {
		return 0
	}
	n := 0
	for i := range text {
		if n == count {
			return i
		}
		n++
	}
	return len(text)
}

// tuiRuneSlice 返回 text 中 [from,to) 码点区间，避免为切片把整段文本转成 []rune。
func tuiRuneSlice(text string, from, to int) string {
	if from < 0 {
		from = 0
	}
	if to <= from {
		return ""
	}
	start, end := -1, len(text)
	n := 0
	for i := range text {
		if n == from {
			start = i
		}
		if n == to {
			end = i
			break
		}
		n++
	}
	if start < 0 {
		return ""
	}
	return text[start:end]
}

// cursorLogical 返回光标码点偏移所在逻辑行与该行内的列。
func (l *tuiComposerLayout) cursorLogical(cursor int) (int, int) {
	if len(l.lineStarts) == 0 {
		return 0, 0
	}
	if cursor < 0 {
		cursor = 0
	}
	total := l.lineStarts[len(l.lineStarts)-1] + l.lineRunes[len(l.lineRunes)-1]
	if cursor > total {
		cursor = total
	}
	index := sort.Search(len(l.lineStarts), func(i int) bool { return l.lineStarts[i] > cursor }) - 1
	if index < 0 {
		index = 0
	}
	col := cursor - l.lineStarts[index]
	if col > l.lineRunes[index] {
		col = l.lineRunes[index]
	}
	return index, col
}
