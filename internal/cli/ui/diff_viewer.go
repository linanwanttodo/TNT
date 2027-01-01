// 全屏差异查看器：在终端窗口内滚动（上下/翻页）、n/p 跳 hunk、Esc 关闭，
// 页眉显示文件与增删计数，页脚显示当前位置与按键提示。
//
// 来源：extensions/cli/src/ui/DiffViewer.tsx
package ui

import (
	"math"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

// ===== diffViewport（diffViewport.ts 的最小内联副本） =====
// diff_viewport.go 属并行子批次 18.4，本文件保留本地实现避免等待依赖。

type uiDiffWindow struct {
	Offset int
	End    int
}

func uiDiffWindowFor(total, offset, height int) uiDiffWindow {
	safeHeight := int(math.Floor(float64(height)))
	if safeHeight < 1 {
		safeHeight = 1
	}
	lastStart := total - safeHeight
	if lastStart < 0 {
		lastStart = 0
	}
	start := offset
	if start < 0 {
		start = 0
	}
	if start > lastStart {
		start = lastStart
	}
	end := start + safeHeight
	if end > total {
		end = total
	}
	return uiDiffWindow{Offset: start, End: end}
}

func uiHunkRows(lines []DiffLine) []int {
	rows := make([]int, 0)
	for index, line := range lines {
		if line.Type == DiffLineHunk {
			rows = append(rows, index)
		}
	}
	return rows
}

func uiHunkDisplayRows(lines []DiffLine) []int {
	rows := make([]int, 0)
	displayable := 0
	for _, line := range lines {
		if line.Type == DiffLineHunk {
			rows = append(rows, displayable)
		} else if line.Type != DiffLineOther {
			displayable++
		}
	}
	return rows
}

func uiNextHunk(rows []int, offset, direction int) (int, bool) {
	if direction == 1 {
		for _, row := range rows {
			if row > offset {
				return row, true
			}
		}
		return 0, false
	}
	candidate := 0
	found := false
	for _, row := range rows {
		if row < offset {
			candidate = row
			found = true
		}
	}
	return candidate, found
}

// ===== DiffViewer =====

// DiffViewerOptions 是差异查看器的参数。
type DiffViewerOptions struct {
	OnClose func()
	// Rows/Columns 覆盖终端尺寸（默认 24/80）。
	Rows    int
	Columns int
}

// DiffViewerModel 是全屏差异查看器的 Bubble Tea 模型。
type DiffViewerModel struct {
	diffContent string
	onClose     func()
	rows        int
	columns     int
	offset      int
}

// NewDiffViewerModel 创建查看器模型。
func NewDiffViewerModel(diffContent string, opts DiffViewerOptions) *DiffViewerModel {
	rows, columns := opts.Rows, opts.Columns
	if rows <= 0 {
		rows = 24
	}
	if columns <= 0 {
		columns = 80
	}
	return &DiffViewerModel{diffContent: diffContent, onClose: opts.OnClose, rows: rows, columns: columns}
}

func (m *DiffViewerModel) Init() tea.Cmd { return nil }

func (m *DiffViewerModel) lines() []DiffLine {
	return ParseDiffWithLineNumbers(m.diffContent)
}

func (m *DiffViewerModel) displayable(lines []DiffLine) []DiffLine {
	out := make([]DiffLine, 0, len(lines))
	for _, line := range lines {
		if line.Type != DiffLineHunk && line.Type != DiffLineOther {
			out = append(out, line)
		}
	}
	return out
}

func (m *DiffViewerModel) height() int {
	height := m.rows - 7
	if height < 4 {
		height = 4
	}
	return height
}

// Update 处理滚动、翻页、hunk 跳转与关闭。
func (m *DiffViewerModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	key, ok := uiKeyFromMessage(msg)
	if !ok {
		return m, nil
	}
	if key.escape {
		if m.onClose != nil {
			m.onClose()
		}
		return m, nil
	}
	lines := m.lines()
	displayable := m.displayable(lines)
	height := m.height()
	view := uiDiffWindowFor(len(displayable), m.offset, height)
	switch {
	case key.up:
		m.offset = view.Offset - 1
		if m.offset < 0 {
			m.offset = 0
		}
	case key.down:
		m.offset = view.Offset + 1
	case key.pageUp:
		m.offset = view.Offset - height
		if m.offset < 0 {
			m.offset = 0
		}
	case key.pageDown:
		m.offset = view.Offset + height
	case key.input == "n" || key.input == "p":
		direction := 1
		if key.input == "p" {
			direction = -1
		}
		hunks := uiHunkDisplayRows(lines)
		if target, ok := uiNextHunk(hunks, view.Offset, direction); ok {
			if target < 0 {
				target = 0
			}
			m.offset = target
		}
	}
	return m, nil
}

// View 渲染页眉、差异视窗与页脚。
func (m *DiffViewerModel) View() tea.View { return tea.NewView(m.render()) }

func (m *DiffViewerModel) render() string {
	theme := uiDefaultTheme
	lines := m.lines()
	displayable := m.displayable(lines)
	hunks := uiHunkDisplayRows(lines)
	height := m.height()
	view := uiDiffWindowFor(len(displayable), m.offset, height)
	currentHunk := 0
	for _, row := range hunks {
		if row <= view.Offset {
			currentHunk++
		}
	}
	file := DiffFilePath(m.diffContent)
	if file == "" {
		file = i18n.T("diff.unknownFile", nil)
	}
	added, removed := 0, 0
	for _, line := range lines {
		if line.Type == DiffLineAdd {
			added++
		} else if line.Type == DiffLineDel {
			removed++
		}
	}

	output := make([]string, 0, 32)
	title := i18n.T("diff.title", map[string]any{"file": file, "added": added, "removed": removed})
	titleLine := uiStyle(title, theme.Accent, "", true, false, false, false, false)
	if len(hunks) > 0 {
		hunkText := i18n.T("diff.hunk", map[string]any{"current": currentHunk, "total": len(hunks)})
		titleLine += "  " + uiStyle(hunkText, theme.TextSecondary, "", false, false, false, false, true)
	}
	output = append(output, titleLine, "")

	if strings.TrimSpace(m.diffContent) != "" {
		body := RenderColoredDiff(m.diffContent, &ColoredDiffOptions{MaxLines: height, Offset: view.Offset, NoFooter: true})
		for _, row := range strings.Split(body, "\n") {
			output = append(output, uiWrapANSI(row, m.columns)...)
		}
	} else {
		output = append(output, uiStyle(i18n.T("diff.empty", nil), theme.TextSecondary, "", false, true, false, false, false))
	}

	output = append(output, "")
	position := i18n.T("diff.position", map[string]any{
		"start": view.Offset + 1,
		"end":   view.End,
		"total": len(displayable),
	})
	output = append(output,
		uiStyle(position, theme.TextSecondary, "", false, false, false, false, true)+"  "+
			uiStyle(i18n.T("diff.hint", nil), theme.TextSecondary, "", false, false, false, false, true),
	)
	return strings.Join(output, "\n")
}

// uiWrapANSI 按显示宽度折行，ANSI CSI 序列不计宽度且不拆分（等价 Ink 的自动换行）。
func uiWrapANSI(line string, width int) []string {
	if width <= 0 {
		return []string{line}
	}
	runes := []rune(line)
	var out []string
	var current strings.Builder
	currentWidth := 0
	for i := 0; i < len(runes); i++ {
		if runes[i] == 0x1b && i+1 < len(runes) && runes[i+1] == '[' {
			j := i + 2
			for j < len(runes) && !((runes[j] >= 'A' && runes[j] <= 'Z') || (runes[j] >= 'a' && runes[j] <= 'z')) {
				j++
			}
			end := j
			if end >= len(runes) {
				end = len(runes) - 1
			}
			current.WriteString(string(runes[i : end+1]))
			i = end
			continue
		}
		rw := uiDisplayWidth(string(runes[i]))
		if currentWidth+rw > width {
			out = append(out, current.String())
			current.Reset()
			currentWidth = 0
		}
		current.WriteRune(runes[i])
		currentWidth += rw
	}
	if current.Len() > 0 || len(out) == 0 {
		out = append(out, current.String())
	}
	return out
}
