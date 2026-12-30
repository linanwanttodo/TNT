// 工具执行预览：文本行、清单或 diff，以及默认的“即将调用”说明。
//
// 来源：extensions/cli/src/ui/components/ToolPreview.tsx
package components

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/linanwanttodo/TNT/internal/cli/ui"
	"github.com/linanwanttodo/TNT/internal/cli/ui/utils"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/tools"
)

// ToolPreviewProps 是预览渲染的输入。
type ToolPreviewProps struct {
	// ToolCallPreview 为 nil 表示引擎没有提供预览，走默认说明分支。
	ToolCallPreview []tools.ToolCallPreview
	ToolName        string
	ToolArgs        any
}

var checklistLineRe = regexp.MustCompile(`^(\s*)-\s*\[([ x])\]\s*(.*)$`)

// RenderToolPreview 返回预览文本；等价于 TS 组件输出的字符串。
func RenderToolPreview(props ToolPreviewProps) string {
	if props.ToolCallPreview != nil {
		lines := make([]string, 0, len(props.ToolCallPreview))
		for _, preview := range props.ToolCallPreview {
			switch preview.Type {
			case "text":
				padding := 0
				if preview.PaddingLeft != nil {
					padding = *preview.PaddingLeft
				}
				indent := strings.Repeat(" ", padding)
				for _, line := range strings.Split(utils.SanitizeTerminalText(preview.Content), "\n") {
					lines = append(lines, indent+line)
				}
			case "checklist":
				content := i18n.T("tool.taskListStatus", map[string]any{"content": preview.Content})
				lines = append(lines, renderChecklistPreview(content)...)
			default:
				lines = append(lines, strings.Split(ui.RenderColoredDiff(preview.Content, nil), "\n")...)
			}
		}
		return strings.Join(lines, "\n")
	}

	message := i18n.T("tool.willCall", map[string]any{"name": tools.GetToolDisplayName(props.ToolName)})
	argCount := 0
	if record, ok := props.ToolArgs.(map[string]any); ok {
		argCount = len(record)
	}
	if argCount > 0 {
		suffix := "s"
		if argCount == 1 {
			suffix = ""
		}
		message += fmt.Sprintf(" with %d argument%s", argCount, suffix)
	}
	return utils.SanitizeTerminalText(message)
}

// renderChecklistPreview 对应 ChecklistDisplay：复选框替换为勾/环，跳过 marker 行。
func renderChecklistPreview(content string) []string {
	syms := compSymbols()
	lines := strings.Split(content, "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		if strings.HasPrefix(line, "tnt-todo:") {
			continue
		}
		if match := checklistLineRe.FindStringSubmatch(line); match != nil {
			indent, status, task := match[1], match[2], match[3]
			mark := syms.Ring
			if status == "x" {
				mark = syms.Check
			}
			out = append(out, indent+mark+" "+task)
		} else if strings.TrimSpace(line) != "" {
			out = append(out, utils.SanitizeTerminalText(line))
		} else {
			out = append(out, "")
		}
	}
	return out
}
