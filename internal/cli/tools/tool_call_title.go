// 工具调用标题渲染：粗体工具展示名加首个简单参数，多行字符串只显示首行并加省略号。
//
// TS 版是 Ink/React 组件；Go 版返回同样内容的字符串（粗体由 lipgloss 渲染）。
//
// 来源：extensions/cli/src/tools/ToolCallTitle.tsx
package tools

import (
	"fmt"
	"sort"
	"strings"

	"github.com/charmbracelet/lipgloss"

	coretools "github.com/linanwanttodo/TNT/internal/core/tools"
)

// ToolCallTitle 渲染工具调用标题：`<b>ToolName</b>(arg)`，无参数时只有工具名。
func ToolCallTitle(toolName string, args map[string]any) string {
	displayName := coretools.GetToolDisplayName(toolName)
	styledName := lipgloss.NewStyle().Bold(true).Render(displayName)

	if len(args) == 0 {
		return styledName
	}

	// TS 取 Object.entries(args)[0]；Go map 无序，按 key 排序取第一个保证输出稳定。
	keys := make([]string, 0, len(args))
	for key := range args {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	key := keys[0]
	value := args[key]

	formattedValue := ""
	switch typed := value.(type) {
	case string:
		valueLines := strings.Split(typed, "\n")
		if len(valueLines) == 1 {
			formattedValue = coretools.FormatToolArgument(typed)
		} else {
			// 多行字符串只显示去掉首尾空白的首行，并加省略号。
			firstLine := strings.TrimSpace(valueLines[0])
			if firstLine != "" {
				formattedValue = coretools.FormatToolArgument(firstLine) + "..."
			} else {
				formattedValue = "..."
			}
		}
	case float64, float32, int, int64, bool:
		formattedValue = coretools.FormatToolArgument(value)
	default:
		if strings.Contains(strings.ToLower(key), "path") {
			formattedValue = coretools.FormatToolArgument(value)
		}
	}

	return fmt.Sprintf("%s(%s)", styledName, formattedValue)
}
