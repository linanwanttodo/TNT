// /vim 处理器：在纯输入与 vim 键之间切换并保存选择，下次会话保持一致；
// `/vim on|off` 是显式形式，裸 `/vim` 切换。
//
// 来源：extensions/cli/src/ui/commands/handlers/vim.ts
package handlers

import (
	"strings"

	clisession "github.com/linanwanttodo/TNT/internal/cli/session"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/settings"
)

// vimUserSettingsPath / vimWriteSettingsValue 是测试缝（TS 测试 mock 了设置模块）。
var vimUserSettingsPath = func() string {
	return settings.GetUserSettingsPath("")
}
var vimWriteSettingsValue = settings.WriteSettingsValue

// HandleVim 处理 /vim [on|off|vim|default]。
func HandleVim(args []string) SlashCommandResult {
	requested := strings.TrimSpace(strings.Join(args, " "))
	next := clisession.EditorModeVim
	if clisession.GetEditorMode() == clisession.EditorModeVim {
		next = clisession.EditorModeDefault
	}

	if requested != "" {
		parsed := clisession.ParseEditorMode(requested)
		if strings.ToLower(requested) == "on" {
			next = clisession.EditorModeVim
		} else if parsed != "" {
			next = parsed
		} else {
			return SlashCommandResult{
				Output:    i18n.T("vim.invalid", map[string]any{"value": requested}),
				LocalOnly: true,
			}
		}
	}

	clisession.SetEditorMode(next)
	// 持久化让选择跨会话保留；内存只保存实时值。
	_ = vimWriteSettingsValue(vimUserSettingsPath(), "editorMode", string(next))

	key := "vim.disabled"
	if next == clisession.EditorModeVim {
		key = "vim.enabled"
	}
	return SlashCommandResult{Output: i18n.T(key, nil), LocalOnly: true}
}
