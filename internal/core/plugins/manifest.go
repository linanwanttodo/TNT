// 插件清单（plugin.json）解析与加载：读取目录形式的 Claude Code 插件清单，
// 发现缓存目录中的已安装插件，并对 ${CLAUDE_PLUGIN_ROOT}/${CLAUDE_PLUGIN_DATA} 做变量替换。
//
// 来源：core/plugins/manifest.ts
package plugins

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// PluginAuthor 是插件清单里的作者信息。
type PluginAuthor struct {
	Name  string `json:"name,omitempty"`
	Email string `json:"email,omitempty"`
	URL   string `json:"url,omitempty"`
}

// PluginCommand 是插件清单声明的命令描述。
type PluginCommand struct {
	Name         string `json:"name"`
	Description  string `json:"description,omitempty"`
	ArgumentHint string `json:"argumentHint,omitempty"`
}

// PluginManifest 是 TNT 能消费的 Claude Code 插件清单子集；未知字段忽略。
type PluginManifest struct {
	Name           string         `json:"name"`
	Version        string         `json:"version,omitempty"`
	Description    string         `json:"description,omitempty"`
	Author         *PluginAuthor  `json:"author,omitempty"`
	Homepage       string         `json:"homepage,omitempty"`
	Repository     string         `json:"repository,omitempty"`
	License        string         `json:"license,omitempty"`
	Keywords       []string       `json:"keywords,omitempty"`
	Commands       any            `json:"commands,omitempty"`
	Agents         any            `json:"agents,omitempty"`
	Skills         any            `json:"skills,omitempty"`
	Hooks          any            `json:"hooks,omitempty"`
	McpServers     any            `json:"mcpServers,omitempty"`
	OutputStyles   any            `json:"outputStyles,omitempty"`
	LspServers     any            `json:"lspServers,omitempty"`
	Settings       map[string]any `json:"settings,omitempty"`
	DefaultEnabled *bool          `json:"defaultEnabled,omitempty"`
}

// LoadedPlugin 是一个已加载的插件。
type LoadedPlugin struct {
	// ID 是稳定标识：已知市场时是 "name@marketplace"，否则是裸 name。
	ID          string         `json:"id"`
	Name        string         `json:"name"`
	Path        string         `json:"path"`
	Version     string         `json:"version,omitempty"`
	Description string         `json:"description,omitempty"`
	Manifest    PluginManifest `json:"manifest"`
}

// SubstitutePluginVariables 替换插件脚本里可见的变量。两个变量都懒替换：
// 创建数据目录有副作用，未引用它的插件不应触发。
func SubstitutePluginVariables(value string, plugin LoadedPlugin) string {
	value = strings.ReplaceAll(value, "${CLAUDE_PLUGIN_ROOT}", plugin.Path)
	if strings.Contains(value, "${CLAUDE_PLUGIN_DATA}") {
		value = strings.ReplaceAll(value, "${CLAUDE_PLUGIN_DATA}", GetPluginDataDir(plugin.ID))
	}
	return value
}

// SubstitutePluginVariablesDeep 逐字符串地对嵌套配置做变量替换。
// 旧实现先 JSON.stringify 再整体替换再 parse，Windows 路径的反斜杠会让 parse 失败，
// 调用方回退拿到未替换的配置；遍历结构不存在序列化步骤，也就没有可失败的回退。
func SubstitutePluginVariablesDeep(value any, plugin LoadedPlugin) any {
	switch typed := value.(type) {
	case string:
		return SubstitutePluginVariables(typed, plugin)
	case []any:
		out := make([]any, len(typed))
		for i, item := range typed {
			out[i] = SubstitutePluginVariablesDeep(item, plugin)
		}
		return out
	case []string:
		out := make([]any, len(typed))
		for i, item := range typed {
			out[i] = SubstitutePluginVariables(item, plugin)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(typed))
		for key, item := range typed {
			out[SubstitutePluginVariables(key, plugin)] = SubstitutePluginVariablesDeep(item, plugin)
		}
		return out
	default:
		return value
	}
}

func stringValue(raw map[string]any, key string) string {
	value, _ := raw[key].(string)
	return value
}

func parsePluginAuthor(value any) *PluginAuthor {
	record, ok := value.(map[string]any)
	if !ok {
		return nil
	}
	return &PluginAuthor{
		Name:  stringValue(record, "name"),
		Email: stringValue(record, "email"),
		URL:   stringValue(record, "url"),
	}
}

func parsePluginManifest(raw map[string]any, pluginRoot, marketplace string) *LoadedPlugin {
	name := stringValue(raw, "name")
	if name == "" {
		return nil
	}
	manifest := PluginManifest{
		Name:        name,
		Version:     stringValue(raw, "version"),
		Description: stringValue(raw, "description"),
		Author:      parsePluginAuthor(raw["author"]),
		Homepage:    stringValue(raw, "homepage"),
		Repository:  stringValue(raw, "repository"),
		License:     stringValue(raw, "license"),
	}
	if keywords, ok := raw["keywords"].([]any); ok {
		for _, item := range keywords {
			if text, ok := item.(string); ok {
				manifest.Keywords = append(manifest.Keywords, text)
			}
		}
	}
	manifest.Commands = raw["commands"]
	manifest.Agents = raw["agents"]
	manifest.Skills = raw["skills"]
	manifest.Hooks = raw["hooks"]
	manifest.McpServers = raw["mcpServers"]
	manifest.OutputStyles = raw["outputStyles"]
	manifest.LspServers = raw["lspServers"]
	if settings, ok := raw["settings"].(map[string]any); ok {
		manifest.Settings = settings
	}
	if enabled, ok := raw["defaultEnabled"].(bool); ok {
		manifest.DefaultEnabled = &enabled
	}
	_, hasMcpServers := raw["mcpServers"]
	if !hasMcpServers {
		if _, err := os.Stat(filepath.Join(pluginRoot, ".mcp.json")); err == nil {
			manifest.McpServers = ".mcp.json"
		}
	}
	id := name
	if marketplace != "" {
		id = name + "@" + marketplace
	}
	return &LoadedPlugin{
		ID:          id,
		Name:        name,
		Path:        pluginRoot,
		Version:     manifest.Version,
		Description: manifest.Description,
		Manifest:    manifest,
	}
}

func parseManifestFile(filePath, pluginRoot, marketplace string) *LoadedPlugin {
	raw, err := os.ReadFile(filePath)
	if err != nil {
		return nil
	}
	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil
	}
	return parsePluginManifest(parsed, pluginRoot, marketplace)
}

// LoadPluginFromDirectory 读取直接包含 .claude-plugin/plugin.json 或 plugin.json 的插件根目录。
func LoadPluginFromDirectory(pluginRoot, marketplace string) *LoadedPlugin {
	candidates := []string{
		filepath.Join(pluginRoot, ".claude-plugin", "plugin.json"),
		filepath.Join(pluginRoot, ".zcode-plugin", "plugin.json"),
		filepath.Join(pluginRoot, "plugin.json"),
	}
	for _, candidate := range candidates {
		if _, err := os.Stat(candidate); err != nil {
			continue
		}
		if plugin := parseManifestFile(candidate, pluginRoot, marketplace); plugin != nil {
			return plugin
		}
	}
	return nil
}

// DiscoverInstalledPlugins 扫描缓存根目录下的已安装插件。
// 布局为 cache/<marketplace>/<plugin>/<version>/，按名称排序后取最新版本目录。
func DiscoverInstalledPlugins(cacheRoots []string) []LoadedPlugin {
	plugins := make([]LoadedPlugin, 0)
	seen := map[string]struct{}{}
	for _, root := range cacheRoots {
		if _, err := os.Stat(root); err != nil {
			continue
		}
		for _, marketplace := range pluginSafeReadDir(root) {
			marketplaceDir := filepath.Join(root, marketplace)
			if !pluginIsDirectory(marketplaceDir) {
				continue
			}
			for _, pluginName := range pluginSafeReadDir(marketplaceDir) {
				pluginDir := filepath.Join(marketplaceDir, pluginName)
				if !pluginIsDirectory(pluginDir) {
					continue
				}
				versions := make([]string, 0)
				for _, entry := range pluginSafeReadDir(pluginDir) {
					if pluginIsDirectory(filepath.Join(pluginDir, entry)) {
						versions = append(versions, entry)
					}
				}
				if len(versions) == 0 {
					continue
				}
				sort.Strings(versions)
				pluginRoot := filepath.Join(pluginDir, versions[len(versions)-1])
				plugin := LoadPluginFromDirectory(pluginRoot, marketplace)
				if plugin == nil {
					continue
				}
				if _, exists := seen[plugin.ID]; exists {
					continue
				}
				seen[plugin.ID] = struct{}{}
				plugins = append(plugins, *plugin)
			}
		}
	}
	return plugins
}

func pluginIsDirectory(target string) bool {
	info, err := os.Stat(target)
	return err == nil && info.IsDir()
}

func pluginSafeReadDir(target string) []string {
	entries, err := os.ReadDir(target)
	if err != nil {
		return []string{}
	}
	names := make([]string, len(entries))
	for i, entry := range entries {
		names[i] = entry.Name()
	}
	return names
}
