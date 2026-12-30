// 对话记录的拖拽与键盘选区：拖动给出两个单元格，中间的文本是 ink 自己的选区
// （由 inkSelection 锚定在文本上，滚动时仍覆盖同一段文字）。
// 鼠标上报按下、拖动、松开；未移动就松开的按下仍是一次点击，所以折叠思考、
// 展开工具面板继续工作，只有移动才把按下变成选区。
//
// 来源：extensions/cli/src/ui/hooks/useTranscriptSelection.ts
package hooks

import (
	"os"
	"sync"
	"time"

	"github.com/linanwanttodo/TNT/internal/cli/ui/selection"
	"github.com/linanwanttodo/TNT/internal/cli/ui/utils"
	cliutils "github.com/linanwanttodo/TNT/internal/cli/utils"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

// TranscriptSelectionOptions 是选区的输入。
type TranscriptSelectionOptions struct {
	IsActive bool
	// Geometry 是组件发布的最新布局。
	Geometry func() *selection.TranscriptGeometry
	// ContentHeight 是对话行数（纵向边界）。
	ContentHeight int
	// ScrollTop 在拖动指针下方的视图移动后重新测量高亮。
	ScrollTop int
	ScrollBy  func(rows int)
	// OnClick 是未变成拖动的一次按下，点击路径仍会收到它。
	OnClick         func(row, column int)
	OnStatusMessage func(message string)
	// Selection 是 Ink 的文本选区（TS 从 AppContext 取）；nil 时不做选区操作。
	Selection *selection.InkSelection
	// CopyText 默认走系统剪贴板；测试可注入。
	CopyText func(text string) (cliutils.CopyOutcome, error)
}

// TranscriptRowRange 是选区覆盖的对话行区间。
type TranscriptRowRange struct {
	Start int
	End   int
}

// TranscriptSelection 是 useTranscriptSelection 的状态对象。
type TranscriptSelection struct {
	mu       sync.Mutex
	options  TranscriptSelectionOptions
	curRange *selectionRange

	press    *cellPoint
	pointer  *cellPoint
	dragging bool
	edge     int // -1 上、0 无、1 下

	timer    *time.Ticker
	stopAuto chan struct{}
}

type selectionRange struct {
	anchor selection.Cell
	focus  selection.Cell
}

type cellPoint struct {
	row int
	col int
}

// 自动滚动：拖动停在视口上方或下方时每个 tick 滚动的行数与间隔。
const (
	autoScrollRows       = 1
	autoScrollIntervalMs = 60
)

func shiftMoveOf(key Key) selection.CellMove {
	if !key.Shift || key.Ctrl || key.Alt || key.Cmd {
		return ""
	}
	switch key.Name {
	case "left":
		return selection.MoveLeft
	case "right":
		return selection.MoveRight
	case "up":
		return selection.MoveUp
	case "down":
		return selection.MoveDown
	case "home":
		return selection.MoveLineStart
	case "end":
		return selection.MoveLineEnd
	default:
		return ""
	}
}

// UseTranscriptSelection 创建选区状态对象。
func UseTranscriptSelection(options TranscriptSelectionOptions) *TranscriptSelection {
	return &TranscriptSelection{options: options}
}

func (s *TranscriptSelection) geometryNow() *selection.TranscriptGeometry {
	if s.options.Geometry == nil {
		return nil
	}
	return s.options.Geometry()
}

func (s *TranscriptSelection) bounds() selection.CellBounds {
	live := s.geometryNow()
	width := 80
	if live != nil {
		if view, ok := selection.ViewportWindow(*live); ok {
			width = view.Width
		}
	}
	rows := s.options.ContentHeight
	if rows < 1 {
		rows = 1
	}
	columns := width
	if columns < 1 {
		columns = 1
	}
	return selection.CellBounds{Rows: float64(rows), Columns: float64(columns)}
}

func (s *TranscriptSelection) apply(anchor, focus selection.Cell) {
	live := s.geometryNow()
	if live == nil || s.options.Selection == nil {
		return
	}
	if !selection.ApplyCellRange(s.options.Selection, *live, anchor, focus) {
		return
	}
	s.mu.Lock()
	s.curRange = &selectionRange{anchor: anchor, focus: focus}
	s.mu.Unlock()
}

// ClearSelection 清除高亮与内部范围。
func (s *TranscriptSelection) ClearSelection() {
	if s.options.Selection != nil {
		selection.ClearInkSelection(s.options.Selection)
	}
	s.mu.Lock()
	s.curRange = nil
	s.mu.Unlock()
}

func (s *TranscriptSelection) status(message string) {
	if s.options.OnStatusMessage != nil {
		s.options.OnStatusMessage(message)
	}
}

// CopySelection 把选中文本复制到剪贴板；keepSelection 为 true 时保留高亮。
func (s *TranscriptSelection) CopySelection(keepSelection ...bool) {
	keep := len(keepSelection) > 0 && keepSelection[0]
	if s.options.Selection == nil || !selection.HasInkSelection(s.options.Selection) {
		return
	}
	text := selection.NormalizeCopiedText(selection.SelectedText(s.options.Selection))
	if text == "" {
		s.status(i18n.T("selection.copyEmpty", nil))
		if !keep {
			s.ClearSelection()
		}
		return
	}
	lines := selection.CountCopiedLines(text)
	if !keep {
		s.ClearSelection()
	}
	copier := s.options.CopyText
	if copier == nil {
		copier = func(value string) (cliutils.CopyOutcome, error) {
			return cliutils.CopyText(value, cliutils.CopyOptions{})
		}
	}
	outcome, err := copier(text)
	if err != nil {
		s.status(i18n.T("selection.copyFailed", nil))
		return
	}
	for _, channel := range outcome.Channels {
		if channel == cliutils.CopyChannelFile && outcome.File != "" {
			s.status(i18n.T("selection.copyFile", map[string]any{"path": outcome.File}))
			return
		}
	}
	if lines == 1 {
		s.status(i18n.T("selection.copiedLine", map[string]any{"count": lines}))
	} else {
		s.status(i18n.T("selection.copiedLines", map[string]any{"count": lines}))
	}
}

func (s *TranscriptSelection) stopAutoScroll() {
	s.mu.Lock()
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	if s.stopAuto != nil {
		close(s.stopAuto)
		s.stopAuto = nil
	}
	s.edge = 0
	s.mu.Unlock()
}

func (s *TranscriptSelection) finishDrag() {
	s.mu.Lock()
	s.dragging = false
	s.mu.Unlock()
	s.stopAutoScroll()
	if os.Getenv("TNT_COPY_ON_SELECT") != "0" {
		s.CopySelection(true)
	}
}

func (s *TranscriptSelection) updateFocus() {
	s.mu.Lock()
	pointer := s.pointer
	current := s.curRange
	dragging := s.dragging
	s.mu.Unlock()
	if pointer == nil || current == nil || !dragging {
		return
	}
	live := s.geometryNow()
	if live == nil {
		return
	}
	focus, ok := selection.ClampedCell(*live, pointer.row, pointer.col)
	if !ok {
		return
	}
	if current.focus.Row == focus.Row && current.focus.Col == focus.Col {
		return
	}
	s.apply(current.anchor, focus)
}

func (s *TranscriptSelection) updateEdge() {
	s.mu.Lock()
	pointer := s.pointer
	s.mu.Unlock()
	live := s.geometryNow()
	if pointer == nil || live == nil {
		return
	}
	view, ok := selection.ViewportWindow(*live)
	if !ok {
		return
	}
	edge := 0
	if pointer.row < view.Top {
		edge = -1
	} else if pointer.row >= view.Bottom {
		edge = 1
	}
	s.mu.Lock()
	if edge == s.edge {
		s.mu.Unlock()
		return
	}
	s.edge = edge
	if edge == 0 {
		s.mu.Unlock()
		s.stopAutoScroll()
		return
	}
	if s.timer != nil {
		s.mu.Unlock()
		return
	}
	ticker := time.NewTicker(autoScrollIntervalMs * time.Millisecond)
	stop := make(chan struct{})
	s.timer = ticker
	s.stopAuto = stop
	s.mu.Unlock()

	go func() {
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				s.mu.Lock()
				active := s.dragging && s.edge != 0
				edgeNow := s.edge
				s.mu.Unlock()
				if !active {
					return
				}
				if s.options.ScrollBy != nil {
					s.options.ScrollBy(edgeNow * autoScrollRows)
				}
			}
		}
	}()
}

// NotifyScrollTop 在视图滚动后重新测量拖动端点（TS 的 [scrollTop] useEffect）。
func (s *TranscriptSelection) NotifyScrollTop(scrollTop int) {
	s.mu.Lock()
	s.options.ScrollTop = scrollTop
	dragging := s.dragging
	edge := s.edge
	s.mu.Unlock()
	if dragging && edge != 0 {
		s.updateFocus()
	}
}

func (s *TranscriptSelection) startDrag(press cellPoint) bool {
	live := s.geometryNow()
	if live == nil {
		return false
	}
	anchor, ok := selection.ClampedCell(*live, press.row, press.col)
	if !ok {
		return false
	}
	s.mu.Lock()
	s.dragging = true
	s.mu.Unlock()
	s.apply(anchor, anchor)
	return true
}

// HandleMouse 处理左键按下、拖动、松开；属于拖动时返回 true。
func (s *TranscriptSelection) HandleMouse(event utils.MouseEvent) bool {
	position := cellPoint{row: event.Row - 1, col: event.Col - 1}

	switch event.Name {
	case utils.MouseLeftPress:
		// 按下取消上一个高亮：点击不得留下选区，拖动开始一个新范围。
		s.ClearSelection()
		s.mu.Lock()
		s.press = &position
		s.pointer = &position
		s.mu.Unlock()
		return true

	case utils.MouseLeftDrag:
		s.mu.Lock()
		press := s.press
		dragging := s.dragging
		s.mu.Unlock()
		if press == nil {
			return false
		}
		s.mu.Lock()
		s.pointer = &position
		s.mu.Unlock()
		if !dragging {
			// 离开按下的单元格就是拖动：终端会对静止点击上报按下处的移动。
			if !selection.MovedBeyondClickThreshold(
				selection.Cell{Row: float64(press.row), Col: float64(press.col)},
				selection.Cell{Row: float64(position.row), Col: float64(position.col)},
			) {
				return true
			}
			if !s.startDrag(*press) {
				return true
			}
		}
		s.updateEdge()
		s.updateFocus()
		return true

	case utils.MouseLeftRelease:
		s.mu.Lock()
		press := s.press
		s.press = nil
		s.pointer = nil
		dragged := s.dragging
		s.mu.Unlock()
		if press == nil {
			return false
		}
		if dragged {
			s.updateFocus()
			s.finishDrag()
			return true
		}
		s.stopAutoScroll()
		// 点击坐标保持 1 起始，与 click regions 的约定一致。
		if s.options.OnClick != nil {
			s.options.OnClick(press.row+1, press.col+1)
		}
		return true
	}
	return false
}

func (s *TranscriptSelection) extend(move selection.CellMove) {
	s.mu.Lock()
	current := s.curRange
	s.mu.Unlock()
	if current == nil {
		return
	}
	s.apply(current.anchor, selection.MoveCell(current.focus, move, s.bounds()))
}

// SelectAll 选中整个对话记录。
func (s *TranscriptSelection) SelectAll() {
	limits := s.bounds()
	s.apply(
		selection.Cell{Row: 0, Col: 0},
		selection.Cell{Row: limits.Rows - 1, Col: limits.Columns - 1},
	)
}

// HandleKeypress 处理选区按键；按键属于选区时返回 true。
func (s *TranscriptSelection) HandleKeypress(key Key) bool {
	if s.options.Selection == nil {
		return false
	}
	selected := selection.HasInkSelection(s.options.Selection)

	if key.Name == "escape" && selected {
		s.ClearSelection()
		return true
	}
	// 打字属于 composer：第一个字符就丢掉高亮并接过按键，
	// 让 Shift+方向重新成为光标移动而不是扩大遗留选区。
	if key.Insertable {
		if selected {
			s.ClearSelection()
		}
		return false
	}
	if key.Ctrl && key.Shift && !key.Alt && key.Name == "c" {
		if selected {
			s.CopySelection()
		}
		return selected
	}
	if key.Ctrl && key.Shift && !key.Alt && key.Name == "a" {
		s.SelectAll()
		return true
	}

	move := shiftMoveOf(key)
	if move == "" {
		return false
	}
	// 只有已有选区时 Shift+方向才轮到选区：无高亮时它们是 composer 光标
	// 与视口滚动键，读者没要求选任何东西的按键不能启动选区。
	if !selected {
		return false
	}
	s.extend(move)
	return true
}

// SetActive 对应 useEffect [isActive]：失活时停止拖动与自动滚动。
func (s *TranscriptSelection) SetActive(isActive bool) {
	s.mu.Lock()
	s.options.IsActive = isActive
	if !isActive {
		s.dragging = false
		s.press = nil
		s.pointer = nil
	}
	s.mu.Unlock()
	if !isActive {
		s.stopAutoScroll()
	}
}

// Rows 返回选区覆盖的对话行，供 transcript 保持挂载；无选区时返回 nil。
func (s *TranscriptSelection) Rows() *TranscriptRowRange {
	s.mu.Lock()
	current := s.curRange
	s.mu.Unlock()
	if current == nil || selection.IsCollapsed(current.anchor, current.focus) {
		return nil
	}
	start, end := selection.SpanRows(current.anchor, current.focus)
	return &TranscriptRowRange{Start: int(start), End: int(end)}
}

// HasSelection 报告当前是否有高亮范围。
func (s *TranscriptSelection) HasSelection() bool {
	return s.Rows() != nil
}
