// 对话记录选区测试：拖选、点击、清空、复制、自动滚动、键盘扩展与整篇全选。
// TS 版用 ink-testing-library 渲染真实布局；Go 版按同样的布局盒构造 transcript 几何
// （4 行视口、20 行内容、内容随 scrollTop 平移、每行左侧 1 格留白）。
//
// 来源：extensions/cli/src/ui/hooks/useTranscriptSelection.test.tsx
package hooks

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/cli/ui/selection"
	"github.com/linanwanttodo/TNT/internal/cli/ui/utils"
	cliutils "github.com/linanwanttodo/TNT/internal/cli/utils"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

const (
	trSelRows     = 20
	trSelViewport = 4
)

type transcriptHarness struct {
	mu          sync.Mutex
	scrollTop   int
	status      []string
	clicks      [][2]int
	scrolls     []int
	copies      []string
	selection   *selection.InkSelection
	state       *TranscriptSelection
	geometryBox selection.TranscriptGeometry
}

func (h *transcriptHarness) rebuildGeometryLocked() {
	content := &selection.DOMElement{X: 0, Y: -h.scrollTop, Width: 30, Height: trSelRows}
	for i := 0; i < trSelRows; i++ {
		text := fmt.Sprintf("row %d alpha beta", i)
		content.Children = append(content.Children, &selection.DOMElement{
			X:      1,
			Y:      i,
			Width:  len([]rune(text)),
			Height: 1,
			Text:   text,
			Order:  i,
		})
	}
	viewport := &selection.DOMElement{X: 0, Y: 0, Width: 30, Height: trSelViewport}
	h.geometryBox = selection.TranscriptGeometry{Content: content, Viewport: viewport}
}

func (h *transcriptHarness) geometry() *selection.TranscriptGeometry {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.rebuildGeometryLocked()
	copied := h.geometryBox
	return &copied
}

func (h *transcriptHarness) scrollBy(rows int) {
	h.mu.Lock()
	h.scrolls = append(h.scrolls, rows)
	h.scrollTop += rows
	if h.scrollTop < 0 {
		h.scrollTop = 0
	}
	if maxTop := trSelRows - trSelViewport; h.scrollTop > maxTop {
		h.scrollTop = maxTop
	}
	scrollTop := h.scrollTop
	state := h.state
	h.mu.Unlock()
	if state != nil {
		state.NotifyScrollTop(scrollTop)
	}
}

func (h *transcriptHarness) statusMessage(message string) {
	h.mu.Lock()
	h.status = append(h.status, message)
	h.mu.Unlock()
}

func (h *transcriptHarness) click(row, column int) {
	h.mu.Lock()
	h.clicks = append(h.clicks, [2]int{row, column})
	h.mu.Unlock()
}

func (h *transcriptHarness) copyText(text string) (cliutils.CopyOutcome, error) {
	h.mu.Lock()
	h.copies = append(h.copies, text)
	h.mu.Unlock()
	return cliutils.CopyOutcome{Channels: []cliutils.CopyChannel{cliutils.CopyChannelOSC52}}, nil
}

func mountTranscriptSelection(t *testing.T, initialScroll int) *transcriptHarness {
	t.Helper()
	prevLocale := i18n.GetLocale()
	i18n.SetLocale(i18n.LocaleEn)
	t.Cleanup(func() { i18n.SetLocale(prevLocale) })
	h := &transcriptHarness{
		scrollTop: initialScroll,
		selection: &selection.InkSelection{},
	}
	h.rebuildGeometryLocked()
	state := UseTranscriptSelection(TranscriptSelectionOptions{
		IsActive:        true,
		Geometry:        h.geometry,
		ContentHeight:   trSelRows,
		ScrollTop:       initialScroll,
		ScrollBy:        h.scrollBy,
		OnClick:         h.click,
		OnStatusMessage: h.statusMessage,
		Selection:       h.selection,
		CopyText:        h.copyText,
	})
	h.state = state
	t.Cleanup(func() {
		state.SetActive(false)
	})
	return h
}

func selectionMouse(name utils.MouseEventName, row, col int) utils.MouseEvent {
	return utils.MouseEvent{Name: name, Row: row, Col: col}
}

func selectionKey(name string, overrides map[string]any) Key {
	k := Key{Name: name}
	for field, value := range overrides {
		switch field {
		case "shift":
			k.Shift = value.(bool)
		case "ctrl":
			k.Ctrl = value.(bool)
		case "alt":
			k.Alt = value.(bool)
		case "cmd":
			k.Cmd = value.(bool)
		case "insertable":
			k.Insertable = value.(bool)
		case "sequence":
			k.Sequence = value.(string)
		}
	}
	return k
}

func (h *transcriptHarness) statusCopy() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]string(nil), h.status...)
}

func (h *transcriptHarness) copiesCopy() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]string(nil), h.copies...)
}

func (h *transcriptHarness) clicksCopy() [][2]int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([][2]int(nil), h.clicks...)
}

func (h *transcriptHarness) scrollsCopy() []int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]int(nil), h.scrolls...)
}

func (h *transcriptHarness) resetCopies() {
	h.mu.Lock()
	h.copies = nil
	h.mu.Unlock()
}

func (h *transcriptHarness) currentScrollTop() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.scrollTop
}

func TestTranscriptSelectionSelectsRowsAcrossDrag(t *testing.T) {
	h := mountTranscriptSelection(t, 0)
	h.state.HandleMouse(selectionMouse(utils.MouseLeftPress, 1, 2))
	h.state.HandleMouse(selectionMouse(utils.MouseLeftDrag, 2, 4))
	h.state.HandleMouse(selectionMouse(utils.MouseLeftDrag, 3, 8))
	h.state.HandleMouse(selectionMouse(utils.MouseLeftRelease, 3, 8))

	if !strings.Contains(h.selection.String(), "row 1 alpha") {
		t.Fatalf("selection = %q", h.selection.String())
	}
	rows := h.state.Rows()
	if rows == nil || rows.Start != 0 || rows.End != 2 {
		t.Fatalf("rows = %+v, want {0 2}", rows)
	}
	copies := h.copiesCopy()
	if len(copies) != 1 {
		t.Fatalf("copies = %v, want 1", copies)
	}
	if copies[0] != "row 0 alpha beta\nrow 1 alpha beta\nrow 2" {
		t.Fatalf("copied = %q", copies[0])
	}
	status := h.statusCopy()
	if len(status) != 1 || status[0] != "copied 3 lines" {
		t.Fatalf("status = %v", status)
	}
	if len(h.clicksCopy()) != 0 {
		t.Fatalf("clicks = %v, want none", h.clicksCopy())
	}
}

func TestTranscriptSelectionKeepsPressAsClick(t *testing.T) {
	h := mountTranscriptSelection(t, 0)
	h.state.HandleMouse(selectionMouse(utils.MouseLeftPress, 2, 3))
	h.state.HandleMouse(selectionMouse(utils.MouseLeftRelease, 2, 3))

	clicks := h.clicksCopy()
	if len(clicks) != 1 || clicks[0] != [2]int{2, 3} {
		t.Fatalf("clicks = %v, want [[2 3]]", clicks)
	}
	if len(h.copiesCopy()) != 0 {
		t.Fatalf("copies = %v, want none", h.copiesCopy())
	}
	if h.state.Rows() != nil {
		t.Fatalf("rows = %+v, want nil", h.state.Rows())
	}
}

func TestTranscriptSelectionClearsHighlightOnPlainClick(t *testing.T) {
	h := mountTranscriptSelection(t, 0)
	h.state.HandleMouse(selectionMouse(utils.MouseLeftPress, 1, 2))
	h.state.HandleMouse(selectionMouse(utils.MouseLeftDrag, 2, 4))
	h.state.HandleMouse(selectionMouse(utils.MouseLeftRelease, 2, 4))
	if h.state.Rows() == nil {
		t.Fatal("expected a range after drag")
	}

	h.state.HandleMouse(selectionMouse(utils.MouseLeftPress, 3, 3))
	if h.state.Rows() != nil {
		t.Fatalf("rows = %+v, want nil", h.state.Rows())
	}
	if h.selection.String() != "" {
		t.Fatalf("selection = %q, want empty", h.selection.String())
	}

	h.state.HandleMouse(selectionMouse(utils.MouseLeftRelease, 3, 3))
	clicks := h.clicksCopy()
	if len(clicks) != 1 || clicks[0] != [2]int{3, 3} {
		t.Fatalf("clicks = %v, want [[3 3]]", clicks)
	}
}

func TestTranscriptSelectionClearsAfterExplicitCopy(t *testing.T) {
	h := mountTranscriptSelection(t, 0)
	h.state.HandleMouse(selectionMouse(utils.MouseLeftPress, 1, 2))
	h.state.HandleMouse(selectionMouse(utils.MouseLeftDrag, 2, 4))
	h.state.HandleMouse(selectionMouse(utils.MouseLeftRelease, 2, 4))
	h.resetCopies()

	if !h.state.HandleKeypress(selectionKey("c", map[string]any{"ctrl": true, "shift": true})) {
		t.Fatal("Ctrl+Shift+C should be handled")
	}
	if len(h.copiesCopy()) != 1 {
		t.Fatalf("copies = %v, want 1", h.copiesCopy())
	}
	if h.state.Rows() != nil {
		t.Fatalf("rows = %+v, want nil", h.state.Rows())
	}
}

func TestTranscriptSelectionLeavesClipboardWhenCopyOnSelectOff(t *testing.T) {
	t.Setenv("TNT_COPY_ON_SELECT", "0")
	h := mountTranscriptSelection(t, 0)
	h.state.HandleMouse(selectionMouse(utils.MouseLeftPress, 1, 2))
	h.state.HandleMouse(selectionMouse(utils.MouseLeftDrag, 2, 4))
	h.state.HandleMouse(selectionMouse(utils.MouseLeftRelease, 2, 4))

	if len(h.copiesCopy()) != 0 {
		t.Fatalf("copies = %v, want none", h.copiesCopy())
	}
	if h.state.Rows() == nil {
		t.Fatal("selection should stay highlighted")
	}
}

func TestTranscriptSelectionAutoScrollsPastViewport(t *testing.T) {
	h := mountTranscriptSelection(t, 0)
	h.state.HandleMouse(selectionMouse(utils.MouseLeftPress, 1, 2))
	h.state.HandleMouse(selectionMouse(utils.MouseLeftDrag, 2, 4))
	// 在四行视口下方：视图必须跟随指针。
	h.state.HandleMouse(selectionMouse(utils.MouseLeftDrag, 9, 4))
	// 自动滚动由定时器驱动，轮询等到出现第一次滚动。
	deadline := time.Now().Add(2 * time.Second)
	for len(h.scrollsCopy()) == 0 && time.Now().Before(deadline) {
		time.Sleep(2 * time.Millisecond)
	}

	scrolls := h.scrollsCopy()
	if len(scrolls) == 0 {
		t.Fatal("expected auto scroll")
	}
	if scrolls[0] != 1 {
		t.Fatalf("first scroll = %d, want 1", scrolls[0])
	}
	if h.currentScrollTop() <= 0 {
		t.Fatalf("scrollTop = %d, want > 0", h.currentScrollTop())
	}

	h.state.HandleMouse(selectionMouse(utils.MouseLeftRelease, 9, 4))
	scrolled := len(h.scrollsCopy())
	time.Sleep(160 * time.Millisecond)
	if got := len(h.scrollsCopy()); got != scrolled {
		t.Fatalf("scrolled %d more times after release", got-scrolled)
	}
}

func TestTranscriptSelectionExtendsFromKeyboardAndClearsWithEscape(t *testing.T) {
	h := mountTranscriptSelection(t, 0)
	if h.state.HandleKeypress(selectionKey("up", map[string]any{"shift": true})) {
		t.Fatal("Shift+Up without a range should not be handled")
	}
	h.state.HandleMouse(selectionMouse(utils.MouseLeftPress, 2, 2))
	h.state.HandleMouse(selectionMouse(utils.MouseLeftDrag, 2, 6))
	h.state.HandleMouse(selectionMouse(utils.MouseLeftRelease, 2, 6))
	rows := h.state.Rows()
	if rows == nil || rows.Start != 1 || rows.End != 1 {
		t.Fatalf("rows = %+v, want {1 1}", rows)
	}

	if !h.state.HandleKeypress(selectionKey("up", map[string]any{"shift": true})) {
		t.Fatal("Shift+Up with a range should be handled")
	}
	if h.selection.String() == "" {
		t.Fatal("selection should extend from keyboard")
	}
	rows = h.state.Rows()
	if rows == nil || rows.Start != 0 || rows.End != 1 {
		t.Fatalf("rows after extend = %+v, want {0 1}", rows)
	}

	if !h.state.HandleKeypress(selectionKey("escape", nil)) {
		t.Fatal("Escape should clear the selection")
	}
	if h.state.Rows() != nil || h.selection.String() != "" {
		t.Fatal("selection should be cleared")
	}
	if h.state.HandleKeypress(selectionKey("escape", nil)) {
		t.Fatal("Escape without a selection belongs to the rest of the app")
	}
}

func TestTranscriptSelectionLeavesShiftArrowsAloneWithoutRange(t *testing.T) {
	h := mountTranscriptSelection(t, 0)
	if h.state.HandleKeypress(selectionKey("end", map[string]any{"shift": true})) {
		t.Fatal("Shift+End without a range should not be handled")
	}
	if h.state.HandleKeypress(selectionKey("home", map[string]any{"shift": true})) {
		t.Fatal("Shift+Home without a range should not be handled")
	}
}

func TestTranscriptSelectionGivesKeyboardBackOnTyping(t *testing.T) {
	h := mountTranscriptSelection(t, 0)
	h.state.HandleMouse(selectionMouse(utils.MouseLeftPress, 1, 2))
	h.state.HandleMouse(selectionMouse(utils.MouseLeftDrag, 3, 6))
	h.state.HandleMouse(selectionMouse(utils.MouseLeftRelease, 3, 6))
	if h.state.Rows() == nil {
		t.Fatal("expected a range")
	}
	typed := selectionKey("a", map[string]any{"insertable": true, "sequence": "a"})
	if h.state.HandleKeypress(typed) {
		t.Fatal("typing should go to the composer")
	}
	if h.state.Rows() != nil {
		t.Fatalf("rows = %+v, want nil", h.state.Rows())
	}
	if h.state.HandleKeypress(selectionKey("left", map[string]any{"shift": true})) {
		t.Fatal("Shift+Left should belong to the input again")
	}
}

func TestTranscriptSelectionCopiesOnCtrlShiftC(t *testing.T) {
	h := mountTranscriptSelection(t, 0)
	h.state.HandleMouse(selectionMouse(utils.MouseLeftPress, 1, 2))
	h.state.HandleMouse(selectionMouse(utils.MouseLeftDrag, 3, 6))
	h.state.HandleMouse(selectionMouse(utils.MouseLeftRelease, 3, 6))
	h.resetCopies()
	if !h.state.HandleKeypress(selectionKey("c", map[string]any{"ctrl": true, "shift": true})) {
		t.Fatal("Ctrl+Shift+C should be handled")
	}
	if len(h.copiesCopy()) != 1 {
		t.Fatalf("copies = %v, want 1", h.copiesCopy())
	}
}

func TestTranscriptSelectionSelectsWholeTranscript(t *testing.T) {
	h := mountTranscriptSelection(t, 0)
	h.state.SelectAll()
	rows := h.state.Rows()
	if rows == nil || rows.Start != 0 || rows.End != trSelRows-1 {
		t.Fatalf("rows = %+v, want {0 %d}", rows, trSelRows-1)
	}
	text := h.selection.String()
	if !strings.Contains(text, "row 0 alpha beta") {
		t.Fatalf("text missing first row: %q", text)
	}
	if !strings.Contains(text, fmt.Sprintf("row %d alpha beta", trSelRows-1)) {
		t.Fatalf("text missing last row: %q", text)
	}
}

func TestTranscriptSelectionReportsCoveredRows(t *testing.T) {
	h := mountTranscriptSelection(t, 6)
	h.state.HandleMouse(selectionMouse(utils.MouseLeftPress, 1, 2))
	h.state.HandleMouse(selectionMouse(utils.MouseLeftDrag, 3, 6))
	h.state.HandleMouse(selectionMouse(utils.MouseLeftRelease, 3, 6))
	// scrollTop 6 时屏幕行 1..3 是对话行 6..8。
	rows := h.state.Rows()
	if rows == nil || rows.Start != 6 || rows.End != 8 {
		t.Fatalf("rows = %+v, want {6 8}", rows)
	}
}
