// 插件输出风格与语言服务器声明：解析 output-styles markdown 与 lspServers，
// 并对插件声明里的变量做替换。
//
// 来源：core/plugins/loaderOutputStyles.ts
package plugins

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/util"
	configmarkdown "github.com/linanwanttodo/TNT/internal/packages/config_yaml/markdown"
)

// PluginOutputStyle 是一个插件输出风格。
type PluginOutputStyle struct {
	// Name 命名空间为 "plugin:style"，与命令和 agent 保持一致。
	Name        string `json:"name"`
	Plugin      string `json:"plugin"`
	Description string `json:"description"`
	// Prompt 是风格文件的 markdown 正文，作为系统消息的一部分发送。
	Prompt string `json:"prompt"`
	// ForceForPlugin 为 true 时插件一启用就应用，无需用户选择。
	ForceForPlugin *bool `json:"forceForPlugin,omitempty"`
}

// PluginLspServer 是一个插件贡献的语言服务器。
type PluginLspServer struct {
	// Name 命名空间为 "plugin-server"，两个插件不会撞名。
	Name   string         `json:"name"`
	Plugin string         `json:"plugin"`
	Config map[string]any `json:"config"`
}

const (
	defaultOutputStyleDir = "output-styles"
	maxOutputStyleDepth   = 4
)

func collectMarkdownFiles(dir string, depth int) []string {
	if depth > maxOutputStyleDepth {
		return []string{}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return []string{}
	}
	files := make([]string, 0)
	for _, entry := range entries {
		fullPath := filepath.Join(dir, entry.Name())
		if entry.IsDir() {
			files = append(files, collectMarkdownFiles(fullPath, depth+1)...)
		} else if entry.Type().IsRegular() && strings.HasSuffix(entry.Name(), ".md") {
			files = append(files, fullPath)
		}
	}
	return files
}

// resolveMarkdownTargets 清单条目可以指向单个 markdown 文件或目录。
func resolveMarkdownTargets(target string) []string {
	info, err := os.Stat(target)
	if err != nil {
		return []string{}
	}
	if info.IsDir() {
		return collectMarkdownFiles(target, 0)
	}
	if strings.HasSuffix(target, ".md") {
		return []string{target}
	}
	return []string{}
}

func parseForceFlag(value any) *bool {
	switch typed := value.(type) {
	case bool:
		result := typed
		return &result
	case string:
		if typed == "true" {
			result := true
			return &result
		}
		if typed == "false" {
			result := false
			return &result
		}
	}
	return nil
}

func loadOutputStyleFile(filePath string, plugin LoadedPlugin) *PluginOutputStyle {
	content, err := os.ReadFile(filePath)
	if err != nil {
		util.GetLogger().Warn(fmt.Sprintf("Failed to read plugin output style %s", filePath), map[string]any{"error": err.Error()})
		return nil
	}
	frontmatter, markdown := configmarkdown.ParseMarkdownRule(string(content))
	baseName := strings.TrimSuffix(filepath.Base(filePath), ".md")
	if declared, ok := frontmatter["name"].(string); ok {
		if trimmed := strings.TrimSpace(declared); trimmed != "" {
			baseName = trimmed
		}
	}
	prompt := SubstitutePluginVariables(strings.TrimSpace(markdown), plugin)
	if prompt == "" {
		return nil
	}
	description := "Output style from " + plugin.Name
	if declared, ok := frontmatter["description"].(string); ok {
		description = declared
	}
	return &PluginOutputStyle{
		Name:           plugin.Name + ":" + baseName,
		Plugin:         plugin.Name,
		Description:    description,
		Prompt:         prompt,
		ForceForPlugin: parseForceFlag(frontmatter["force-for-plugin"]),
	}
}

// LoadPluginOutputStyles 加载插件输出风格。清单里的 outputStyles 会替换默认的
// output-styles/ 扫描，只有字段缺失才回退到默认目录，显式空列表则抑制扫描。
func LoadPluginOutputStyles(plugins []LoadedPlugin) []PluginOutputStyle {
	styles := make([]PluginOutputStyle, 0)
	seen := map[string]struct{}{}
	for _, plugin := range plugins {
		declared := plugin.Manifest.OutputStyles
		var entries []string
		if declared == nil {
			entries = []string{defaultOutputStyleDir}
		} else {
			entries = ExpandListField(declared)
		}
		for _, entry := range entries {
			target, ok := ResolveContainedPluginPath(plugin, entry)
			if !ok {
				continue
			}
			for _, filePath := range resolveMarkdownTargets(target) {
				style := loadOutputStyleFile(filePath, plugin)
				if style == nil {
					continue
				}
				if _, exists := seen[style.Name]; exists {
					continue
				}
				seen[style.Name] = struct{}{}
				styles = append(styles, *style)
			}
		}
	}
	return styles
}

// SelectForcedOutputStyle 选择插件强制指定的输出风格；
// 多个插件强制时第一个生效（发现顺序确定，因此结果确定）。
func SelectForcedOutputStyle(styles []PluginOutputStyle) *PluginOutputStyle {
	forced := make([]PluginOutputStyle, 0)
	for _, style := range styles {
		if style.ForceForPlugin != nil && *style.ForceForPlugin {
			forced = append(forced, style)
		}
	}
	if len(forced) == 0 {
		return nil
	}
	if len(forced) > 1 {
		util.GetLogger().Warn("Multiple plugins force an output style; using " + forced[0].Name)
	}
	chosen := forced[0]
	return &chosen
}

// LoadPluginLspServers 加载插件声明的语言服务器（内联条目或配置文件的路径）。
func LoadPluginLspServers(plugins []LoadedPlugin) []PluginLspServer {
	servers := make([]PluginLspServer, 0)
	for _, plugin := range plugins {
		declared := plugin.Manifest.LspServers
		if declared == nil {
			continue
		}
		entries := make([]any, 0)
		if list, ok := declared.([]any); ok {
			entries = list
		} else if list, ok := declared.([]string); ok {
			for _, item := range list {
				entries = append(entries, item)
			}
		} else {
			entries = append(entries, declared)
		}
		for _, entry := range entries {
			var resolved map[string]any
			if text, ok := entry.(string); ok {
				if text == "" {
					continue
				}
				if parsed := ReadJSON[map[string]any](ResolvePluginPath(plugin, text)); parsed != nil {
					resolved = *parsed
				}
			} else if record, ok := entry.(map[string]any); ok {
				resolved = record
			}
			if resolved == nil {
				continue
			}
			names := make([]string, 0, len(resolved))
			for name := range resolved {
				names = append(names, name)
			}
			sort.Strings(names)
			for _, name := range names {
				config, ok := resolved[name].(map[string]any)
				if !ok {
					continue
				}
				servers = append(servers, PluginLspServer{
					Name:   plugin.Name + "-" + name,
					Plugin: plugin.Name,
					Config: SubstituteVariablesDeep(config, plugin),
				})
			}
		}
	}
	return servers
}
