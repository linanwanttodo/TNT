// /debug 处理器：显示活动调试会话的状态、暂停位置与断点；
// 文本在 core/dap 里拼装，保证第二个宿主看到同样的状态。
//
// 来源：extensions/cli/src/ui/commands/handlers/debug.ts
package handlers

import (
	"github.com/linanwanttodo/TNT/internal/core/dap"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

// HandleDebug 列出当前调试会话。
func HandleDebug() SlashCommandResult {
	sessions := dap.DebugSessions().ListSessions()
	if len(sessions) == 0 {
		return SlashCommandResult{Output: i18n.T("debug.none", nil), LocalOnly: true}
	}
	return SlashCommandResult{Output: dap.FormatSessionList(sessions), LocalOnly: true}
}
