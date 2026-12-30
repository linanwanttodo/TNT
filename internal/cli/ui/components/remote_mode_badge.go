// 远程模式徽标：只在远程模式显示在输入区与状态行。
//
// 来源：extensions/cli/src/ui/components/RemoteModeBadge.tsx
package components

import "github.com/linanwanttodo/TNT/internal/core/i18n"

// RemoteModeBadgeProps 是徽标的渲染属性。
type RemoteModeBadgeProps struct {
	IsRemoteMode bool
}

// RenderRemoteModeBadge 渲染远程模式徽标；非远程模式返回空串。
func RenderRemoteModeBadge(isRemoteMode bool) string {
	if !isRemoteMode {
		return ""
	}
	return compStyle(i18n.T("intro.remoteMode", nil), "cyan", "", false, false, false, false, false)
}
