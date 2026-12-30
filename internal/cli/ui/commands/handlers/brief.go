// `/brief on|off|status`：开关每条用户消息前的目标简报；status 打印将放在
// 最后一条用户消息前的简报，让用户在决定开启前先检查提取效果。
//
// 来源：extensions/cli/src/ui/commands/handlers/brief.ts
package handlers

import (
	"strings"

	"github.com/linanwanttodo/TNT/internal/cli/services"
	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/agent"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

// HandleBrief 处理 /brief 的 on/off/status 以及无参数状态展示。
func HandleBrief(args []string) SlashCommandResult {
	option := ""
	if len(args) > 0 {
		option = strings.ToLower(strings.TrimSpace(args[0]))
	}

	if option == "on" || option == "off" {
		enabled := option == "on"
		if err := agent.SaveUserBriefEnabled(enabled); err != nil {
			return SlashCommandResult{Output: i18n.T("brief.saveFailed", map[string]any{"message": err.Error()})}
		}
		if enabled {
			return SlashCommandResult{Output: i18n.T("brief.on", nil)}
		}
		return SlashCommandResult{Output: i18n.T("brief.off", nil)}
	}

	if option != "" && option != "status" {
		return SlashCommandResult{Output: i18n.T("brief.usage", nil)}
	}

	enabled := agent.GetUserBriefEnabled()
	headingKey := "brief.statusOff"
	if enabled {
		headingKey = "brief.statusOn"
	}
	heading := i18n.T(headingKey, nil)
	var history []core.ChatHistoryItem
	if services.Services.ChatHistory != nil {
		history = services.Services.ChatHistory.GetHistory()
	}
	lastUserText, ok := agent.FindLastUserText(history)

	if !ok || lastUserText == "" {
		return SlashCommandResult{Output: heading + "\n" + i18n.T("brief.noMessage", nil)}
	}

	brief := agent.BuildUserBrief(lastUserText, agent.UserBriefContext{Enabled: boolPointer(true)})
	if brief == nil {
		return SlashCommandResult{Output: heading + "\n" + i18n.T("brief.noBrief", nil)}
	}

	return SlashCommandResult{Output: heading + "\n" + i18n.T("brief.lastBrief", nil) + "\n" + brief.Text}
}

func boolPointer(value bool) *bool { return &value }
