// /config 处理器：直接打开 TUI 配置面板（不再暴露二级命令），
// 并注入设置读写端口供面板读取与写入。
//
// 来源：extensions/cli/src/ui/commands/handlers/config.ts
package handlers

import (
	"os"
	"strings"

	coreconfig "github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/settings"
)

// ConfigCommandPorts 构造 CLI 的配置读写端口。
func ConfigCommandPorts() settings.ConfigCommandPorts {
	return settings.ConfigCommandPorts{
		Load: func() settings.ConfigCommandLoadResult {
			cwd, _ := os.Getwd()
			loaded, sources, _ := coreconfig.LoadSettingsWithSources(cwd)
			converted := make(map[string]settings.ConfigCommandSource, len(sources))
			for key, entry := range sources {
				scope, _ := entry["scope"].(string)
				converted[key] = settings.ConfigCommandSource{Scope: scope}
			}
			return settings.ConfigCommandLoadResult{Settings: map[string]any(loaded), Sources: converted}
		},
		Write: func(key string, value any, layer settings.SettingsWriteLayerName) error {
			cwd, _ := os.Getwd()
			if err := coreconfig.WriteSettingValue(key, value, string(layer), cwd); err != nil {
				return err
			}
			// language 字段必须立即生效（与 /language 一致）：否则设置改了，
			// 但每个界面仍停留在旧 locale，直到下次启动。
			if key == "language" {
				if text, ok := value.(string); ok {
					for _, locale := range i18n.Locales {
						if strings.EqualFold(string(locale), text) {
							i18n.SetLocale(locale)
							break
						}
					}
				}
			}
			return nil
		},
	}
}

// HandleConfig 处理 /config：无论输入是否带参数都直接打开配置面板。
func HandleConfig(args []string, ports ...settings.ConfigCommandPorts) SlashCommandResult {
	return SlashCommandResult{OpenConfigSelector: true}
}
