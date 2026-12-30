// /output-style 处理器：列出、选择、清除或持久化会话输出风格。选择保存在会话上
// 而不是插件里，恢复的对话保持用户选的语气，清除后回到插件默认；`save` 把选择
// 写入用户设置文件，成为跨项目的默认值。
//
// 来源：extensions/cli/src/ui/commands/handlers/outputStyle.ts
package handlers

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/plugins"
	"github.com/linanwanttodo/TNT/internal/core/session"
	"github.com/linanwanttodo/TNT/internal/core/settings"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// HandleOutputStyle 处理 /output-style [name|clear|save [name]]。
func HandleOutputStyle(args []string) SlashCommandResult {
	styles := plugins.LoadAllPlugins().OutputStyles
	first := ""
	rest := []string{}
	if len(args) > 0 {
		first = args[0]
		rest = args[1:]
	}

	if first == "save" {
		return saveOutputStyle(strings.TrimSpace(strings.Join(rest, " ")), styles)
	}

	requested := strings.TrimSpace(strings.Join(args, " "))

	if requested == "" {
		chosen := session.GetSessionOutputStyle()
		fromSettings, _ := settings.ReadSettingsString("outputStyle", "", "")
		lines := []string{}
		if chosen != "" {
			lines = append(lines, i18n.T("outputStyle.current", map[string]any{"name": chosen}))
		} else if fromSettings != "" {
			lines = append(lines, i18n.T("outputStyle.fromSettings", map[string]any{"name": fromSettings}))
		} else {
			lines = append(lines, i18n.T("outputStyle.none", nil))
		}
		if len(styles) == 0 {
			lines = append(lines, i18n.T("outputStyle.noneAvailable", nil))
		} else {
			lines = append(lines, "", i18n.T("outputStyle.available", nil))
			for _, style := range styles {
				lines = append(lines, "  "+cmdCyan(style.Name)+" - "+style.Description)
			}
		}
		lines = append(lines, "", cmdDim(i18n.T("outputStyle.usage", nil)))
		return SlashCommandResult{Output: strings.Join(lines, "\n")}
	}

	if requested == "clear" || requested == "none" {
		session.SetSessionOutputStyle("")
		return SlashCommandResult{Output: i18n.T("outputStyle.cleared", nil)}
	}

	for _, style := range styles {
		if style.Name == requested {
			session.SetSessionOutputStyle(style.Name)
			return SlashCommandResult{Output: i18n.T("outputStyle.set", map[string]any{"name": style.Name})}
		}
	}
	return SlashCommandResult{Output: i18n.T("outputStyle.unknown", map[string]any{"name": requested})}
}

func saveOutputStyle(requested string, styles []plugins.PluginOutputStyle) SlashCommandResult {
	name := requested
	if name == "" {
		name = session.GetSessionOutputStyle()
	}
	if name == "" {
		fromSettings, _ := settings.ReadSettingsString("outputStyle", "", "")
		name = fromSettings
	}
	if name == "" {
		return SlashCommandResult{Output: i18n.T("outputStyle.saveNothing", nil)}
	}
	var match *plugins.PluginOutputStyle
	for i := range styles {
		if styles[i].Name == name {
			match = &styles[i]
			break
		}
	}
	if match == nil {
		return SlashCommandResult{Output: i18n.T("outputStyle.unknown", map[string]any{"name": name})}
	}

	filePath := settings.GetUserSettingsPath("")
	cwd, _ := os.Getwd()
	if err := settings.WriteSettingsValue(filePath, "outputStyle", match.Name); err != nil {
		return SlashCommandResult{Output: i18n.T("outputStyle.saveFailed", map[string]any{
			"path":    relativePath(cwd, filePath),
			"message": err.Error(),
		})}
	}

	session.SetSessionOutputStyle(match.Name)
	return SlashCommandResult{Output: i18n.T("outputStyle.saved", map[string]any{
		"name": match.Name,
		"path": util.ToDisplayPath(relativePath(cwd, filePath)),
	})}
}

func relativePath(base, target string) string {
	relative, err := filepath.Rel(base, target)
	if err != nil {
		return target
	}
	return relative
}
