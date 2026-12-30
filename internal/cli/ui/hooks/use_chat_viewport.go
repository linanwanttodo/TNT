// 转录区滚动状态与右键菜单：偏移量以终端行为单位（不是消息），
// 布局报告真实内容高度、视口夹取偏移，视口在底部时继续跟随新行。
// 单条回答可能高于屏幕，所以整消息步进不可能正确。
//
// 来源：extensions/cli/src/ui/hooks/useChatViewport.ts
package hooks

import (
	"math"
	"os"
	"runtime"
	"sync"
	"time"

	"github.com/linanwanttodo/TNT/internal/cli/ui/selection"
	"github.com/linanwanttodo/TNT/internal/cli/ui/utils"
)

// ScrollMetrics 是布局上报的内容与视口高度。
type ScrollMetrics struct {
	ContentHeight  int
	ViewportHeight int
}

// ViewportState 是转录的滚动状态。
type ViewportState struct {
	ContentHeight  int
	ViewportHeight int
	// ScrollTop 是窗口上方隐藏的行数；跟随尾部时忽略。
	ScrollTop int
	Following bool
}

// ContextMenuState 是打开中的右键菜单。
type ContextMenuState struct {
	Row           int
	Col           int
	Items         []selection.ContextMenuItem
	SelectedIndex int
}

type openContextMenu struct {
	row           int
	col           int
	target        selection.ContextMenuTarget
	selectedIndex int
}

// ViewportKey 是视口关心的按键字段（对应 TS useKeypress 的 Key）。
type ViewportKey struct {
	Name       string
	Ctrl       bool
	Shift      bool
	Insertable bool
}

// ViewportSelection 是转录选区的 Go 适配接口（对应 useTranscriptSelection）。
type ViewportSelection struct {
	HasSelection   bool
	CopySelection  func()
	SelectAll      func()
	ClearSelection func()
	HandleKeypress func(key ViewportKey) bool
	HandleMouse    func(event utils.MouseEvent)
}

// ChatViewportOptions 是视口参数。
type ChatViewportOptions struct {
	// IsActive 表示当前聊天屏拥有滚轮与滚动键。
	IsActive bool
	// OnStatusMessage 是复制后的单行状态反馈。
	OnStatusMessage func(message string)
}

// ChatViewport 是视口状态模型的 Go 形式（React hook 的返回对象）。
type ChatViewport struct {
	mu sync.Mutex

	state        ViewportState
	mouseCapture bool
	contextMenu  *openContextMenu
	focusRev     int

	wheelRef   *utils.WheelScrollAccelerator
	wheelBatch *utils.WheelFrameBatch

	Selection ViewportSelection
	Options   ChatViewportOptions
}

func initialState() ViewportState {
	return ViewportState{Following: true}
}

func maxScrollTopOf(state ViewportState) int {
	return max(0, state.ContentHeight-state.ViewportHeight)
}

// NewChatViewport 创建聊天视口模型。
func NewChatViewport(options ChatViewportOptions) *ChatViewport {
	viewport := &ChatViewport{
		state:        initialState(),
		mouseCapture: os.Getenv("TNT_ENABLE_MOUSE") != "0",
		wheelRef:     utils.NewWheelScrollAccelerator(utils.WheelScrollAuto()),
		Options:      options,
	}
	viewport.wheelBatch = utils.NewWheelFrameBatch(viewport.ScrollBy)
	viewport.Selection = ViewportSelection{}
	return viewport
}

// Close 释放帧批处理定时器。
func (v *ChatViewport) Close() {
	v.mu.Lock()
	batch := v.wheelBatch
	v.mu.Unlock()
	if batch != nil {
		batch.Dispose()
	}
}

// State 返回当前状态快照。
func (v *ChatViewport) State() ViewportState {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.state
}

// MouseCapture 返回终端是否在向应用上报鼠标事件。
func (v *ChatViewport) MouseCapture() bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.mouseCapture
}

// VisibleScrollTop 返回已夹取的可见偏移。
func (v *ChatViewport) VisibleScrollTop() int {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.state.Following {
		return maxScrollTopOf(v.state)
	}
	return min(v.state.ScrollTop, maxScrollTopOf(v.state))
}

// MaxScrollTop 返回最大可滚动偏移。
func (v *ChatViewport) MaxScrollTop() int {
	v.mu.Lock()
	defer v.mu.Unlock()
	return maxScrollTopOf(v.state)
}

// OnMetrics 接收布局上报的内容与视口高度。
func (v *ChatViewport) OnMetrics(metrics ScrollMetrics) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.state.ContentHeight == metrics.ContentHeight && v.state.ViewportHeight == metrics.ViewportHeight {
		return
	}
	v.state.ContentHeight = metrics.ContentHeight
	v.state.ViewportHeight = metrics.ViewportHeight
}

// ScrollTo 滚动到指定行（夹取到内容范围内）。
func (v *ChatViewport) ScrollTo(row int) {
	if math.IsNaN(float64(row)) || math.IsInf(float64(row), 0) {
		return
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	maxScrollTop := maxScrollTopOf(v.state)
	next := int(math.Round(math.Max(0, math.Min(float64(maxScrollTop), float64(row)))))
	following := next >= maxScrollTop
	if v.state.ScrollTop == next && v.state.Following == following {
		return
	}
	v.state.ScrollTop = next
	v.state.Following = following
}

// ScrollBy 相对滚动若干行；跟随尾部时从内容末尾起算。
func (v *ChatViewport) ScrollBy(rows int) {
	if rows == 0 {
		return
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	maxScrollTop := maxScrollTopOf(v.state)
	start := v.state.ScrollTop
	if v.state.Following {
		start = maxScrollTop
	} else {
		start = min(start, maxScrollTop)
	}
	next := int(math.Round(math.Max(0, math.Min(float64(maxScrollTop), float64(start+rows)))))
	following := next >= maxScrollTop
	if v.state.ScrollTop == next && v.state.Following == following {
		return
	}
	v.state.ScrollTop = next
	v.state.Following = following
}

// OnContentShift 补偿窗口上方估算高度被实测高度替换，避免屏上行跳动。
// 跟随尾部时不使用（那里的偏移由新内容高度推导）。
func (v *ChatViewport) OnContentShift(rows int) {
	if rows == 0 {
		return
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.state.Following {
		return
	}
	maxScrollTop := maxScrollTopOf(v.state)
	next := int(math.Round(math.Max(0, math.Min(float64(maxScrollTop), float64(v.state.ScrollTop+rows)))))
	if next == v.state.ScrollTop {
		return
	}
	v.state.ScrollTop = next
}

// JumpToBottom 跳到实时尾部并恢复跟随。
func (v *ChatViewport) JumpToBottom() {
	v.mu.Lock()
	defer v.mu.Unlock()
	maxScrollTop := maxScrollTopOf(v.state)
	if v.state.Following && v.state.ScrollTop == maxScrollTop {
		return
	}
	v.state.ScrollTop = maxScrollTop
	v.state.Following = true
}

// ContextMenu 返回打开中的右键菜单（没有时为 nil）。
func (v *ChatViewport) ContextMenu() *ContextMenuState {
	v.mu.Lock()
	menu := v.contextMenu
	v.mu.Unlock()
	if menu == nil {
		return nil
	}
	items := v.itemsForMenu(*menu)
	return &ContextMenuState{
		Row:           menu.row,
		Col:           menu.col,
		Items:         items,
		SelectedIndex: menu.selectedIndex,
	}
}

func (v *ChatViewport) itemsForMenu(menu openContextMenu) []selection.ContextMenuItem {
	composer := selection.GetComposerSelectionChannel()
	v.mu.Lock()
	contentHeight := v.state.ContentHeight
	v.mu.Unlock()
	hasSelection := v.Selection.HasSelection
	targetHasText := contentHeight > 0
	if menu.target == selection.ContextMenuTargetComposer {
		hasSelection = composer != nil && composer.HasSelection()
		targetHasText = composer != nil && composer.HasText()
	}
	return selection.ContextMenuItems(selection.ContextMenuAvailability{
		HasSelection:  hasSelection,
		TargetHasText: targetHasText,
	})
}

func (v *ChatViewport) closeContextMenu() {
	v.mu.Lock()
	v.contextMenu = nil
	v.mu.Unlock()
}

func (v *ChatViewport) openContextMenu(target selection.ContextMenuTarget, row, col int) {
	menu := openContextMenu{row: row, col: col, target: target, selectedIndex: 0}
	items := v.itemsForMenu(menu)
	menu.selectedIndex = selection.FirstEnabledIndex(items)
	v.mu.Lock()
	v.contextMenu = &menu
	v.mu.Unlock()
}

// RunContextMenuAction 执行右键菜单动作并关闭菜单。
func (v *ChatViewport) RunContextMenuAction(action selection.ContextMenuAction) {
	v.mu.Lock()
	menu := v.contextMenu
	v.mu.Unlock()
	if menu == nil {
		return
	}
	composer := selection.GetComposerSelectionChannel()
	selection.PerformContextMenuAction(action, menu.target, selection.ContextMenuActionHandlers{
		Copy: func(target selection.ContextMenuTarget) {
			if target == selection.ContextMenuTargetComposer {
				if composer != nil {
					composer.CopySelection()
				}
			} else if v.Selection.CopySelection != nil {
				v.Selection.CopySelection()
			}
		},
		Paste: func() {
			if composer != nil {
				composer.PasteClipboard()
			}
		},
		SelectAll: func(target selection.ContextMenuTarget) {
			if target == selection.ContextMenuTargetComposer {
				if composer != nil {
					composer.SelectAll()
				}
			} else if v.Selection.SelectAll != nil {
				v.Selection.SelectAll()
			}
		},
	})
	v.closeContextMenu()
}

// HandleKeypress 处理视口按键；返回 (handled, keepValue)，keepValue 对应 TS 的 undefined 语义。
func (v *ChatViewport) HandleKeypress(key ViewportKey) (bool, bool) {
	v.mu.Lock()
	openMenu := v.contextMenu
	page := max(1, v.state.ViewportHeight-1)
	v.mu.Unlock()

	if openMenu != nil {
		if key.Name == "escape" {
			v.closeContextMenu()
			return true, true
		}
		if key.Name == "up" || key.Name == "down" {
			items := v.itemsForMenu(*openMenu)
			delta := -1
			if key.Name == "down" {
				delta = 1
			}
			next := *openMenu
			next.selectedIndex = selection.MoveMenuIndex(openMenu.selectedIndex, delta, items)
			v.mu.Lock()
			v.contextMenu = &next
			v.mu.Unlock()
			return true, true
		}
		if key.Name == "enter" {
			items := v.itemsForMenu(*openMenu)
			if openMenu.selectedIndex >= 0 && openMenu.selectedIndex < len(items) {
				item := items[openMenu.selectedIndex]
				if item.Enabled {
					v.RunContextMenuAction(item.ID)
					return true, true
				}
			}
		}
		v.closeContextMenu()
		return false, false
	}

	composer := selection.GetComposerSelectionChannel()
	if composer != nil && composer.HasSelection() {
		if key.Name == "escape" {
			composer.ClearSelection()
			return true, true
		}
		if key.Ctrl && key.Shift && key.Name == "c" {
			composer.CopySelection()
			return true, true
		}
		if key.Ctrl && key.Shift && key.Name == "a" {
			composer.SelectAll()
			return true, true
		}
		if key.Insertable {
			composer.ClearSelection()
		}
	}

	if v.Selection.HandleKeypress != nil && v.Selection.HandleKeypress(key) {
		return true, true
	}
	if key.Ctrl && key.Name == "t" {
		v.mu.Lock()
		v.mouseCapture = !v.mouseCapture
		v.mu.Unlock()
		return true, true
	}
	if key.Name == "pageup" {
		v.ScrollBy(-page)
		return true, true
	}
	if key.Name == "pagedown" {
		v.ScrollBy(page)
		return true, true
	}
	if key.Name == "end" && (key.Ctrl || key.Shift) {
		v.JumpToBottom()
		return true, true
	}
	if key.Name == "home" && (key.Ctrl || key.Shift) {
		v.ScrollTo(0)
		return true, true
	}
	return false, false
}

func (v *ChatViewport) handleRightClick(event utils.MouseEvent) {
	composer := selection.GetComposerSelectionChannel()
	onComposer := composer != nil && composer.HitTest(event.Row, event.Col)
	if selection.ContextMenuEnabled(nil) {
		target := selection.ContextMenuTargetTranscript
		if onComposer {
			target = selection.ContextMenuTargetComposer
		}
		v.openContextMenu(target, event.Row, event.Col)
		return
	}
	if onComposer && composer != nil && composer.HasSelection() {
		composer.CopySelection()
	} else if !onComposer && v.Selection.HasSelection && v.Selection.CopySelection != nil {
		v.Selection.CopySelection()
	} else if composer != nil {
		composer.PasteClipboard()
	}
}

// HandleMouseEvent 处理鼠标与焦点事件。
func (v *ChatViewport) HandleMouseEvent(event utils.MouseEvent) {
	if event.Name == utils.MouseFocusIn || event.Name == utils.MouseFocusOut {
		selection.SetTerminalFocused(event.Name == utils.MouseFocusIn)
		v.mu.Lock()
		v.focusRev++
		v.mu.Unlock()
		return
	}
	if event.Name == utils.MouseScrollUp {
		rows := v.wheelRef.Next(-1, float64(time.Now().UnixMilli()))
		v.wheelBatch.Add(-rows)
		return
	}
	if event.Name == utils.MouseScrollDown {
		rows := v.wheelRef.Next(1, float64(time.Now().UnixMilli()))
		v.wheelBatch.Add(rows)
		return
	}
	v.mu.Lock()
	menuOpen := v.contextMenu != nil
	v.mu.Unlock()
	if menuOpen {
		if event.Name == utils.MouseLeftRelease {
			utils.DispatchClick(event.Row, event.Col)
			v.closeContextMenu()
		} else if event.Name == utils.MouseRightPress {
			v.closeContextMenu()
		}
		return
	}
	if event.Name == utils.MouseRightPress {
		v.handleRightClick(event)
		return
	}
	composer := selection.GetComposerSelectionChannel()
	if runtimeIsDarwin() && event.Name == utils.MouseLeftPress && event.Ctrl {
		v.handleRightClick(event)
		return
	}
	if event.Name == utils.MouseLeftPress {
		// 任何位置的按下都开启新手势：两个表面的旧高亮都先取消。
		if v.Selection.ClearSelection != nil {
			v.Selection.ClearSelection()
		}
		if composer != nil {
			composer.ClearSelection()
		}
	}
	if composer != nil && composer.HandleMouse(event) {
		return
	}
	if event.Name == utils.MouseLeftPress || event.Name == utils.MouseLeftDrag || event.Name == utils.MouseLeftRelease {
		if v.Selection.HandleMouse != nil {
			v.Selection.HandleMouse(event)
		}
	}
}

func runtimeIsDarwin() bool {
	return runtime.GOOS == "darwin"
}
