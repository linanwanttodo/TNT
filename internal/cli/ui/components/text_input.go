// 输入框渲染组件（对应 gemini-cli TextInput 的渲染端口）：绘制缓冲区的可视行、
// 处理鼠标选区/双击选词/拖选复制/粘贴，并通过 composer 选区通道暴露给全局鼠标事件。
// 按键分发属于 UserInput，不在这里。
//
// 来源：extensions/cli/src/ui/components/TextInput.tsx
package components

import (
	"os"
	"strings"
	"time"
	"unicode"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

const c192DoubleClickMs = 400

// TextPoint 是可视网格中的坐标（绝对可视行 + 该行码点列）。
type TextPoint struct {
	Row int
	Col int
}

// ComposerSelectionRange 是输入框选区（锚点与焦点）。
type ComposerSelectionRange struct {
	Anchor TextPoint
	Focus  TextPoint
}

// MouseEvent 是鼠标事件（与 utils/mouse.ts 字段一致）。
type MouseEvent struct {
	Name  string // left-press | left-drag | left-release | ...
	Row   int
	Col   int
	Ctrl  bool
	Meta  bool
	Shift bool
}

// CopyOutcome 是复制结果：成功通道与可能的落盘路径。
type CopyOutcome struct {
	Channels []string
	File     string
}

// CopyTextToClipboard 与 ReadClipboardText 是可注入的剪贴板操作（测试替换）。
// shortcut: extensions/cli/src/utils/clipboardText.ts 尚未落盘；落盘后改为调用其 Go 版。
var (
	CopyTextToClipboard = func(text string) (CopyOutcome, error) {
		return CopyOutcome{Channels: []string{"osc52"}}, nil
	}
	ReadClipboardText = func() (string, error) {
		return "", nil
	}
)

// TextInputBuffer 是输入框需要的文本缓冲区接口（对应 text-buffer.ts 的 TextBuffer）。
type TextInputBuffer interface {
	Text() string
	AllVisualLines() []string
	VisualToLogicalMap() [][2]int
	VisualScrollRow() int
	Cursor() TextPoint
	MoveToVisualPosition(row, col int)
	GetLogicalPositionFromVisual(row, col int) (TextPoint, bool)
	ReplaceRange(startRow, startCol, endRow, endCol int, text string)
}

// VisualTextBuffer 是 TextInputBuffer 的最小实现：按宽度折行并维护逻辑/可视映射。
type VisualTextBuffer struct {
	lines     []string
	cursor    TextPoint // 逻辑坐标
	width     int
	height    int
	visual    []string
	visualMap [][2]int
	scrollRow int
}

// NewVisualTextBuffer 创建缓冲区；光标初始在文本起点（与 gemini-cli 一致）。
func NewVisualTextBuffer(initialText string, width, height int) *VisualTextBuffer {
	if width <= 0 {
		width = 20
	}
	if height <= 0 {
		height = 4
	}
	b := &VisualTextBuffer{width: width, height: height}
	if initialText == "" {
		b.lines = []string{""}
	} else {
		b.lines = strings.Split(initialText, "\n")
	}
	b.rebuild()
	return b
}

func (b *VisualTextBuffer) rebuild() {
	b.visual = b.visual[:0]
	b.visualMap = b.visualMap[:0]
	for row, line := range b.lines {
		runes := []rune(line)
		if len(runes) == 0 {
			b.visual = append(b.visual, "")
			b.visualMap = append(b.visualMap, [2]int{row, 0})
			continue
		}
		start := 0
		for start < len(runes) {
			end := start + b.width
			if end > len(runes) {
				end = len(runes)
			}
			b.visual = append(b.visual, string(runes[start:end]))
			b.visualMap = append(b.visualMap, [2]int{row, start})
			start = end
		}
	}
}

func (b *VisualTextBuffer) Text() string { return strings.Join(b.lines, "\n") }

func (b *VisualTextBuffer) AllVisualLines() []string { return append([]string(nil), b.visual...) }

func (b *VisualTextBuffer) VisualToLogicalMap() [][2]int {
	return append([][2]int(nil), b.visualMap...)
}

func (b *VisualTextBuffer) VisualScrollRow() int { return b.scrollRow }

func (b *VisualTextBuffer) Cursor() TextPoint { return b.cursor }

func (b *VisualTextBuffer) cursorVisual() TextPoint {
	if b.cursor.Row < 0 || b.cursor.Row >= len(b.lines) {
		return TextPoint{}
	}
	lineRunes := []rune(b.lines[b.cursor.Row])
	col := b.cursor.Col
	if col < 0 {
		col = 0
	}
	if col > len(lineRunes) {
		col = len(lineRunes)
	}
	// 找到覆盖该逻辑列的折行块；行尾落在最后一个块。
	targetStart := (col / b.width) * b.width
	for index, mapping := range b.visualMap {
		if mapping[0] == b.cursor.Row && mapping[1] == targetStart {
			return TextPoint{Row: index, Col: col - mapping[1]}
		}
	}
	return TextPoint{Row: b.cursor.Row, Col: col}
}

func (b *VisualTextBuffer) MoveToVisualPosition(row, col int) {
	if row < 0 || row >= len(b.visualMap) {
		return
	}
	logicalRow := b.visualMap[row][0]
	startCol := b.visualMap[row][1]
	if logicalRow < 0 || logicalRow >= len(b.lines) {
		return
	}
	lineLen := len([]rune(b.lines[logicalRow]))
	col = clampInt(col, 0, lineLen-startCol)
	b.cursor = TextPoint{Row: logicalRow, Col: startCol + col}
}

func (b *VisualTextBuffer) GetLogicalPositionFromVisual(row, col int) (TextPoint, bool) {
	if row < 0 || row >= len(b.visualMap) {
		return TextPoint{}, false
	}
	logicalRow := b.visualMap[row][0]
	startCol := b.visualMap[row][1]
	lineLen := len([]rune(b.lines[logicalRow]))
	return TextPoint{Row: logicalRow, Col: clampInt(startCol+col, 0, lineLen)}, true
}

func (b *VisualTextBuffer) ReplaceRange(startRow, startCol, endRow, endCol int, text string) {
	if startRow > endRow || (startRow == endRow && startCol > endCol) {
		startRow, endRow = endRow, startRow
		startCol, endCol = endCol, startCol
	}
	startRow = clampInt(startRow, 0, len(b.lines)-1)
	endRow = clampInt(endRow, 0, len(b.lines)-1)
	startRunes := []rune(b.lines[startRow])
	startCol = clampInt(startCol, 0, len(startRunes))
	endRunes := []rune(b.lines[endRow])
	endCol = clampInt(endCol, 0, len(endRunes))
	inserted := strings.Split(text, "\n")
	before := string(startRunes[:startCol])
	after := string(endRunes[endCol:])
	newLines := make([]string, 0, len(b.lines)-(endRow-startRow)+len(inserted))
	newLines = append(newLines, b.lines[:startRow]...)
	if len(inserted) == 1 {
		newLines = append(newLines, before+inserted[0]+after)
	} else {
		newLines = append(newLines, before+inserted[0])
		newLines = append(newLines, inserted[1:len(inserted)-1]...)
		newLines = append(newLines, inserted[len(inserted)-1]+after)
	}
	newLines = append(newLines, b.lines[endRow+1:]...)
	b.lines = newLines
	cursorRow := startRow + len(inserted) - 1
	cursorCol := len([]rune(inserted[len(inserted)-1]))
	if len(inserted) == 1 {
		cursorCol += startCol
	}
	b.cursor = TextPoint{Row: cursorRow, Col: cursorCol}
	b.rebuild()
}

// ---- 选区通道（对应 selection/composerChannel.ts） ----

// ComposerSelectionChannel 是全局鼠标事件与输入框通信的接口。
type ComposerSelectionChannel interface {
	HitTest(row, col int) bool
	HandleMouse(event MouseEvent) bool
	HasSelection() bool
	HasText() bool
	CopySelection()
	SelectAll()
	PasteClipboard()
	ClearSelection()
}

var activeComposerChannel ComposerSelectionChannel

// SetComposerSelectionChannel 注册当前活动通道，返回清理函数。
func SetComposerSelectionChannel(ch ComposerSelectionChannel) func() {
	activeComposerChannel = ch
	return func() {
		if activeComposerChannel == ch {
			activeComposerChannel = nil
		}
	}
}

// GetComposerSelectionChannel 返回当前活动通道；未挂载时为 nil。
func GetComposerSelectionChannel() ComposerSelectionChannel {
	return activeComposerChannel
}

// TextInputProps 是输入框组件的属性。
type TextInputProps struct {
	Buffer              TextInputBuffer
	Placeholder         string
	Focus               bool
	AllowMouseSelection bool
	OnStatusMessage     func(message string)
	Columns             int
	Rows                int
}

// TextInput 是输入框的视图与选区状态。
type TextInput struct {
	Props TextInputProps

	selection    *ComposerSelectionRange
	press        *TextPoint
	dragging     bool
	lastClick    *c192ClickRecord
	previousText string
}

type c192ClickRecord struct {
	at    time.Time
	point TextPoint
}

// NewTextInput 创建输入框并注册 composer 选区通道；返回清理函数。
func NewTextInput(props TextInputProps) (*TextInput, func()) {
	if props.Columns <= 0 {
		props.Columns = 20
	}
	if props.Rows <= 0 {
		props.Rows = 4
	}
	input := &TextInput{Props: props}
	if props.Buffer != nil {
		input.previousText = props.Buffer.Text()
	}
	cleanup := SetComposerSelectionChannel(input)
	return input, cleanup
}

func (t *TextInput) allowSelection() bool {
	if !t.Props.Focus {
		return false
	}
	return true
}

func (t *TextInput) updateSelection(next *ComposerSelectionRange) {
	t.selection = next
}

func compareVisualPoints(a, b TextPoint) int {
	if a.Row != b.Row {
		if a.Row < b.Row {
			return -1
		}
		return 1
	}
	if a.Col != b.Col {
		if a.Col < b.Col {
			return -1
		}
		return 1
	}
	return 0
}

func isCollapsedSelection(rangeValue *ComposerSelectionRange) bool {
	return rangeValue == nil || compareVisualPoints(rangeValue.Anchor, rangeValue.Focus) == 0
}

func orderVisualPoints(a, b TextPoint) (start, end TextPoint) {
	if compareVisualPoints(a, b) <= 0 {
		return a, b
	}
	return b, a
}

func clampVisualPoint(point TextPoint, visualLines []string) TextPoint {
	if len(visualLines) == 0 {
		return TextPoint{}
	}
	row := clampInt(point.Row, 0, len(visualLines)-1)
	line := []rune(visualLines[row])
	col := clampInt(point.Col, 0, len(line))
	return TextPoint{Row: row, Col: col}
}

func visualColFromX(line string, x int) int {
	if x <= 0 {
		return 0
	}
	chars := []rune(line)
	cell := 0
	for index, ch := range chars {
		width := c192RuneWidth(ch)
		if width < 1 {
			width = 1
		}
		if x < cell+width {
			if x >= cell+width/2 && width > 1 {
				return index + 1
			}
			return index
		}
		cell += width
	}
	return len(chars)
}

func selectionOnVisualLine(rangeValue *ComposerSelectionRange, row int, line string) *struct{ start, end int } {
	if rangeValue == nil || isCollapsedSelection(rangeValue) {
		return nil
	}
	start, end := orderVisualPoints(rangeValue.Anchor, rangeValue.Focus)
	if row < start.Row || row > end.Row {
		return nil
	}
	length := len([]rune(line))
	from := 0
	if row == start.Row {
		from = c192MinInt(start.Col, length)
	}
	to := length
	if row == end.Row {
		to = c192MinInt(end.Col, length)
	}
	if to <= from {
		return nil
	}
	return &struct{ start, end int }{start: from, end: to}
}

func selectedVisualText(rangeValue *ComposerSelectionRange, visualLines []string, visualToLogical [][2]int) string {
	if rangeValue == nil || isCollapsedSelection(rangeValue) {
		return ""
	}
	start, end := orderVisualPoints(rangeValue.Anchor, rangeValue.Focus)
	var text strings.Builder
	for row := start.Row; row <= end.Row && row < len(visualLines)+1; row++ {
		line := ""
		if row < len(visualLines) {
			line = visualLines[row]
		}
		runes := []rune(line)
		from := 0
		if row == start.Row {
			from = c192MinInt(start.Col, len(runes))
		}
		to := len(runes)
		if row == end.Row {
			to = c192MinInt(end.Col, len(runes))
		}
		if row > start.Row && row-1 < len(visualToLogical) && row < len(visualToLogical) {
			sameLogical := visualToLogical[row][0] == visualToLogical[row-1][0]
			if !sameLogical {
				text.WriteString("\n")
			}
		}
		if row < start.Row {
			continue
		}
		if to > from {
			text.WriteString(string(runes[from:to]))
		}
		if row == end.Row {
			break
		}
	}
	return text.String()
}

func wordRangeInLine(line string, col int) (start, end int) {
	chars := []rune(line)
	if len(chars) == 0 {
		return 0, 0
	}
	at := clampInt(col, 0, len(chars)-1)
	kind := func(ch rune) int {
		if unicode.IsSpace(ch) {
			return 0
		}
		if unicode.IsLetter(ch) || unicode.IsNumber(ch) || ch == '_' {
			return 1
		}
		return 2
	}
	target := kind(chars[at])
	start = at
	end = at + 1
	for start > 0 && kind(chars[start-1]) == target {
		start--
	}
	for end < len(chars) && kind(chars[end]) == target {
		end++
	}
	return start, end
}

func countCopiedLines(selected string) int {
	if selected == "" {
		return 0
	}
	return strings.Count(selected, "\n") + 1
}

func (t *TextInput) status(message string) {
	if t.Props.OnStatusMessage != nil {
		t.Props.OnStatusMessage(message)
	}
}

func (t *TextInput) pointFromLocal(x, y int) (TextPoint, bool) {
	buffer := t.Props.Buffer
	if buffer == nil {
		return TextPoint{}, false
	}
	visualRow := buffer.VisualScrollRow() + y
	lines := buffer.AllVisualLines()
	if visualRow < 0 || visualRow >= len(lines) {
		return TextPoint{}, false
	}
	point := TextPoint{Row: visualRow, Col: visualColFromX(lines[visualRow], x)}
	return clampVisualPoint(point, lines), true
}

// HitTest 判断终端行列（1-based）是否落在输入框内。
func (t *TextInput) HitTest(row, col int) bool {
	y := float64(row - 1)
	x := float64(col - 1)
	height := float64(t.Props.Rows)
	width := float64(t.Props.Columns)
	return y >= 0 && y < height && x >= 0 && x < width
}

// HandleMouse 处理落在输入框上的按下、拖拽与松开事件。
func (t *TextInput) HandleMouse(event MouseEvent) bool {
	if !t.Props.Focus || t.Props.Buffer == nil {
		return false
	}
	y := event.Row - 1
	x := event.Col - 1
	if y < 0 || x < 0 {
		return false
	}
	point, ok := t.pointFromLocal(x, y)
	if !ok {
		return false
	}
	switch event.Name {
	case "left-press":
		if t.selection != nil {
			t.updateSelection(nil)
		}
		pressPoint := point
		t.press = &pressPoint
		t.dragging = false
		now := time.Now()
		isDouble := t.lastClick != nil &&
			now.Sub(t.lastClick.at) <= c192DoubleClickMs*time.Millisecond &&
			t.lastClick.point.Row == point.Row &&
			t.lastClick.point.Col == point.Col
		t.lastClick = &c192ClickRecord{at: now, point: point}
		if isDouble && t.Props.AllowMouseSelection {
			lines := t.Props.Buffer.AllVisualLines()
			line := ""
			if point.Row >= 0 && point.Row < len(lines) {
				line = lines[point.Row]
			}
			start, end := wordRangeInLine(line, point.Col)
			if end > start {
				t.updateSelection(&ComposerSelectionRange{
					Anchor: TextPoint{Row: point.Row, Col: start},
					Focus:  TextPoint{Row: point.Row, Col: end},
				})
				return true
			}
		}
		t.Props.Buffer.MoveToVisualPosition(point.Row, point.Col)
		return true
	case "left-drag":
		if t.press == nil {
			return false
		}
		if !t.Props.AllowMouseSelection {
			return true
		}
		if !t.dragging && t.press.Row == point.Row && t.press.Col == point.Col {
			return true
		}
		t.dragging = true
		anchor := *t.press
		t.updateSelection(&ComposerSelectionRange{Anchor: anchor, Focus: point})
		return true
	case "left-release":
		if t.press == nil {
			return false
		}
		dragged := t.dragging
		t.press = nil
		t.dragging = false
		if dragged {
			if os.Getenv("TNT_COPY_ON_SELECT") != "0" {
				t.CopySelection()
			}
			return true
		}
		return true
	}
	return false
}

// HasSelection 报告当前是否存在非空选区。
func (t *TextInput) HasSelection() bool {
	return t.selection != nil && !isCollapsedSelection(t.selection)
}

// HasText 报告缓冲区是否有文本。
func (t *TextInput) HasText() bool {
	return t.Props.Buffer != nil && len(t.Props.Buffer.Text()) > 0
}

// CopySelection 复制当前选区到剪贴板并给出一条状态提示。
func (t *TextInput) CopySelection() {
	if t.Props.Buffer == nil {
		return
	}
	selected := selectedVisualText(t.selection, t.Props.Buffer.AllVisualLines(), t.Props.Buffer.VisualToLogicalMap())
	if selected == "" {
		t.status(c192I18n("selection.copyEmpty", nil))
		t.updateSelection(nil)
		return
	}
	lines := countCopiedLines(selected)
	t.updateSelection(nil)
	outcome, err := CopyTextToClipboard(selected)
	if err != nil {
		t.status(c192I18n("selection.copyFailed", nil))
		return
	}
	for _, channel := range outcome.Channels {
		if channel == "file" && outcome.File != "" {
			t.status(c192I18n("selection.copyFile", map[string]any{"path": outcome.File}))
			return
		}
	}
	if lines == 1 {
		t.status(c192I18n("selection.copiedLine", map[string]any{"count": lines}))
	} else {
		t.status(c192I18n("selection.copiedLines", map[string]any{"count": lines}))
	}
}

// SelectAll 选中整个缓冲区的可视文本。
func (t *TextInput) SelectAll() {
	if !t.Props.AllowMouseSelection || t.Props.Buffer == nil {
		return
	}
	lines := t.Props.Buffer.AllVisualLines()
	if len(lines) == 0 {
		return
	}
	lastRow := len(lines) - 1
	t.updateSelection(&ComposerSelectionRange{
		Anchor: TextPoint{Row: 0, Col: 0},
		Focus:  TextPoint{Row: lastRow, Col: len([]rune(lines[lastRow]))},
	})
}

// PasteClipboard 在光标处粘贴剪贴板文本；有选区时替换选区。
func (t *TextInput) PasteClipboard() {
	clipboard, err := ReadClipboardText()
	if err != nil {
		t.status(c192I18n("selection.pasteFailed", nil))
		return
	}
	if clipboard == "" {
		t.status(c192I18n("selection.pasteEmpty", nil))
		return
	}
	buffer := t.Props.Buffer
	if buffer == nil {
		return
	}
	if t.selection != nil && !isCollapsedSelection(t.selection) {
		anchor, anchorOK := buffer.GetLogicalPositionFromVisual(t.selection.Anchor.Row, t.selection.Anchor.Col)
		focusPos, focusOK := buffer.GetLogicalPositionFromVisual(t.selection.Focus.Row, t.selection.Focus.Col)
		t.updateSelection(nil)
		if anchorOK && focusOK {
			anchorFirst := anchor.Row < focusPos.Row || (anchor.Row == focusPos.Row && anchor.Col <= focusPos.Col)
			start, end := anchor, focusPos
			if !anchorFirst {
				start, end = focusPos, anchor
			}
			buffer.ReplaceRange(start.Row, start.Col, end.Row, end.Col, clipboard)
			return
		}
	}
	cursor := buffer.Cursor()
	buffer.ReplaceRange(cursor.Row, cursor.Col, cursor.Row, cursor.Col, clipboard)
}

// ClearSelection 清除选区。
func (t *TextInput) ClearSelection() {
	t.updateSelection(nil)
}

// SyncTextChange 在文本变化时清除选区（对应 TS 的 previousText effect）。
func (t *TextInput) SyncTextChange() {
	if t.Props.Buffer == nil {
		return
	}
	text := t.Props.Buffer.Text()
	if t.previousText == text {
		return
	}
	t.previousText = text
	if t.selection != nil {
		t.updateSelection(nil)
	}
}

// Render 渲染当前输入框文本行。
func (t *TextInput) Render() []string {
	if t.Props.Buffer == nil {
		return nil
	}
	text := t.Props.Buffer.Text()
	if text == "" && t.Props.Placeholder != "" {
		if t.Props.Focus {
			return []string{" " + t.Props.Placeholder}
		}
		return []string{t.Props.Placeholder}
	}
	lines := t.Props.Buffer.AllVisualLines()
	scrollRow := t.Props.Buffer.VisualScrollRow()
	rows := t.Props.Rows
	out := make([]string, 0, rows)
	for idx := 0; idx < len(lines) && idx < rows; idx++ {
		_ = scrollRow
		out = append(out, lines[scrollRow+idx])
	}
	return out
}

func c192I18n(key string, params map[string]any) string {
	return i18n.T(key, params)
}

func clampInt(value, low, high int) int {
	if value < low {
		return low
	}
	if value > high {
		return high
	}
	return value
}

func c192MinInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func c192MaxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
