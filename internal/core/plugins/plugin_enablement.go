// 插件启用状态：安装插件不等于启用插件。用户设置里的 enabledPlugins 列表决定哪些
// 已安装插件可以加载；没有列表时默认全部加载（除非清单把 defaultEnabled 设为 false）。
// 启用状态只读写用户全局设置，项目设置永远不能决定插件加载。
//
// 来源：core/plugins/pluginEnablement.ts
package plugins

import (
	"sort"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/settings"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// EnabledPluginsKey 是用户设置里启用插件列表的键名。
const EnabledPluginsKey = "enabledPlugins"

// InstalledPluginEntry 是启用判定看到的已安装插件：名字加可能的默认关闭标记。
type InstalledPluginEntry struct {
	Name           string
	DefaultEnabled *bool
}

// PluginEnablement 是启用判定结果。
type PluginEnablement struct {
	// Enabled 是允许加载的已安装插件，按发现顺序。
	Enabled []string
	// Disabled 是已安装但不可加载：不在列表里或默认关闭。
	Disabled []string
	// Unknown 是列表里提到但未安装的名字，让拼写错误可见。
	Unknown []string
}

// bareName 去掉 "@marketplace" 后缀后的裸名字。
func bareName(value string) string {
	if at := strings.Index(value, "@"); at != -1 {
		return value[:at]
	}
	return value
}

// entryMatchesID 判断配置键（name@marketplace）是否匹配已安装 id 或裸名字。
func entryMatchesID(entry, id string) bool {
	if entry == id {
		return true
	}
	if strings.Contains(entry, "@") && strings.Contains(id, "@") {
		return false
	}
	return bareName(entry) == bareName(id)
}

// ResolvePluginEnablement 根据配置列表判定启用状态；configured 为 nil 表示没有写列表。
func ResolvePluginEnablement(installed []InstalledPluginEntry, configured []string) PluginEnablement {
	if configured == nil {
		enabled := make([]string, 0, len(installed))
		disabled := make([]string, 0)
		for _, entry := range installed {
			if entry.DefaultEnabled != nil && !*entry.DefaultEnabled {
				disabled = append(disabled, entry.Name)
			} else {
				enabled = append(enabled, entry.Name)
			}
		}
		return PluginEnablement{Enabled: enabled, Disabled: disabled, Unknown: []string{}}
	}

	installedIDs := make([]string, len(installed))
	for i, entry := range installed {
		installedIDs[i] = entry.Name
	}
	enabled := make([]string, 0)
	enabledSet := make(map[string]struct{}, len(installed))
	for _, id := range installedIDs {
		for _, entry := range configured {
			if entryMatchesID(entry, id) {
				enabled = append(enabled, id)
				enabledSet[id] = struct{}{}
				break
			}
		}
	}
	disabled := make([]string, 0)
	for _, id := range installedIDs {
		if _, ok := enabledSet[id]; !ok {
			disabled = append(disabled, id)
		}
	}
	unknown := make([]string, 0)
	for _, entry := range configured {
		matched := false
		for _, id := range installedIDs {
			if entryMatchesID(entry, id) {
				matched = true
				break
			}
		}
		if !matched {
			unknown = append(unknown, entry)
		}
	}
	return PluginEnablement{Enabled: enabled, Disabled: disabled, Unknown: unknown}
}

// parseEnabledIds 解析设置值里的启用 id：接受旧版数组与 Claude Code 的对象映射
// （{"name@marketplace": true}）。对象映射只认显式 true，false 或缺省都保持空闲。
func parseEnabledIds(value any) ([]string, bool) {
	switch typed := value.(type) {
	case []any:
		out := make([]string, 0, len(typed))
		for _, item := range typed {
			if text, ok := item.(string); ok {
				trimmed := strings.TrimSpace(text)
				if trimmed != "" {
					out = append(out, trimmed)
				}
			}
		}
		return out, true
	case []string:
		out := make([]string, 0, len(typed))
		for _, item := range typed {
			trimmed := strings.TrimSpace(item)
			if trimmed != "" {
				out = append(out, trimmed)
			}
		}
		return out, true
	case map[string]any:
		keys := make([]string, 0, len(typed))
		for key, on := range typed {
			if enabled, ok := on.(bool); ok && enabled {
				keys = append(keys, key)
			}
		}
		sort.Strings(keys)
		out := make([]string, 0, len(keys))
		for _, key := range keys {
			trimmed := strings.TrimSpace(key)
			if trimmed != "" {
				out = append(out, trimmed)
			}
		}
		return out, true
	case map[string]bool:
		keys := make([]string, 0, len(typed))
		for key, on := range typed {
			if on {
				keys = append(keys, key)
			}
		}
		sort.Strings(keys)
		out := make([]string, 0, len(keys))
		for _, key := range keys {
			trimmed := strings.TrimSpace(key)
			if trimmed != "" {
				out = append(out, trimmed)
			}
		}
		return out, true
	default:
		return nil, false
	}
}

// ConfiguredEnabledPlugins 读取用户设置里的启用列表；未写列表或值不合法时返回 nil。
// 每次调用都重新读取：用户在会话中编辑列表后，下一次重载应立刻看到。
func ConfiguredEnabledPlugins(cwd, homeDir string) []string {
	settingsMap := settings.ReadSettingsFile(settings.GetUserSettingsPath(homeDir))
	if settingsMap == nil {
		return nil
	}
	value, ok := settingsMap[EnabledPluginsKey]
	if !ok {
		return nil
	}
	configured, valid := parseEnabledIds(value)
	if !valid {
		return nil
	}
	util.GetLogger().Debug("Plugins restricted by settings", map[string]any{"enabledPlugins": configured})
	return configured
}

// PluginEnablementApplication 是启用判定投影到已加载插件的接线结果。
type PluginEnablementApplication struct {
	Plugins               []LoadedPlugin
	DisabledPlugins       []string
	UnknownEnabledPlugins []string
}

// ApplyPluginEnablement 是加载器使用的接线：哪些插件可加载、哪些被跳过。
func ApplyPluginEnablement(installed []LoadedPlugin) PluginEnablementApplication {
	entries := make([]InstalledPluginEntry, len(installed))
	for i, plugin := range installed {
		entries[i] = InstalledPluginEntry{Name: plugin.Name, DefaultEnabled: plugin.Manifest.DefaultEnabled}
	}
	enablement := ResolvePluginEnablement(entries, ConfiguredEnabledPlugins("", ""))
	allowed := make(map[string]struct{}, len(enablement.Enabled))
	for _, name := range enablement.Enabled {
		allowed[name] = struct{}{}
	}
	plugins := make([]LoadedPlugin, 0, len(installed))
	for _, plugin := range installed {
		if _, ok := allowed[plugin.Name]; ok {
			plugins = append(plugins, plugin)
		}
	}
	return PluginEnablementApplication{
		Plugins:               plugins,
		DisabledPlugins:       enablement.Disabled,
		UnknownEnabledPlugins: enablement.Unknown,
	}
}
