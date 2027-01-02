// composer 补全列表的统一来源：`/` 命令与 `@` 文件、智能体、MCP 资源共用一套
// 行模型与五行的滑动窗口。
//
// TS 的导出名在本包与既有 user_input.go 的非导出副本并存，Go 侧以导出名
// （PascalCase）提供 1:1 API，避免同名冲突。
//
// 来源：extensions/cli/src/ui/suggestionSources.ts
package ui

import (
	"sort"
	"strings"

	cliutils "github.com/linanwanttodo/TNT/internal/cli/utils"
	"github.com/linanwanttodo/TNT/internal/core/subagent"
	coreutils "github.com/linanwanttodo/TNT/internal/core/utils"
)

// SuggestionKind 是补全行类型。
type SuggestionKind string

const (
	SuggestionKindCommand SuggestionKind = "command"
	SuggestionKindFile    SuggestionKind = "file"
	SuggestionKindAgent   SuggestionKind = "agent"
	SuggestionKindMCP     SuggestionKind = "mcp"
	SuggestionKindSkill   SuggestionKind = "skill"
	SuggestionKindPlugin  SuggestionKind = "plugin"
)

// SuggestionIcons 是补全条目的类型标记：命令行不带图标。
var SuggestionIcons = map[SuggestionKind]string{
	SuggestionKindCommand: "",
	SuggestionKindFile:    "+",
	SuggestionKindAgent:   "*",
	SuggestionKindMCP:     "◇",
}

// MaxVisibleSuggestions 是一次显示的行数。
const MaxVisibleSuggestions = 5

// SuggestionResultLimit 是单个来源在窗口切片前最多贡献的匹配数。
const SuggestionResultLimit = 15

// SuggestionIcon 返回某类型的图标。
func SuggestionIcon(kind SuggestionKind) string {
	return SuggestionIcons[kind]
}

// SuggestionDisplay 返回绘制用的行文本：图标、空格、标签，命令行不带图标。
func SuggestionDisplay(item SuggestionItem) string {
	icon := SuggestionIcon(SuggestionKind(item.Kind))
	if icon != "" {
		return icon + " " + item.Label
	}
	return item.Label
}

// CommandSuggestionSource 是斜杠命令的补全来源。
type CommandSuggestionSource struct {
	Name        string
	Description string
}

// CommandSuggestionItems 把斜杠命令转成补全行。
func CommandSuggestionItems(commands []CommandSuggestionSource) []SuggestionItem {
	items := make([]SuggestionItem, 0, len(commands))
	for _, command := range commands {
		items = append(items, SuggestionItem{
			Kind:        string(SuggestionKindCommand),
			Key:         "command:" + command.Name,
			Label:       "/" + command.Name,
			Description: command.Description,
			InsertText:  "/" + command.Name,
		})
	}
	return items
}

// FileSuggestionSource 是文件补全来源。
type FileSuggestionSource struct {
	Path        string
	DisplayName string
}

// FileSuggestionFromPath 返回一行文件补全；description 是所在目录（若有）。
func FileSuggestionFromPath(filePath string) SuggestionItem {
	separator := strings.LastIndex(filePath, "/")
	description := ""
	if separator != -1 {
		description = filePath[:separator]
	}
	return SuggestionItem{
		Kind:        string(SuggestionKindFile),
		Key:         "file:" + filePath,
		Label:       filePath,
		Description: description,
		InsertText:  filePath,
		FilePath:    filePath,
	}
}

func suggestionLabelLess(a, b string) bool {
	lowerA, lowerB := strings.ToLower(a), strings.ToLower(b)
	if lowerA != lowerB {
		return lowerA < lowerB
	}
	return a < b
}

// TopLevelPathItems 把路径列表拆成第一段：单独的 `@` 询问从哪里开始，
// 因此显示可进入的顶层目录与文件。
func TopLevelPathItems(files []FileSuggestionSource) []SuggestionItem {
	directories := map[string]SuggestionItem{}
	plainFiles := map[string]SuggestionItem{}

	for _, file := range files {
		segments := strings.Split(file.Path, "/")
		if len(segments) > 1 {
			directory := segments[0]
			if _, ok := directories[directory]; !ok {
				directories[directory] = SuggestionItem{
					Kind:        string(SuggestionKindFile),
					Key:         "file:" + directory + "/",
					Label:       directory + "/",
					Description: "",
					InsertText:  directory + "/",
					IsDirectory: true,
				}
			}
		} else if file.Path != "" {
			plainFiles[file.Path] = FileSuggestionFromPath(file.Path)
		}
	}

	dirItems := make([]SuggestionItem, 0, len(directories))
	for _, item := range directories {
		dirItems = append(dirItems, item)
	}
	sort.SliceStable(dirItems, func(i, j int) bool { return suggestionLabelLess(dirItems[i].Label, dirItems[j].Label) })
	fileItems := make([]SuggestionItem, 0, len(plainFiles))
	for _, item := range plainFiles {
		fileItems = append(fileItems, item)
	}
	sort.SliceStable(fileItems, func(i, j int) bool { return suggestionLabelLess(fileItems[i].Label, fileItems[j].Label) })

	out := append(dirItems, fileItems...)
	if len(out) > SuggestionResultLimit {
		out = out[:SuggestionResultLimit]
	}
	return out
}

// FilterSuggestionItems 对标签与描述做大小写不敏感过滤。
func FilterSuggestionItems(items []SuggestionItem, query string) []SuggestionItem {
	needle := strings.ToLower(query)
	if needle == "" {
		out := make([]SuggestionItem, len(items))
		copy(out, items)
		return out
	}
	out := make([]SuggestionItem, 0, len(items))
	for _, item := range items {
		if strings.Contains(strings.ToLower(item.Label+" "+item.Description), needle) {
			out = append(out, item)
		}
	}
	return out
}

// FileSuggestionItems 返回 `@` token 的文件行：空查询是顶层视图，否则按路径子串匹配。
func FileSuggestionItems(files []FileSuggestionSource, query string) []SuggestionItem {
	if query == "" {
		return TopLevelPathItems(files)
	}
	needle := strings.ToLower(query)
	matches := make([]SuggestionItem, 0)
	for _, file := range files {
		separator := strings.LastIndex(file.Path, "/")
		description := ""
		if separator != -1 {
			description = file.Path[:separator]
		}
		if strings.Contains(strings.ToLower(file.Path+" "+description), needle) {
			matches = append(matches, FileSuggestionFromPath(file.Path))
			if len(matches) >= SuggestionResultLimit {
				break
			}
		}
	}
	return matches
}

// AgentSuggestionSource 是智能体补全来源。
type AgentSuggestionSource struct {
	Name        string
	Description string
}

// AssistantModelConfig 是模型配置的最小字段子集。
type AssistantModelConfig struct {
	Name        string
	Description string
	Roles       []string
	ChatOptions *AssistantChatOptions
}

// AssistantChatOptions 是模型聊天选项。
type AssistantChatOptions struct {
	BaseSystemMessage string
}

// ModelStateForSuggestions 是推导智能体来源所需的模型状态。
type ModelStateForSuggestions struct {
	Model     any
	Assistant *AssistantStateForSuggestions
}

// AssistantStateForSuggestions 是 assistant 配置状态。
type AssistantStateForSuggestions struct {
	Models []*AssistantModelConfig
}

// AgentSourcesFromModelState 返回配置的 subagent 模型以及未被遮蔽的内置角色。
// 内置角色运行在会话模型上，只有能继承模型时才可调度。
func AgentSourcesFromModelState(state *ModelStateForSuggestions) []AgentSuggestionSource {
	sources := []AgentSuggestionSource{}
	configured := []*AssistantModelConfig{}
	if state != nil && state.Assistant != nil {
		for _, model := range state.Assistant.Models {
			if model == nil || model.Name == "" || model.ChatOptions == nil || model.ChatOptions.BaseSystemMessage == "" {
				continue
			}
			hasSubagent := false
			for _, role := range model.Roles {
				if role == "subagent" {
					hasSubagent = true
					break
				}
			}
			if hasSubagent {
				configured = append(configured, model)
			}
		}
	}
	named := map[string]bool{}
	for _, model := range configured {
		sources = append(sources, AgentSuggestionSource{Name: model.Name, Description: model.Description})
		named[model.Name] = true
	}

	hasModel := state != nil && state.Model != nil
	if hasModel || len(configured) > 0 {
		for _, agent := range subagent.BUILT_IN_AGENTS {
			if !named[agent.Name] {
				sources = append(sources, AgentSuggestionSource{Name: agent.Name, Description: agent.Description})
			}
		}
	}
	return sources
}

// AgentSuggestionItems 把智能体来源转成补全行。
func AgentSuggestionItems(agents []AgentSuggestionSource) []SuggestionItem {
	items := make([]SuggestionItem, 0, len(agents))
	for _, agent := range agents {
		items = append(items, SuggestionItem{
			Kind:        string(SuggestionKindAgent),
			Key:         "agent:" + agent.Name,
			Label:       agent.Name,
			Description: agent.Description,
			InsertText:  agent.Name,
		})
	}
	return items
}

// McpResourceSuggestionSource 是 MCP 资源的补全来源。
type McpResourceSuggestionSource struct {
	URI         string
	Name        string
	Title       string
	Description string
}

// McpSuggestionItems 把 MCP 资源转成补全行。
func McpSuggestionItems(resources []McpResourceSuggestionSource) []SuggestionItem {
	items := make([]SuggestionItem, 0, len(resources))
	for _, resource := range resources {
		label := resource.Name
		if label == "" {
			label = resource.Title
		}
		if label == "" {
			label = resource.URI
		}
		if label == "" {
			continue
		}
		insertText := resource.URI
		if insertText == "" {
			insertText = label
		}
		description := resource.Description
		if description == "" {
			description = resource.URI
		}
		items = append(items, SuggestionItem{
			Kind:        string(SuggestionKindMCP),
			Key:         "mcp:" + insertText,
			Label:       label,
			Description: description,
			InsertText:  insertText,
		})
	}
	return items
}

// McpResourcesFromState 从 MCP 服务状态里防御性地读取资源列表。
func McpResourcesFromState(state any) []McpResourceSuggestionSource {
	if state == nil {
		return []McpResourceSuggestionSource{}
	}
	container, ok := state.(map[string]any)
	if !ok {
		return []McpResourceSuggestionSource{}
	}
	raw, ok := container["resources"]
	if !ok {
		return []McpResourceSuggestionSource{}
	}
	switch resources := raw.(type) {
	case []McpResourceSuggestionSource:
		out := make([]McpResourceSuggestionSource, len(resources))
		copy(out, resources)
		return out
	case []any:
		out := make([]McpResourceSuggestionSource, 0, len(resources))
		for _, entry := range resources {
			if item, ok := entry.(map[string]any); ok {
				out = append(out, mcpResourceFromMap(item))
			}
		}
		return out
	case []map[string]any:
		out := make([]McpResourceSuggestionSource, 0, len(resources))
		for _, item := range resources {
			out = append(out, mcpResourceFromMap(item))
		}
		return out
	}
	return []McpResourceSuggestionSource{}
}

func mcpResourceFromMap(item map[string]any) McpResourceSuggestionSource {
	str := func(key string) string {
		if value, ok := item[key].(string); ok {
			return value
		}
		return ""
	}
	return McpResourceSuggestionSource{
		URI:         str("uri"),
		Name:        str("name"),
		Title:       str("title"),
		Description: str("description"),
	}
}

// MergeSuggestionGroups 按固定分组顺序合并：文件、智能体、MCP 资源。
// 重复身份保留第一行。
func MergeSuggestionGroups(groups ...[]SuggestionItem) []SuggestionItem {
	seen := map[string]bool{}
	merged := make([]SuggestionItem, 0)
	for _, group := range groups {
		for _, item := range group {
			if seen[item.Key] {
				continue
			}
			seen[item.Key] = true
			merged = append(merged, item)
		}
	}
	return merged
}

// VisibleSuggestionWindow 返回五行窗口绘制的行，保持选中项可见。
func VisibleSuggestionWindow(items []SuggestionItem, selectedIndex int, size int) []SuggestionItem {
	if size <= 0 {
		size = MaxVisibleSuggestions
	}
	if len(items) <= size {
		out := make([]SuggestionItem, len(items))
		copy(out, items)
		return out
	}
	start := WindowStart(len(items), selectedIndex, size)
	end := start + size
	if end > len(items) {
		end = len(items)
	}
	out := make([]SuggestionItem, end-start)
	copy(out, items[start:end])
	return out
}

// WindowStart 返回窗口起点。
func WindowStart(total, selectedIndex, size int) int {
	if size <= 0 {
		size = MaxVisibleSuggestions
	}
	start := selectedIndex - (size - 1)
	if maxStart := total - size; start > maxStart {
		start = maxStart
	}
	if start < 0 {
		start = 0
	}
	return start
}

// SkillSuggestionItems 返回输入框里 `skill:` 触发的技能上下文行：标签是 `skill:<名称>`，
// 描述是技能说明；query 按标签与说明做大小写不敏感过滤，已停用的技能不列出。
func SkillSuggestionItems(skills []coreutils.Skill, query string) []SuggestionItem {
	needle := strings.ToLower(strings.TrimSpace(query))
	items := make([]SuggestionItem, 0, len(skills))
	for _, skill := range skills {
		name := strings.TrimSpace(skill.Name)
		if name == "" || (skill.Enabled != nil && !*skill.Enabled) {
			continue
		}
		label := cliutils.SkillContextPrefix + name
		if needle != "" && !strings.Contains(strings.ToLower(label+" "+skill.Description), needle) {
			continue
		}
		items = append(items, SuggestionItem{
			Kind:        string(SuggestionKindSkill),
			Key:         label,
			Label:       label,
			Description: skill.Description,
			InsertText:  label,
		})
	}
	return items
}

// PluginReference 是内联候选里的一条已安装插件。
type PluginReference struct {
	Name        string
	Description string
	Path        string
}

// PluginSuggestionItems 返回内联候选里的 `plugin:<名称>` 行，过滤规则与技能一致。
func PluginSuggestionItems(list []PluginReference, query string) []SuggestionItem {
	needle := strings.ToLower(strings.TrimSpace(query))
	items := make([]SuggestionItem, 0, len(list))
	for _, plugin := range list {
		name := strings.TrimSpace(plugin.Name)
		if name == "" {
			continue
		}
		label := cliutils.PluginContextPrefix + name
		if needle != "" && !strings.Contains(strings.ToLower(label+" "+plugin.Description), needle) {
			continue
		}
		items = append(items, SuggestionItem{
			Kind:        string(SuggestionKindPlugin),
			Key:         label,
			Label:       label,
			Description: plugin.Description,
			InsertText:  label,
		})
	}
	return items
}

// ActiveSkillContextAtIndex 找到光标前正在输入的 `skill:` token，返回其起始下标；
// token 必须在词首（前面是空白或行首），否则返回 -1。
func ActiveSkillContextAtIndex(beforeCursor string) int {
	runes := []rune(beforeCursor)
	start := len(runes)
	for start > 0 && !isSpaceRune(runes[start-1]) {
		start--
	}
	if start == len(runes) || !strings.HasPrefix(string(runes[start:]), cliutils.SkillContextPrefix) {
		return -1
	}
	return start
}
