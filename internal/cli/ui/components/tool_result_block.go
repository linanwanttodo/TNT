// 工具结果块：外层左侧留出 4 格缩进，嵌套在另一结果内时不再重复缩进。
//
// 来源：extensions/cli/src/ui/components/ToolResultBlock.tsx
package components

import "strings"

// RESULT_INDENT 是结果块左侧的固定缩进。
const RESULT_INDENT = "    "

// RenderToolResultBlock 按嵌套状态渲染结果块文本。
func RenderToolResultBlock(children string, nested bool) string {
	if nested {
		return children
	}
	if children == "" {
		return ""
	}
	lines := strings.Split(children, "\n")
	for i, line := range lines {
		lines[i] = RESULT_INDENT + line
	}
	return strings.Join(lines, "\n")
}
