// 工具参数展示格式化：绝对路径转工作区相对路径，并统一成正斜杠。
//
// 来源：core/tools/formatters.ts
package tools

import (
	"fmt"
	"path/filepath"
	"strings"
)

// FormatToolArgument 格式化单个工具参数用于展示。
func FormatToolArgument(value any) string {
	if value == nil {
		return ""
	}

	if text, ok := value.(string); ok && filepath.IsAbs(text) {
		root := workspaceRoot()
		relative, err := filepath.Rel(root, text)
		if err != nil {
			relative = text
		}
		if relative == "" {
			relative = text
		}
		// 统一路径分隔符为 "/"，跨平台输出一致。
		return strings.ReplaceAll(relative, `\`, "/")
	}

	return fmt.Sprint(value)
}
