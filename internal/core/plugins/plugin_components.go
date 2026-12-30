// 读取单个已安装插件的实际贡献（命令、agent、技能、MCP、hook 事件名）与
// 基于真实文件的上下文开销估算；供 CLI 浏览器与编辑器插件页共用。
//
// 来源：core/plugins/pluginComponents.ts
package plugins

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// PluginComponents 是一个插件实际贡献的能力名称。
type PluginComponents struct {
	Commands   []string `json:"commands"`
	Agents     []string `json:"agents"`
	Skills     []string `json:"skills"`
	McpServers []string `json:"mcpServers"`
	// Hooks 是插件注册的 hook 事件名（PreToolUse、Stop 等）。
	Hooks []string `json:"hooks"`
}

// PluginTokenEstimate 是基于文件的上下文开销估算（字符数 / 4）。
type PluginTokenEstimate struct {
	Tokens int `json:"tokens"`
	Chars  int `json:"chars"`
}

const maxContributionFileBytes = 1024 * 1024

var skillNameLinePattern = regexp.MustCompile(`(?m)^name:\s*(.+)$`)

func readMarkdownNames(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return []string{}
	}
	names := make([]string, 0)
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".md") {
			names = append(names, strings.TrimSuffix(entry.Name(), ".md"))
		}
	}
	sort.Strings(names)
	return names
}

func safeSubdirectories(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return []string{}
	}
	names := make([]string, 0)
	for _, entry := range entries {
		info, err := os.Stat(filepath.Join(dir, entry.Name()))
		if err == nil && info.IsDir() {
			names = append(names, entry.Name())
		}
	}
	sort.Strings(names)
	return names
}

func readSkillName(file, fallback string) string {
	raw, err := os.ReadFile(file)
	if err != nil {
		return fallback
	}
	if match := skillNameLinePattern.FindStringSubmatch(string(raw)); match != nil {
		if trimmed := strings.TrimSpace(match[1]); trimmed != "" {
			return trimmed
		}
	}
	return fallback
}

func readSkillNames(dir string) []string {
	names := make([]string, 0)
	direct := filepath.Join(dir, "SKILL.md")
	if _, err := os.Stat(direct); err == nil {
		names = append(names, readSkillName(direct, filepath.Base(dir)))
	}
	for _, entry := range safeSubdirectories(dir) {
		nested := filepath.Join(dir, entry, "SKILL.md")
		if _, err := os.Stat(nested); err == nil {
			names = append(names, readSkillName(nested, entry))
		}
	}
	return names
}

func contributionDirectories(plugin LoadedPlugin, field any, fallback string) []string {
	declared := ExpandListField(field)
	entries := declared
	if len(entries) == 0 {
		entries = []string{fallback}
	}
	dirs := make([]string, 0, len(entries))
	for _, entry := range entries {
		if filepath.IsAbs(entry) {
			dirs = append(dirs, entry)
		} else if absolute, err := filepath.Abs(filepath.Join(plugin.Path, entry)); err == nil {
			dirs = append(dirs, absolute)
		} else {
			dirs = append(dirs, filepath.Join(plugin.Path, entry))
		}
	}
	return dirs
}

func readMcpServerNames(plugin LoadedPlugin) []string {
	value := plugin.Manifest.McpServers
	if value == nil {
		return []string{}
	}
	if text, ok := value.(string); ok {
		if text == "" {
			return []string{}
		}
		raw, err := os.ReadFile(filepath.Join(plugin.Path, text))
		if err != nil {
			return []string{}
		}
		var parsed any
		if err := json.Unmarshal(raw, &parsed); err != nil {
			return []string{}
		}
		record, ok := parsed.(map[string]any)
		if !ok {
			return []string{}
		}
		servers := record
		if wrapped, ok := record["mcpServers"].(map[string]any); ok {
			servers = wrapped
		}
		names := make([]string, 0, len(servers))
		for name := range servers {
			names = append(names, name)
		}
		sort.Strings(names)
		return names
	}
	if record, ok := value.(map[string]any); ok {
		names := make([]string, 0, len(record))
		for name := range record {
			names = append(names, name)
		}
		sort.Strings(names)
		return names
	}
	return []string{}
}

// readHookEvents 读取加载器合并的两个声明位置：hooks/hooks.json 与清单里的
// 内联或文件引用 hooks。
func readHookEvents(plugin LoadedPlugin) []string {
	events := map[string]struct{}{}
	collect := func(value any) {
		record, ok := value.(map[string]any)
		if !ok {
			return
		}
		hooksValue := record
		if wrapped, ok := record["hooks"].(map[string]any); ok {
			hooksValue = wrapped
		}
		for event, groups := range hooksValue {
			if list, ok := groups.([]any); ok && len(list) > 0 {
				events[event] = struct{}{}
			}
		}
	}
	if raw, err := os.ReadFile(filepath.Join(plugin.Path, "hooks", "hooks.json")); err == nil {
		var parsed any
		if json.Unmarshal(raw, &parsed) == nil {
			collect(parsed)
		}
	}
	declared := plugin.Manifest.Hooks
	if text, ok := declared.(string); ok {
		if raw, err := os.ReadFile(filepath.Join(plugin.Path, text)); err == nil {
			var parsed any
			if json.Unmarshal(raw, &parsed) == nil {
				collect(parsed)
			}
		}
	} else if declared != nil {
		collect(declared)
	}
	names := make([]string, 0, len(events))
	for event := range events {
		names = append(names, event)
	}
	sort.Strings(names)
	return names
}

// ComponentsFor 返回一个插件从自身目录树读出的贡献名称。
func ComponentsFor(plugin LoadedPlugin) PluginComponents {
	flatten := func(dirs []string, reader func(string) []string) []string {
		out := make([]string, 0)
		for _, dir := range dirs {
			out = append(out, reader(dir)...)
		}
		return out
	}
	return PluginComponents{
		Commands:   flatten(contributionDirectories(plugin, plugin.Manifest.Commands, "commands"), readMarkdownNames),
		Agents:     flatten(contributionDirectories(plugin, plugin.Manifest.Agents, "agents"), readMarkdownNames),
		Skills:     flatten(contributionDirectories(plugin, plugin.Manifest.Skills, "skills"), readSkillNames),
		McpServers: readMcpServerNames(plugin),
		Hooks:      readHookEvents(plugin),
	}
}

// HasComponents 报告插件是否声明了任何贡献。
func HasComponents(components PluginComponents) bool {
	return len(components.Commands) > 0 ||
		len(components.Agents) > 0 ||
		len(components.Skills) > 0 ||
		len(components.McpServers) > 0 ||
		len(components.Hooks) > 0
}

// utf16Length 与 JS 的 string.length 一致（按 UTF-16 码元计数）。
func utf16Length(text string) int {
	length := 0
	for _, char := range text {
		if char > 0xFFFF {
			length += 2
		} else {
			length++
		}
	}
	return length
}

func markdownChars(dir string) int {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	total := 0
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".md") {
			continue
		}
		file := filepath.Join(dir, entry.Name())
		info, err := os.Stat(file)
		if err != nil || !info.Mode().IsRegular() || info.Size() > maxContributionFileBytes {
			continue
		}
		raw, err := os.ReadFile(file)
		if err != nil {
			continue
		}
		total += utf16Length(string(raw))
	}
	return total
}

func skillChars(dir string) int {
	total := 0
	files := []string{filepath.Join(dir, "SKILL.md")}
	for _, entry := range safeSubdirectories(dir) {
		files = append(files, filepath.Join(dir, entry, "SKILL.md"))
	}
	for _, file := range files {
		info, err := os.Stat(file)
		if err != nil || !info.Mode().IsRegular() || info.Size() > maxContributionFileBytes {
			continue
		}
		raw, err := os.ReadFile(file)
		if err != nil {
			continue
		}
		total += utf16Length(string(raw))
	}
	return total
}

// EstimatePluginTokens 用真实贡献文件估算上下文开销（字符数 / 4）。
// 正文按需加载，因此这是上限风格的估算而不是每轮收费；没有可测内容时返回 nil，
// 而不是展示一个编造的 0。
func EstimatePluginTokens(plugin LoadedPlugin) *PluginTokenEstimate {
	chars := 0
	for _, dir := range contributionDirectories(plugin, plugin.Manifest.Commands, "commands") {
		chars += markdownChars(dir)
	}
	for _, dir := range contributionDirectories(plugin, plugin.Manifest.Agents, "agents") {
		chars += markdownChars(dir)
	}
	for _, dir := range contributionDirectories(plugin, plugin.Manifest.Skills, "skills") {
		chars += skillChars(dir)
	}
	if chars == 0 {
		return nil
	}
	return &PluginTokenEstimate{Tokens: (chars + 3) / 4, Chars: chars}
}
