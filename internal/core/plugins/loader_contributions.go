// 插件贡献扫描：hooks、命令、agents、skills、MCP 服务器。
// 所有清单里给出的相对路径都锚定到插件目录内，禁止逃逸到插件目录之外。
//
// 来源：core/plugins/loaderContributions.ts
package plugins

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/hooks"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// PluginHooks 是插件贡献的 hooks 配置与总开关。
type PluginHooks struct {
	Config   hooks.HooksConfig `json:"config"`
	Disabled bool              `json:"disabled"`
}

// PluginCommands 是插件贡献的命令。
type PluginCommands struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	// Content 是命令 markdown 文件正文（没有文件时为空）。
	Content string `json:"content,omitempty"`
}

// PluginAgents 是插件贡献的 agent。
type PluginAgents struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Content     string `json:"content"`
}

// PluginSkills 是插件贡献的技能。
type PluginSkills struct {
	Name             string `json:"name"`
	Description      string `json:"description"`
	Path             string `json:"path"`
	Group            string `json:"group,omitempty"`
	GroupDescription string `json:"groupDescription,omitempty"`
}

// PluginMcpServers 是插件贡献的 MCP 服务器集合。
type PluginMcpServers struct {
	Servers map[string]any `json:"servers"`
}

var (
	skillNamePattern        = regexp.MustCompile(`(?m)^name:\s*(.+)$`)
	skillDescriptionPattern = regexp.MustCompile(`(?m)^description:\s*(.+)$`)
)

// ReadJSON 读取并解析 JSON 文件；缺失返回 nil，失败记日志并返回 nil。
func ReadJSON[T any](filePath string) *T {
	raw, err := os.ReadFile(filePath)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		util.GetLogger().Warn(fmt.Sprintf("Failed to read %s", filePath), map[string]any{"error": err.Error()})
		return nil
	}
	var value T
	if err := json.Unmarshal(raw, &value); err != nil {
		util.GetLogger().Warn(fmt.Sprintf("Failed to read %s", filePath), map[string]any{"error": err.Error()})
		return nil
	}
	return &value
}

// ExpandListField 把字符串或字符串数组字段统一为字符串列表。
func ExpandListField(value any) []string {
	switch typed := value.(type) {
	case string:
		return []string{typed}
	case []string:
		return append([]string(nil), typed...)
	case []any:
		out := make([]string, 0, len(typed))
		for _, item := range typed {
			if text, ok := item.(string); ok {
				out = append(out, text)
			}
		}
		return out
	default:
		return []string{}
	}
}

// ResolvePluginPath 解析插件内的相对路径（绝对路径原样返回）。
func ResolvePluginPath(plugin LoadedPlugin, entry string) string {
	if filepath.IsAbs(entry) {
		return entry
	}
	return filepath.Join(plugin.Path, strings.TrimPrefix(entry, "./"))
}

// ResolveContainedPluginPath 把清单条目解析到插件根目录内的路径；
// 逃出根目录或绝对路径一律拒绝：已安装插件的内容不得读取自身目录之外的文件。
func ResolveContainedPluginPath(plugin LoadedPlugin, entry string) (string, bool) {
	root, err := filepath.Abs(plugin.Path)
	if err != nil {
		root = plugin.Path
	}
	var target string
	cleaned := strings.TrimPrefix(entry, "./")
	if filepath.IsAbs(cleaned) {
		target, err = filepath.Abs(cleaned)
		if err != nil {
			target = cleaned
		}
	} else {
		target, err = filepath.Abs(filepath.Join(root, cleaned))
		if err != nil {
			target = filepath.Join(root, cleaned)
		}
	}
	if target != root && !strings.HasPrefix(target, root+string(filepath.Separator)) {
		util.GetLogger().Warn("Plugin path escapes the plugin directory: " + entry)
		return "", false
	}
	return target, true
}

// SubstituteVariablesDeep 对嵌套配置逐字符串做插件变量替换。
func SubstituteVariablesDeep(value map[string]any, plugin LoadedPlugin) map[string]any {
	result, _ := SubstitutePluginVariablesDeep(value, plugin).(map[string]any)
	return result
}

// substituteHandlerVariables 解析 hook 处理器引用的插件变量。
// 运行器没有插件绑定，因此根目录与数据目录必须在这里预先写进字符串，
// 与命令和 agent 在加载时替换的方式一致。
func substituteHandlerVariables(handler hooks.HookHandler, plugin LoadedPlugin) hooks.HookHandler {
	switch handler.Type {
	case "command":
		handler.Command = SubstitutePluginVariables(handler.Command, plugin)
	case "prompt", "agent":
		handler.Prompt = SubstitutePluginVariables(handler.Prompt, plugin)
	case "http":
		handler.URL = SubstitutePluginVariables(handler.URL, plugin)
	}
	return handler
}

// parseHookGroups 把任意 JSON 形状的 hooks 对象转成按事件分组的配置，
// 非数组分组与 TS 一样被跳过。
func parseHookGroups(raw any) map[string][]hooks.HookMatcherGroup {
	record, ok := raw.(map[string]any)
	if !ok {
		return nil
	}
	out := map[string][]hooks.HookMatcherGroup{}
	for event, value := range record {
		list, ok := value.([]any)
		if !ok {
			continue
		}
		encoded, err := json.Marshal(list)
		if err != nil {
			continue
		}
		var groups []hooks.HookMatcherGroup
		if err := json.Unmarshal(encoded, &groups); err != nil {
			continue
		}
		out[event] = groups
	}
	return out
}

// LoadPluginHooks 加载插件贡献的 hooks：hooks/hooks.json 与清单里的内联或文件引用
// 声明都会合并，与 Claude Code 一致。
func LoadPluginHooks(plugins []LoadedPlugin) PluginHooks {
	config := hooks.HooksConfig{}
	disabled := false
	merge := func(incoming map[string][]hooks.HookMatcherGroup, plugin LoadedPlugin) {
		for event, groups := range incoming {
			resolved := make([]hooks.HookMatcherGroup, len(groups))
			for i, group := range groups {
				handlers := make([]hooks.HookHandler, len(group.Hooks))
				for j, handler := range group.Hooks {
					handlers[j] = substituteHandlerVariables(handler, plugin)
				}
				group.Hooks = handlers
				resolved[i] = group
			}
			config[event] = append(config[event], resolved...)
		}
	}
	for _, plugin := range plugins {
		hooksFile := filepath.Join(plugin.Path, "hooks", "hooks.json")
		if fileConfig := ReadJSON[map[string]any](hooksFile); fileConfig != nil {
			if hooksValue, ok := (*fileConfig)["hooks"]; ok {
				merge(parseHookGroups(hooksValue), plugin)
			}
			if disableAll, ok := (*fileConfig)["disableAllHooks"].(bool); ok && disableAll {
				disabled = true
			}
		}
		manifestHooks := plugin.Manifest.Hooks
		if text, ok := manifestHooks.(string); ok {
			resolved, ok := ResolveContainedPluginPath(plugin, text)
			if ok {
				if fromFile := ReadJSON[map[string]any](resolved); fromFile != nil {
					if hooksValue, ok := (*fromFile)["hooks"]; ok {
						merge(parseHookGroups(hooksValue), plugin)
					}
				}
			}
		} else if record, ok := manifestHooks.(map[string]any); ok {
			if hooksValue, ok := record["hooks"]; ok {
				merge(parseHookGroups(hooksValue), plugin)
			}
		}
	}
	return PluginHooks{Config: config, Disabled: disabled}
}

// sortedMarkdownFiles 按文件名排序的 markdown 文件：目录顺序不是清单顺序，
// 而这两个列表都会进入模型——顺序随目录变化的列表无法保持前缀缓存，
// 首次匹配查找也可能每次启动选中不同文件。排序让结果是已安装文件的纯函数。
func sortedMarkdownFiles(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return []string{}
	}
	files := make([]string, 0, len(entries))
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".md") {
			files = append(files, entry.Name())
		}
	}
	sort.Strings(files)
	return files
}

// resolveContributionDir 把清单条目解析到插件目录内，逃逸的条目跳过并警告。
func resolveContributionDir(plugin LoadedPlugin, entry string) (string, bool) {
	if filepath.IsAbs(entry) {
		return entry, true
	}
	root, err := filepath.Abs(plugin.Path)
	if err != nil {
		root = plugin.Path
	}
	dir, err := filepath.Abs(filepath.Join(root, strings.TrimPrefix(entry, "./")))
	if err != nil {
		dir = filepath.Join(root, strings.TrimPrefix(entry, "./"))
	}
	if dir != root && !strings.HasPrefix(dir, root+string(filepath.Separator)) {
		util.GetLogger().Warn("Plugin contribution entry escapes the plugin directory: " + entry)
		return "", false
	}
	return dir, true
}

func contributionDirs(plugin LoadedPlugin, field any, defaultDir string) []string {
	declared := ExpandListField(field)
	if len(declared) > 0 {
		return declared
	}
	return []string{filepath.Join(plugin.Path, defaultDir)}
}

// LoadPluginCommands 加载插件命令 markdown；重名命令只保留第一个。
func LoadPluginCommands(plugins []LoadedPlugin) []PluginCommands {
	commands := make([]PluginCommands, 0)
	taken := map[string]struct{}{}
	for _, plugin := range plugins {
		for _, entry := range contributionDirs(plugin, plugin.Manifest.Commands, "commands") {
			dir, ok := resolveContributionDir(plugin, entry)
			if !ok {
				continue
			}
			if info, err := os.Stat(dir); err != nil || !info.IsDir() {
				continue
			}
			for _, file := range sortedMarkdownFiles(dir) {
				fullPath := filepath.Join(dir, file)
				name := plugin.Name + ":" + strings.TrimSuffix(file, ".md")
				if _, exists := taken[name]; exists {
					util.GetLogger().Warn(fmt.Sprintf("Duplicate plugin command %s at %s: keeping the first", name, fullPath))
					continue
				}
				content, err := os.ReadFile(fullPath)
				if err != nil {
					util.GetLogger().Warn(fmt.Sprintf("Failed to read plugin command %s", fullPath), map[string]any{"error": err.Error()})
					continue
				}
				taken[name] = struct{}{}
				description := plugin.Description
				if description == "" {
					description = "Plugin " + plugin.Name
				}
				commands = append(commands, PluginCommands{
					Name:        name,
					Description: description,
					Content:     SubstitutePluginVariables(string(content), plugin),
				})
			}
		}
	}
	return commands
}

// LoadPluginAgents 加载插件 agent markdown；名字带插件前缀，避免跨插件重名依赖安装顺序。
func LoadPluginAgents(plugins []LoadedPlugin) []PluginAgents {
	agents := make([]PluginAgents, 0)
	taken := map[string]struct{}{}
	for _, plugin := range plugins {
		for _, entry := range contributionDirs(plugin, plugin.Manifest.Agents, "agents") {
			dir, ok := resolveContributionDir(plugin, entry)
			if !ok {
				continue
			}
			if info, err := os.Stat(dir); err != nil || !info.IsDir() {
				continue
			}
			for _, file := range sortedMarkdownFiles(dir) {
				fullPath := filepath.Join(dir, file)
				name := plugin.Name + ":" + strings.TrimSuffix(file, ".md")
				if _, exists := taken[name]; exists {
					util.GetLogger().Warn(fmt.Sprintf("Duplicate plugin agent %s at %s: keeping the first", name, fullPath))
					continue
				}
				content, err := os.ReadFile(fullPath)
				if err != nil {
					util.GetLogger().Warn(fmt.Sprintf("Failed to read plugin agent %s", fullPath), map[string]any{"error": err.Error()})
					continue
				}
				taken[name] = struct{}{}
				agents = append(agents, PluginAgents{
					Name:        name,
					Description: plugin.Description,
					Content:     SubstitutePluginVariables(string(content), plugin),
				})
			}
		}
	}
	return agents
}

// findSkillFiles 找技能文件：Claude Code 把每个技能放在自己的子目录里，
// 但清单也可以直接指向只含一个 SKILL.md 的目录，两种形状都接受。
func findSkillFiles(dir string) []string {
	found := make([]string, 0)
	direct := filepath.Join(dir, "SKILL.md")
	if _, err := os.Stat(direct); err == nil {
		found = append(found, direct)
	}
	for _, entry := range safePluginSubdirs(dir) {
		nested := filepath.Join(dir, entry, "SKILL.md")
		if _, err := os.Stat(nested); err == nil {
			found = append(found, nested)
		}
	}
	return found
}

func safePluginSubdirs(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return []string{}
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		info, err := os.Stat(filepath.Join(dir, entry.Name()))
		if err == nil && info.IsDir() {
			names = append(names, entry.Name())
		}
	}
	sort.Strings(names)
	return names
}

// LoadPluginSkills 加载插件技能：name/description 取 SKILL.md 的 frontmatter 行。
func LoadPluginSkills(plugins []LoadedPlugin) []PluginSkills {
	skills := make([]PluginSkills, 0)
	for _, plugin := range plugins {
		for _, entry := range contributionDirs(plugin, plugin.Manifest.Skills, "skills") {
			dir, ok := resolveContributionDir(plugin, entry)
			if !ok {
				continue
			}
			if info, err := os.Stat(dir); err != nil || !info.IsDir() {
				continue
			}
			for _, fullPath := range findSkillFiles(dir) {
				content, err := os.ReadFile(fullPath)
				if err != nil {
					util.GetLogger().Warn(fmt.Sprintf("Failed to read plugin skill %s", fullPath), map[string]any{"error": err.Error()})
					continue
				}
				text := string(content)
				name := filepath.Base(dir)
				if match := skillNamePattern.FindStringSubmatch(text); match != nil {
					if trimmed := strings.TrimSpace(match[1]); trimmed != "" {
						name = trimmed
					}
				}
				description := ""
				if match := skillDescriptionPattern.FindStringSubmatch(text); match != nil {
					description = strings.TrimSpace(match[1])
				}
				groupDescription := strings.TrimSpace(plugin.Description)
				if groupDescription == "" {
					groupDescription = "Skills from the " + plugin.Name + " plugin"
				}
				skills = append(skills, PluginSkills{
					Name:             name,
					Description:      description,
					Path:             fullPath,
					Group:            plugin.Name,
					GroupDescription: groupDescription,
				})
			}
		}
	}
	return skills
}

func isObjectValue(value any) bool {
	switch value.(type) {
	case map[string]any, []any:
		return true
	default:
		return false
	}
}

// LoadPluginMcpServers 读取插件声明的 MCP 服务器，键统一为 "<plugin>-<name>"。
func LoadPluginMcpServers(plugins []LoadedPlugin) map[string]any {
	servers := map[string]any{}
	for _, plugin := range plugins {
		mcp := plugin.Manifest.McpServers
		if mcp == nil {
			continue
		}
		var resolved map[string]any
		if text, ok := mcp.(string); ok {
			if parsed := ReadJSON[map[string]any](filepath.Join(plugin.Path, strings.TrimPrefix(text, "./"))); parsed != nil {
				resolved = *parsed
			}
		} else {
			resolved, _ = mcp.(map[string]any)
		}
		if resolved == nil {
			continue
		}
		if inner, ok := resolved["mcpServers"].(map[string]any); ok {
			resolved = inner
		}
		for name, serverConfig := range resolved {
			if !isObjectValue(serverConfig) {
				continue
			}
			servers[plugin.Name+"-"+name] = SubstitutePluginVariablesDeep(serverConfig, plugin)
		}
	}
	return servers
}
