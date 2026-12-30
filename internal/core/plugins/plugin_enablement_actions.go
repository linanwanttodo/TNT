// 插件启用/禁用操作与插件页快照：列出已安装插件及其贡献计数，
// 通过写用户设置的 enabledPlugins 列表启用或禁用一个插件。
//
// 来源：core/plugins/pluginEnablementActions.ts
package plugins

import (
	"errors"
	"path/filepath"
	"sort"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/settings"
)

// PluginSummary 是插件页里的单个插件摘要。
type PluginSummary struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Version     string `json:"version,omitempty"`
	Description string `json:"description,omitempty"`
	// Path 是插件根绝对路径，页面可揭示或复制。
	Path       string `json:"path"`
	Enabled    bool   `json:"enabled"`
	Skills     int    `json:"skills"`
	Commands   int    `json:"commands"`
	Agents     int    `json:"agents"`
	MCPServers int    `json:"mcpServers"`
	Hooks      int    `json:"hooks"`
	// ComponentNames 是从插件自身目录树读到的贡献名称，供详情视图使用。
	ComponentNames PluginComponents `json:"componentNames"`
	// TokenEstimate 是基于真实文件的上下文开销估算，没有可测内容时缺省。
	TokenEstimate *PluginTokenEstimate `json:"tokenEstimate,omitempty"`
	Author        string               `json:"author,omitempty"`
}

// PluginContribution 是贡献列表里的一项。
type PluginContribution struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Plugin      string `json:"plugin"`
	Path        string `json:"path,omitempty"`
}

// PluginsSnapshot 是 Customize 页面需要的一切。
type PluginsSnapshot struct {
	Plugins               []PluginSummary      `json:"plugins"`
	Skills                []PluginContribution `json:"skills"`
	Commands              []PluginContribution `json:"commands"`
	Agents                []PluginContribution `json:"agents"`
	MCPServers            map[string]any       `json:"mcpServers"`
	DisabledPlugins       []string             `json:"disabledPlugins"`
	UnknownEnabledPlugins []string             `json:"unknownEnabledPlugins"`
	Marketplaces          []string             `json:"marketplaces"`
	// SettingsPath 是启用/禁用写入的用户设置文件。
	SettingsPath string `json:"settingsPath"`
	// PluginsDir 是页面可揭示的已安装插件树。
	PluginsDir string `json:"pluginsDir"`
}

// isWithin 报告 target 是否就是插件根目录或位于其下。
func isWithin(root, target string) bool {
	normalizedRoot, errRoot := filepath.Abs(root)
	if errRoot != nil {
		normalizedRoot = root
	}
	normalizedTarget, errTarget := filepath.Abs(target)
	if errTarget != nil {
		normalizedTarget = target
	}
	return normalizedTarget == normalizedRoot ||
		strings.HasPrefix(normalizedTarget, normalizedRoot+string(filepath.Separator))
}

// ListInstalledPlugins 返回已安装插件与各自贡献。禁用插件也包含在内，页面可以展示
// 已安装但未加载的插件；贡献列表只包含已启用插件，与运行时一致。
func ListInstalledPlugins(cwd string) (PluginsSnapshot, error) {
	loaded := LoadAllPlugins()
	installed := DiscoverInstalledPlugins(GetPluginSearchRoots())
	enabledIDs := make(map[string]struct{}, len(loaded.Plugins))
	for _, plugin := range loaded.Plugins {
		enabledIDs[plugin.ID] = struct{}{}
	}
	ownerOfPath := func(target string) string {
		for _, plugin := range installed {
			if isWithin(plugin.Path, target) {
				return plugin.Name
			}
		}
		return ""
	}

	plugins := make([]PluginSummary, 0, len(installed))
	for _, plugin := range installed {
		componentNames := ComponentsFor(plugin)
		skills := 0
		for _, skill := range loaded.Skills {
			if isWithin(plugin.Path, skill.Path) {
				skills++
			}
		}
		commands := 0
		for _, command := range loaded.Commands {
			if strings.HasPrefix(command.Name, plugin.Name+":") {
				commands++
			}
		}
		agents := 0
		for _, agent := range loaded.Agents {
			if strings.HasPrefix(agent.Name, plugin.Name+":") {
				agents++
			}
		}
		_, enabled := enabledIDs[plugin.ID]
		author := ""
		if plugin.Manifest.Author != nil {
			author = plugin.Manifest.Author.Name
		}
		plugins = append(plugins, PluginSummary{
			ID:             plugin.ID,
			Name:           plugin.Name,
			Version:        plugin.Version,
			Description:    plugin.Description,
			Path:           plugin.Path,
			Enabled:        enabled,
			Skills:         skills,
			Commands:       commands,
			Agents:         agents,
			MCPServers:     len(componentNames.McpServers),
			Hooks:          len(componentNames.Hooks),
			ComponentNames: componentNames,
			TokenEstimate:  EstimatePluginTokens(plugin),
			Author:         author,
		})
	}
	sort.SliceStable(plugins, func(i, j int) bool {
		if plugins[i].Enabled != plugins[j].Enabled {
			return plugins[i].Enabled
		}
		return plugins[i].Name < plugins[j].Name
	})

	skills := make([]PluginContribution, 0, len(loaded.Skills))
	for _, skill := range loaded.Skills {
		skills = append(skills, PluginContribution{
			Name:        skill.Name,
			Description: skill.Description,
			Plugin:      ownerOfPath(skill.Path),
			Path:        skill.Path,
		})
	}
	commands := make([]PluginContribution, 0, len(loaded.Commands))
	for _, command := range loaded.Commands {
		pluginName, _, _ := strings.Cut(command.Name, ":")
		commands = append(commands, PluginContribution{
			Name:        command.Name,
			Description: command.Description,
			Plugin:      pluginName,
		})
	}
	agents := make([]PluginContribution, 0, len(loaded.Agents))
	for _, agent := range loaded.Agents {
		pluginName, _, _ := strings.Cut(agent.Name, ":")
		agents = append(agents, PluginContribution{
			Name:        agent.Name,
			Description: agent.Description,
			Plugin:      pluginName,
		})
	}
	disabledPlugins := make([]string, 0)
	for _, plugin := range installed {
		if _, ok := enabledIDs[plugin.ID]; !ok {
			disabledPlugins = append(disabledPlugins, plugin.Name)
		}
	}
	known, err := LoadKnownMarketplaces()
	if err != nil {
		return PluginsSnapshot{}, err
	}
	marketplaces := make([]string, 0, len(known))
	for name := range known {
		marketplaces = append(marketplaces, name)
	}
	sort.Strings(marketplaces)
	return PluginsSnapshot{
		Plugins:               plugins,
		Skills:                skills,
		Commands:              commands,
		Agents:                agents,
		MCPServers:            loaded.MCPServers,
		DisabledPlugins:       disabledPlugins,
		UnknownEnabledPlugins: loaded.UnknownEnabledPlugins,
		Marketplaces:          marketplaces,
		SettingsPath:          settings.GetUserSettingsPath(""),
		PluginsDir:            GetPluginsDirectory(),
	}, nil
}

// SetPluginEnabled 通过写用户的 enabledPlugins 列表启用或禁用一个已安装插件。
// 没有列表意味着全部已安装插件加载，因此禁用某个插件时先把当前集合物化；
// 禁用不会丢掉用户写进文件里的未知名字。
func SetPluginEnabled(name string, enabled bool, cwd string) (PluginsSnapshot, error) {
	installed := DiscoverInstalledPlugins(GetPluginSearchRoots())
	var target *LoadedPlugin
	for i := range installed {
		if installed[i].Name == name || installed[i].ID == name {
			target = &installed[i]
			break
		}
	}
	if target == nil {
		return PluginsSnapshot{}, errors.New(i18n.T("services.pluginNotInstalled", map[string]any{"name": name}))
	}

	configured := ConfiguredEnabledPlugins(cwd, "")
	if enabled && configured == nil {
		return ListInstalledPlugins(cwd)
	}

	// 物化运行时本来会用的列表：清单选择默认关闭的插件保持关闭，直到用户显式点名。
	current := configured
	if current == nil {
		current = make([]string, 0, len(installed))
		for _, plugin := range installed {
			if plugin.Manifest.DefaultEnabled == nil || *plugin.Manifest.DefaultEnabled {
				current = append(current, plugin.Name)
			}
		}
	}
	next := make([]string, 0, len(current)+1)
	if enabled {
		seen := map[string]struct{}{}
		for _, entry := range current {
			if _, ok := seen[entry]; ok {
				continue
			}
			seen[entry] = struct{}{}
			next = append(next, entry)
		}
		if _, ok := seen[target.Name]; !ok {
			next = append(next, target.Name)
		}
	} else {
		for _, entry := range current {
			if entry != target.Name && entry != target.ID {
				next = append(next, entry)
			}
		}
	}

	// 写出兼容的对象形式。用户显式设为 false 的条目（以及未知名字）在重写后保留：
	// 这张映射是决策记录，不只是启用集合。
	settingsPath := settings.GetUserSettingsPath("")
	rawSettings := settings.ReadSettingsFile(settingsPath)
	decisionMap := map[string]bool{}
	if rawSettings != nil {
		if raw, ok := rawSettings[EnabledPluginsKey].(map[string]any); ok {
			for id, on := range raw {
				if flag, ok := on.(bool); ok {
					decisionMap[id] = flag
				}
			}
		} else if raw, ok := rawSettings[EnabledPluginsKey].(map[string]bool); ok {
			for id, on := range raw {
				decisionMap[id] = on
			}
		}
	}
	for _, id := range next {
		decisionMap[id] = true
	}
	if !enabled {
		decisionMap[target.Name] = false
		if target.ID != target.Name {
			decisionMap[target.ID] = false
		}
	}
	if err := settings.WriteSettingsValue(settingsPath, EnabledPluginsKey, decisionMap); err != nil {
		return PluginsSnapshot{}, err
	}
	InvalidatePluginCache()
	return ListInstalledPlugins(cwd)
}
