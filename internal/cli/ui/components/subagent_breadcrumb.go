// 子代理转录头部：显示代理类型、父会话 id 与只读提示。
//
// 来源：extensions/cli/src/ui/components/SubagentBreadcrumb.tsx
package components

import "github.com/linanwanttodo/TNT/internal/core/i18n"

// RenderSubagentBreadcrumb 渲染子代理转录的两行头部文本。
func RenderSubagentBreadcrumb(subagentType, parentSessionID string) []string {
	return []string{
		i18n.T("subagent.breadcrumb", map[string]any{"type": subagentType}) + "  " + parentSessionID,
		i18n.T("subagent.readOnly", nil),
	}
}
