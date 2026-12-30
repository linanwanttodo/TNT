// /lsp 处理器：列出已安装插件声明的语言服务器及其状态。
// 查询本身绝不启动服务器：启动发生在首次请求支持该文件时，空闲服务器会被回收。
//
// 来源：extensions/cli/src/ui/commands/handlers/lsp.ts
package handlers

import (
	"os"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/lsp"
)

// HandleLsp 输出 /lsp 状态表。
func HandleLsp(_ []string) SlashCommandResult {
	root, _ := os.Getwd()
	manager := lsp.GetLspManager(root)
	statuses := manager.DescribeServers(root)
	if len(statuses) == 0 {
		return SlashCommandResult{Output: i18n.T("lsp.none", nil)}
	}

	lines := []string{cmdBold(i18n.T("lsp.title", nil)), ""}
	for _, entry := range statuses {
		var state string
		switch {
		case entry.Running:
			state = cmdGreen(i18n.T("lsp.stateRunning", nil))
		case !entry.Applicable:
			state = cmdDim(i18n.T("lsp.stateInactive", nil))
		case !entry.Installed:
			state = cmdRed(i18n.T("lsp.stateMissing", nil))
		case entry.Reclaimed:
			state = cmdDim(i18n.T("lsp.stateIdle", nil))
		default:
			state = cmdCyan(i18n.T("lsp.stateDiscovered", nil))
		}
		lines = append(lines, "  "+cmdCyan(entry.Name)+" "+cmdDim("("+entry.Plugin+")")+" - "+state)
		if entry.Applicable && !entry.Installed && entry.InstallHint != "" {
			lines = append(lines, cmdDim("    "+i18n.T("lsp.installHint", map[string]any{"hint": entry.InstallHint})))
		}
	}
	lines = append(lines, "", cmdDim(i18n.T("lsp.footer", nil)))
	return SlashCommandResult{Output: strings.Join(lines, "\n")}
}
