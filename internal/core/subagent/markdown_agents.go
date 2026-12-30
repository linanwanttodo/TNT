// 用 markdown 文件声明的子 agent：YAML frontmatter + 正文作为系统提示词，
// 与该 CLI 读取 review agent 的形状一致。
// 根目录优先级从高到低：工作区的 .tnt/agents、Claude 兼容的 .claude/agents、
// 机器级 ~/.tnt/agents；前面的根覆盖后面的同名 agent。
// 设置页写这些文件，派发读回它们：在浏览器里创建的 agent 在 TUI 里也能派发。
//
// 来源：core/subagent/markdownAgents.ts
package subagent

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/linanwanttodo/TNT/internal/core/util"
	configmarkdown "github.com/linanwanttodo/TNT/internal/packages/config_yaml/markdown"
)

// MarkdownAgent 是一个 markdown 声明的子 agent。
type MarkdownAgent struct {
	Name            string   `json:"name"`
	Description     string   `json:"description"`
	SystemMessage   string   `json:"systemMessage"`
	Path            string   `json:"path"`
	Scope           string   `json:"scope"` // workspace | user
	Color           *string  `json:"color,omitempty"`
	Model           *string  `json:"model,omitempty"`
	Tools           []string `json:"tools,omitempty"`
	DisallowedTools []string `json:"disallowedTools,omitempty"`
	PermissionMode  *string  `json:"permissionMode,omitempty"`
	MaxTurns        *float64 `json:"maxTurns,omitempty"`
	Background      *bool    `json:"background,omitempty"`
	Skills          []string `json:"skills,omitempty"`
	Isolation       *string  `json:"isolation,omitempty"`
}

// MarkdownAgentRootDir 是一个 agent 目录根。
type MarkdownAgentRootDir struct {
	Directory string
	Scope     string
}

// MarkdownAgentRoots 按优先级返回 agent 根目录。
func MarkdownAgentRoots(cwd string, homeDir string) []MarkdownAgentRootDir {
	if cwd == "" {
		cwd, _ = os.Getwd()
	}
	return []MarkdownAgentRootDir{
		{Directory: filepath.Join(cwd, ".tnt", "agents"), Scope: "workspace"},
		{Directory: filepath.Join(cwd, ".claude", "agents"), Scope: "workspace"},
		{Directory: filepath.Join(util.GlobalDir(homeDir), "agents"), Scope: "user"},
	}
}

// MarkdownAgentRoot 返回某作用域的新 agent 应写入的根目录。
func MarkdownAgentRoot(scope, cwd string, homeDir string) MarkdownAgentRootDir {
	for _, root := range MarkdownAgentRoots(cwd, homeDir) {
		if root.Scope == scope {
			return root
		}
	}
	if cwd == "" {
		cwd, _ = os.Getwd()
	}
	return MarkdownAgentRootDir{Directory: filepath.Join(cwd, ".tnt", "agents"), Scope: scope}
}

func stringList(value any) []string {
	switch typed := value.(type) {
	case []any:
		items := make([]string, 0, len(typed))
		for _, raw := range typed {
			if text, ok := raw.(string); ok && text != "" {
				items = append(items, text)
			}
		}
		if len(items) == 0 {
			return nil
		}
		return items
	case []string:
		items := make([]string, 0, len(typed))
		for _, text := range typed {
			if text != "" {
				items = append(items, text)
			}
		}
		if len(items) == 0 {
			return nil
		}
		return items
	case string:
		if strings.TrimSpace(typed) == "" {
			return nil
		}
		items := make([]string, 0)
		for _, part := range strings.Split(typed, ",") {
			if trimmed := strings.TrimSpace(part); trimmed != "" {
				items = append(items, trimmed)
			}
		}
		return items
	}
	return nil
}

func frontmatterString(front map[string]any, key string) (string, bool) {
	value, ok := front[key]
	if !ok {
		return "", false
	}
	text, ok := value.(string)
	return text, ok
}

func parseAgentFile(filePath, scope string) *MarkdownAgent {
	raw, err := os.ReadFile(filePath)
	if err != nil {
		util.GetLogger().Debug("Could not read a markdown agent", map[string]any{"path": filePath, "error": err.Error()})
		return nil
	}
	frontmatter, markdown := configmarkdown.ParseMarkdownRule(string(raw))
	front := map[string]any(frontmatter)
	if front == nil {
		front = map[string]any{}
	}
	name := ""
	if text, ok := frontmatterString(front, "name"); ok && strings.TrimSpace(text) != "" {
		name = strings.TrimSpace(text)
	} else {
		base := filepath.Base(filePath)
		name = strings.TrimSuffix(base, filepath.Ext(base))
	}
	body := strings.TrimSpace(markdown)
	if name == "" || body == "" {
		return nil
	}
	agent := &MarkdownAgent{
		Name:          name,
		SystemMessage: body,
		Path:          filePath,
		Scope:         scope,
	}
	if text, ok := frontmatterString(front, "description"); ok {
		agent.Description = strings.TrimSpace(text)
	}
	if text, ok := frontmatterString(front, "color"); ok {
		agent.Color = &text
	}
	if text, ok := frontmatterString(front, "model"); ok && strings.TrimSpace(text) != "" {
		trimmed := strings.TrimSpace(text)
		agent.Model = &trimmed
	}
	if tools := stringList(front["tools"]); tools != nil {
		agent.Tools = tools
	}
	if tools := stringList(front["disallowedTools"]); tools != nil {
		agent.DisallowedTools = tools
	}
	if text, ok := frontmatterString(front, "permissionMode"); ok {
		agent.PermissionMode = &text
	}
	if value, ok := front["maxTurns"]; ok {
		switch typed := value.(type) {
		case int:
			agent.MaxTurns = floatPtrFromInt(typed)
		case int64:
			agent.MaxTurns = floatPtrFromInt(int(typed))
		case uint64:
			agent.MaxTurns = floatPtrFromInt(int(typed))
		case float64:
			value := typed
			agent.MaxTurns = &value
		}
	}
	if value, ok := front["background"].(bool); ok {
		agent.Background = &value
	}
	if skills := stringList(front["skills"]); skills != nil {
		agent.Skills = skills
	}
	if isolation, ok := frontmatterString(front, "isolation"); ok && isolation == "worktree" {
		value := "worktree"
		agent.Isolation = &value
	}
	return agent
}

func floatPtrFromInt(v int) *float64 {
	f := float64(v)
	return &f
}

// LoadMarkdownAgents 返回全部 markdown agent，按名字去重，前面的根优先。
// 禁用的 agent 仍会返回；派发方检查状态。
func LoadMarkdownAgents(cwd string, homeDir ...string) []MarkdownAgent {
	home := ""
	if len(homeDir) > 0 {
		home = homeDir[0]
	}
	byName := map[string]MarkdownAgent{}
	order := []string{}
	for _, root := range MarkdownAgentRoots(cwd, home) {
		entries, err := os.ReadDir(root.Directory)
		if err != nil {
			continue
		}
		files := make([]string, 0, len(entries))
		for _, entry := range entries {
			if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".md") {
				files = append(files, entry.Name())
			}
		}
		sort.Strings(files)
		for _, file := range files {
			agent := parseAgentFile(filepath.Join(root.Directory, file), root.Scope)
			if agent == nil {
				continue
			}
			key := strings.ToLower(agent.Name)
			if _, exists := byName[key]; exists {
				continue
			}
			byName[key] = *agent
			order = append(order, key)
		}
	}
	out := make([]MarkdownAgent, 0, len(order))
	for _, key := range order {
		out = append(out, byName[key])
	}
	return out
}

// FindMarkdownAgent 按名字（不区分大小写）查找 markdown agent。
func FindMarkdownAgent(name string, cwd string, homeDir ...string) *MarkdownAgent {
	key := strings.ToLower(strings.TrimSpace(name))
	home := ""
	if len(homeDir) > 0 {
		home = homeDir[0]
	}
	for _, agent := range LoadMarkdownAgents(cwd, home) {
		if strings.ToLower(agent.Name) == key {
			copyAgent := agent
			return &copyAgent
		}
	}
	return nil
}

// MarkdownAgentIsEnabled 报告 markdown agent 是否启用。
func MarkdownAgentIsEnabled(agent *MarkdownAgent) bool {
	return IsSubagentEnabled(SubagentStateKey("markdown", agent.Name, agent.Scope))
}

// SlugifyAgentName 把名字转成安全的文件名片段；全空时回退 "agent"。
func SlugifyAgentName(name string) string {
	lower := strings.ToLower(strings.TrimSpace(name))
	var builder strings.Builder
	lastDash := false
	for _, r := range lower {
		valid := (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' || r == '-'
		if valid {
			builder.WriteRune(r)
			lastDash = r == '-'
		} else if !lastDash {
			builder.WriteByte('-')
			lastDash = true
		}
	}
	slug := strings.Trim(builder.String(), "-")
	if slug == "" {
		return "agent"
	}
	return slug
}

// AgentFilePath 返回某 agent 的文件路径；keepPath 是更新目标，改名时尽量复用同一份文档。
func AgentFilePath(name, scope string, keepPath ...string) string {
	fileName := SlugifyAgentName(name) + ".md"
	if len(keepPath) > 0 && keepPath[0] != "" && filepath.Base(keepPath[0]) == fileName {
		return keepPath[0]
	}
	root := MarkdownAgentRoot(scope, "", "")
	return filepath.Join(root.Directory, fileName)
}

// AgentMarkdownInput 是写入 agent markdown 的输入。
type AgentMarkdownInput struct {
	Name            string
	Description     string
	SystemPrompt    string
	Color           string
	Model           string
	Tools           []string
	DisallowedTools []string
	PermissionMode  string
	MaxTurns        *float64
	Background      *bool
	Skills          []string
	Isolation       string
}

func appendYAMLString(node *yaml.Node, key, value string) {
	node.Content = append(node.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key},
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value},
	)
}

func appendYAMLValue(node *yaml.Node, key string, value any) {
	encoded, err := yaml.Marshal(value)
	if err != nil {
		return
	}
	var parsed yaml.Node
	if err := yaml.Unmarshal(encoded, &parsed); err != nil || len(parsed.Content) == 0 {
		return
	}
	node.Content = append(node.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key},
		parsed.Content[0],
	)
}

// SerializeAgentMarkdown 生成带 frontmatter 的 agent markdown 文档。
func SerializeAgentMarkdown(agent AgentMarkdownInput) string {
	root := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	appendYAMLString(root, "name", agent.Name)
	if agent.Description != "" {
		appendYAMLString(root, "description", agent.Description)
	}
	if agent.Color != "" {
		appendYAMLString(root, "color", agent.Color)
	}
	if agent.Model != "" {
		appendYAMLString(root, "model", agent.Model)
	}
	if len(agent.Tools) > 0 {
		appendYAMLValue(root, "tools", agent.Tools)
	}
	if len(agent.DisallowedTools) > 0 {
		appendYAMLValue(root, "disallowedTools", agent.DisallowedTools)
	}
	if agent.PermissionMode != "" {
		appendYAMLString(root, "permissionMode", agent.PermissionMode)
	}
	if agent.MaxTurns != nil {
		appendYAMLValue(root, "maxTurns", *agent.MaxTurns)
	}
	if agent.Background != nil {
		appendYAMLValue(root, "background", *agent.Background)
	}
	if len(agent.Skills) > 0 {
		appendYAMLValue(root, "skills", agent.Skills)
	}
	if agent.Isolation != "" {
		appendYAMLString(root, "isolation", agent.Isolation)
	}
	encoded, err := yaml.Marshal(root)
	yamlText := ""
	if err == nil {
		yamlText = strings.TrimRight(string(encoded), "\n")
	}
	return "---\n" + yamlText + "\n---\n\n" + strings.TrimSpace(agent.SystemPrompt) + "\n"
}
