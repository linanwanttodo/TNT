// /help 处理器：渲染快捷键表与特殊字符说明；
// 快捷键表取自 ui.KeyBindings，与文档页共用同一份清单。
//
// 来源：extensions/cli/src/ui/commands/handlers/help.ts
package handlers

import (
	"strings"

	"github.com/linanwanttodo/TNT/internal/cli/session"
	"github.com/linanwanttodo/TNT/internal/cli/ui"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

// HandleHelp 生成帮助文本。
func HandleHelp() SlashCommandResult {
	rows := ui.ActiveKeyBindings(func(feature string) bool {
		return feature == "vim" && session.IsVimEnabled()
	})
	keyRows := make([]string, 0, len(rows))
	for _, row := range rows {
		keyRows = append(keyRows, "  "+cmdCyan(padEndRunes(row.Keys, 15))+" "+i18n.T(row.DescriptionKey, nil))
	}

	lines := []string{
		cmdBold(i18n.T("help.title", nil)),
		"",
	}
	lines = append(lines, keyRows...)
	lines = append(lines,
		"",
		cmdWhite(i18n.T("help.specialTitle", nil)),
		"  "+cmdCyan("@")+"           "+i18n.T("help.specialFiles", nil),
		"  "+cmdCyan("/")+"           "+i18n.T("help.specialSlash", nil),
		"  "+cmdCyan("!")+"           "+i18n.T("help.specialBash", nil),
		"  "+cmdCyan("\\")+"           "+i18n.T("help.specialContinuation", nil),
		"",
		cmdWhite(i18n.T("help.commandsTitle", nil)),
		"  "+i18n.T("help.commandsSlashHint", map[string]any{"slash": cmdCyan("/")}),
		"  "+i18n.T("help.commandsBashHint", map[string]any{"bang": cmdCyan("!")}),
	)
	return SlashCommandResult{Output: strings.Join(lines, "\n")}
}

// padEndRunes 按 rune 数补齐到 width 列（对应 JS 的 padEnd）。
func padEndRunes(value string, width int) string {
	runes := []rune(value)
	if len(runes) >= width {
		return value
	}
	return value + strings.Repeat(" ", width-len(runes))
}
