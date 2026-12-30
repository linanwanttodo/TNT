// 清单展示：把 checklist 内容的复选框渲染为带样式的完成/未完成项，
// 并高亮第一个未完成项，标题等非复选框行原样展示。
//
// 来源：extensions/cli/src/ui/components/ChecklistDisplay.tsx
package components

import (
	"regexp"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/tools"
)

var checklistPattern = regexp.MustCompile(`^(\s*)-\s*\[([ x])\]\s*(.*)$`)

// ChecklistDisplayProps 是清单展示的属性。
type ChecklistDisplayProps struct {
	Content string
}

// RenderChecklistDisplay 渲染清单文本。
func RenderChecklistDisplay(props ChecklistDisplayProps) string {
	theme := compDefaultTheme
	syms := compSymbols()
	lines := strings.Split(props.Content, "\n")

	firstIncompleteIndex := -1
	for i, line := range lines {
		match := checklistPattern.FindStringSubmatch(line)
		if match != nil && match[2] == " " {
			firstIncompleteIndex = i
			break
		}
	}

	out := make([]string, 0, len(lines))
	for index, line := range lines {
		if strings.HasPrefix(line, tools.MARKER_TASK_LIST) {
			continue
		}
		if match := checklistPattern.FindStringSubmatch(line); match != nil {
			indent, status, taskText := match[1], match[2], match[3]
			isCompleted := status == "x"
			isFirstIncomplete := index == firstIncompleteIndex
			markColor := theme.Status.Idle
			mark := syms.Ring
			if isCompleted {
				markColor = theme.Status.Success
				mark = syms.Check
			}
			textColor := "white"
			if isCompleted {
				textColor = "gray"
			} else if isFirstIncomplete {
				textColor = "cyan"
			}
			row := "  " + indent + compStyle(mark, markColor, "", false, false, false, false, false) + " " +
				compStyle(taskText, textColor, "", isFirstIncomplete, false, false, isCompleted, false)
			out = append(out, row)
			continue
		}
		if strings.TrimSpace(line) != "" {
			out = append(out, "  "+compStyle(compSanitizeTerminalText(line), "white", "", false, false, false, false, false))
			continue
		}
		out = append(out, "  ")
	}
	return strings.Join(out, "\n")
}
