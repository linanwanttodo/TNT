// 会话保存失败时在状态栏显示一条警告（原因超过 48 字符截断到 44 + "..."）。
//
// 来源：extensions/cli/src/ui/components/SessionSaveWarning.tsx
package components

import (
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/session"
)

// RenderSessionSaveWarning 渲染保存失败状态栏段；最近一次保存成功时返回空串。
func RenderSessionSaveWarning() string {
	failure := session.GetLastSessionSaveFailure()
	if failure == nil {
		return ""
	}
	reason := failure.Message
	runes := []rune(reason)
	if len(runes) > 48 {
		reason = string(runes[:44]) + "..."
	}
	return " " + i18n.T("session.saveFailedStatus", map[string]any{"reason": reason})
}
