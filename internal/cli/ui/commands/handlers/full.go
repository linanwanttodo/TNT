// /full：切换本会话的全量工具与完整提示词（会话级持久，不新建会话）。
package handlers

import (
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/session"
)

// HandleFull 处理 /full [on|off]；无参数时切换。
func HandleFull(args []string) SlashCommandResult {
	enabled := session.GetSessionFullMode()
	if len(args) > 0 {
		switch strings.ToLower(strings.TrimSpace(args[0])) {
		case "on", "true", "1":
			enabled = true
		case "off", "false", "0":
			enabled = false
		default:
			return SlashCommandResult{Output: i18n.T("full.usage", nil), LocalOnly: true}
		}
	} else {
		enabled = !enabled
	}
	session.SetSessionFullMode(enabled)
	key := "full.disabled"
	if enabled {
		key = "full.enabled"
	}
	return SlashCommandResult{Output: i18n.T(key, nil), LocalOnly: true}
}
