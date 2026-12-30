// 输入框上方的统一建议列表：命令、文件、代理、MCP 资源共用一列，
// 一次显示五行，窗口随选中项滑动。
//
// 来源：extensions/cli/src/ui/components/SuggestionOverlay.tsx
package components

import (
	"fmt"
	"strings"

	"github.com/linanwanttodo/TNT/internal/cli/ui"
)

const (
	c192MaxDescriptionLength  = 80
	c192MaxVisibleSuggestions = 5
)

var c192SuggestionIcons = map[string]string{
	"command": "",
	"file":    "+",
	"agent":   "*",
	"mcp":     "◇",
}

// SuggestionOverlayProps 是建议浮层的输入。
type SuggestionOverlayProps struct {
	Show          bool
	Items         []ui.SuggestionItem
	SelectedIndex int
	EmptyText     string
	LevelLabel    string
	Hint          string
	Size          int
	Columns       int
}

func c192SuggestionDisplay(item ui.SuggestionItem) string {
	icon := c192SuggestionIcons[item.Kind]
	if icon != "" {
		return icon + " " + item.Label
	}
	return item.Label
}

func c192WindowStart(total, selectedIndex, size int) int {
	if size <= 0 {
		size = c192MaxVisibleSuggestions
	}
	start := selectedIndex - (size - 1)
	if start > total-size {
		start = total - size
	}
	if start < 0 {
		start = 0
	}
	return start
}

func c192VisibleSuggestionWindow(items []ui.SuggestionItem, selectedIndex, size int) []ui.SuggestionItem {
	if size <= 0 {
		size = c192MaxVisibleSuggestions
	}
	if len(items) <= size {
		return append([]ui.SuggestionItem(nil), items...)
	}
	start := c192WindowStart(len(items), selectedIndex, size)
	end := start + size
	if end > len(items) {
		end = len(items)
	}
	return items[start:end]
}

func c192TruncateDescription(description string) string {
	runes := []rune(description)
	if len(runes) <= c192MaxDescriptionLength {
		return description
	}
	return strings.TrimSpace(string(runes[:c192MaxDescriptionLength])) + "…"
}

// RenderSuggestionOverlay 渲染建议列表文本行；show=false 时返回 nil。
func RenderSuggestionOverlay(props SuggestionOverlayProps) []string {
	if !props.Show {
		return nil
	}
	columns := props.Columns
	if columns <= 0 {
		columns = CurrentTerminalSize().Columns
	}
	size := props.Size
	if size <= 0 {
		size = c192MaxVisibleSuggestions
	}
	visibleItems := c192VisibleSuggestionWindow(props.Items, props.SelectedIndex, size)
	start := c192WindowStart(len(props.Items), props.SelectedIndex, size)
	maxLabel := 0
	for _, item := range visibleItems {
		if length := len([]rune(c192SuggestionDisplay(item))); length > maxLabel {
			maxLabel = length
		}
	}
	nameWidth := maxLabel + 6
	if limit := int(float64(columns) * 0.45); nameWidth > limit {
		nameWidth = limit
	}
	hintText := props.Hint
	lines := make([]string, 0, len(visibleItems)+3)
	if props.LevelLabel != "" {
		lines = append(lines, "-- "+props.LevelLabel+" --")
	}
	if len(visibleItems) == 0 {
		lines = append(lines, props.EmptyText)
	} else {
		for index, item := range visibleItems {
			_ = start+index == props.SelectedIndex
			display := "  " + c192SuggestionDisplay(item)
			row := padRightDisplay(display, nameWidth) + "  " + c192TruncateDescription(item.Description)
			lines = append(lines, row)
		}
	}
	counter := fmt.Sprintf("(%d/%d)", props.SelectedIndex+1, len(props.Items))
	if hintText != "" {
		lines = append(lines, hintText+" "+counter)
	} else {
		lines = append(lines, counter)
	}
	return lines
}
