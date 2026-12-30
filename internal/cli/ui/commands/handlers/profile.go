// /profile 处理器：提示词 profile 是模式故事里"任务形状"的一半，权限模式决定
// 工具能碰什么；`plan` 是唯一带权限孪生的 profile，选它同时进入 plan 模式。
//
// 来源：extensions/cli/src/ui/commands/handlers/profile.ts
package handlers

import (
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/permissions"
	"github.com/linanwanttodo/TNT/internal/core/prompt"
	"github.com/linanwanttodo/TNT/internal/core/session"
)

func init() {
	// CLI 宿主把 planProfile 的会话写入端口接到真实 session 状态（TS 直接 import）。
	permissions.SetSessionPromptProfile = session.SetSessionPromptProfile
}

// HandleProfile 处理 /profile [name|clear|none|default]。
func HandleProfile(args []string) SlashCommandResult {
	requested := strings.ToLower(strings.TrimSpace(strings.Join(args, " ")))

	if requested == "" {
		current := session.GetSessionPromptProfile()
		lines := []string{}
		if current != "" {
			lines = append(lines, i18n.T("profile.current", map[string]any{"name": current}))
		} else {
			lines = append(lines, i18n.T("profile.noneSelected", nil))
		}
		lines = append(lines, "", i18n.T("profile.available", nil))
		for _, profile := range prompt.PromptProfiles {
			key := "profile.desc." + profile
			lines = append(lines, "  "+cmdCyan(profile)+" - "+i18n.T(key, nil))
		}
		lines = append(lines, "", cmdDim(i18n.T("profile.usage", nil)))
		return SlashCommandResult{Output: strings.Join(lines, "\n")}
	}

	if requested == "clear" || requested == "none" || requested == "default" {
		session.SetSessionPromptProfile("")
		return SlashCommandResult{Output: i18n.T("profile.cleared", nil)}
	}

	if !prompt.IsPromptProfile(requested) {
		return SlashCommandResult{Output: i18n.T("profile.unknown", map[string]any{"name": requested})}
	}

	if requested == "plan" {
		permissions.EnterPlanProfile()
		return SlashCommandResult{Output: i18n.T("profile.set", map[string]any{"name": requested}) + " " + i18n.T("profile.enteredPlanMode", nil)}
	}

	session.SetSessionPromptProfile(requested)
	return SlashCommandResult{Output: i18n.T("profile.set", map[string]any{"name": requested})}
}
