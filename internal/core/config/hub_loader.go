// 规则/包处理工具：hub 包加载已移除，只保留本地文件读取与字符串规则判断。
// 来源：core/config/hubLoader.ts
package config

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/util"
	"gopkg.in/yaml.v3"
)

// HubSlugPattern 匹配 owner/package 形式的 hub slug（保留用于识别并拒绝）。
var HubSlugPattern = regexp.MustCompile(`^[A-Za-z0-9._-]+/[A-Za-z0-9._-]+$`)

// HubPackageType 是 hub 包类型。
type HubPackageType = string

// HubPackageProcessor 是 hub 包处理器接口（类型兼容用途）。
type HubPackageProcessor[T any] struct {
	Type                   HubPackageType
	ExpectedFileExtensions []string
	ParseContent           func(content, filename string) (T, error)
	ValidateContent        func(content T) bool
}

// AgentFile 是 agent markdown 文件的解析结果。
// shortcut: @tnt/config-yaml 的 AgentFile（batch 04）尚未落盘，先本地最小结构。
type AgentFile struct {
	Name        string `yaml:"name" json:"name"`
	Description string `yaml:"description" json:"description,omitempty"`
	Model       string `yaml:"model" json:"model,omitempty"`
	Tools       string `yaml:"tools" json:"tools,omitempty"`
	Rules       string `yaml:"rules" json:"rules,omitempty"`
	Prompt      string `yaml:"-" json:"prompt"`
}

// parseAgentFileInline 解析带 YAML frontmatter 的 agent 文件；缺 name 报错。
// shortcut: 待 batch 04 parseAgentFile 落盘后替换。
func parseAgentFileInline(content string) (AgentFile, error) {
	frontmatter, markdown, err := parseFrontmatterInline(content)
	if err != nil {
		return AgentFile{}, err
	}
	if frontmatter == nil {
		frontmatter = map[string]any{}
	}
	name, _ := frontmatter["name"].(string)
	if name == "" {
		return AgentFile{}, errors.New("Agent file must contain YAML frontmatter with a 'name' field")
	}
	agentFile := AgentFile{
		Name:   name,
		Prompt: markdown,
	}
	if value, ok := frontmatter["description"].(string); ok {
		agentFile.Description = value
	}
	if value, ok := frontmatter["model"].(string); ok {
		agentFile.Model = value
	}
	if value, ok := frontmatter["tools"].(string); ok {
		agentFile.Tools = value
	}
	if value, ok := frontmatter["rules"].(string); ok {
		agentFile.Rules = value
	}
	return agentFile, nil
}

// parseFrontmatterInline 解析 `---` 包裹的 YAML frontmatter，返回 (frontmatter, markdown, err)。
func parseFrontmatterInline(content string) (map[string]any, string, error) {
	normalized := strings.ReplaceAll(content, "\r\n", "\n")
	lines := strings.Split(normalized, "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return nil, normalized, nil
	}
	end := -1
	for i := 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "---" {
			end = i
			break
		}
	}
	if end == -1 {
		return nil, normalized, nil
	}
	frontmatterText := strings.Join(lines[1:end], "\n")
	frontmatter := map[string]any{}
	if strings.TrimSpace(frontmatterText) != "" {
		if err := yaml.Unmarshal([]byte(frontmatterText), &frontmatter); err != nil {
			return nil, normalized, err
		}
	}
	markdown := strings.TrimSpace(strings.Join(lines[end+1:], "\n"))
	return frontmatter, markdown, nil
}

// RuleProcessor 是 rule 类型的处理器。
var RuleProcessor = &HubPackageProcessor[string]{
	Type:                   "rule",
	ExpectedFileExtensions: []string{".md"},
	ParseContent:           func(content, filename string) (string, error) { return content, nil },
}

// AgentFileProcessor 是 agentFile 类型的处理器。
var AgentFileProcessor = &HubPackageProcessor[AgentFile]{
	Type:                   "agentFile",
	ExpectedFileExtensions: []string{".md"},
	ParseContent:           func(content, filename string) (AgentFile, error) { return parseAgentFileInline(content) },
	ValidateContent:        func(agentFile AgentFile) bool { return agentFile.Name != "" },
}

// LoadPackageFromHub 在 hub 加载移除后总是报错。
func LoadPackageFromHub[T any](slug string, processor *HubPackageProcessor[T]) (T, error) {
	var zero T
	return zero, errors.New(i18n.T("config.hubRemoved", map[string]any{"slug": slug}))
}

// LoadRuleFromHub 是 rule 加载的便捷桩，总是报错。
func LoadRuleFromHub(slug string) (string, error) {
	return LoadPackageFromHub(slug, RuleProcessor)
}

// LoadMcpFromHub 在 hub 加载移除后总是报错。
func LoadMcpFromHub(slug string) (any, error) {
	return nil, errors.New("Hub package loading has been removed.")
}

// LoadModelFromHub 在 hub 加载移除后总是报错。
func LoadModelFromHub(slug string) (ModelConfig, error) {
	return ModelConfig{}, errors.New("Hub package loading has been removed.")
}

var (
	noNewlinePattern = regexp.MustCompile(`[\r\n]`)
	anyExtPattern    = regexp.MustCompile(`\.[a-zA-Z]+$`)
)

// ProcessRule 处理规则声明：本地路径则读文件内容，否则视作直接内容返回。
func ProcessRule(ruleSpec string) (string, error) {
	trimmedRuleSpec := strings.TrimSpace(ruleSpec)
	hasNewline := noNewlinePattern.MatchString(ruleSpec)
	looksLikePath := !hasNewline &&
		(strings.HasPrefix(trimmedRuleSpec, ".") ||
			strings.HasPrefix(trimmedRuleSpec, "/") ||
			strings.Contains(trimmedRuleSpec, "\\") ||
			anyExtPattern.MatchString(trimmedRuleSpec))
	if looksLikePath {
		absolutePath, err := filepath.Abs(trimmedRuleSpec)
		if err != nil {
			return "", fmt.Errorf("%s", i18n.T("config.ruleFileReadFailed", map[string]any{"spec": ruleSpec, "message": err.Error()}))
		}
		if _, statErr := os.Stat(absolutePath); statErr != nil {
			return "", fmt.Errorf("%s", i18n.T("config.ruleFileReadFailed", map[string]any{
				"spec":    ruleSpec,
				"message": "Rule file not found: " + ruleSpec,
			}))
		}
		content, readErr := os.ReadFile(absolutePath)
		if readErr != nil {
			return "", fmt.Errorf("%s", i18n.T("config.ruleFileReadFailed", map[string]any{"spec": ruleSpec, "message": readErr.Error()}))
		}
		return string(content), nil
	}
	return ruleSpec, nil
}

// IsStringRule 判断规则字符串是直接内容（true）还是路径 / slug（false）。
func IsStringRule(rule string) bool {
	if strings.Contains(rule, " ") || strings.Contains(rule, "\n") {
		return true
	}
	for _, prefix := range []string{"file:/", ".", "/", "~"} {
		if strings.HasPrefix(rule, prefix) {
			return false
		}
	}
	if strings.Contains(rule, "\\") {
		return false
	}
	if HubSlugPattern.MatchString(rule) {
		return false
	}
	return true
}

// LoadPackagesFromHub 批量加载 hub 包（桩：总是空结果，只记录告警）。
func LoadPackagesFromHub[T any](ctx context.Context, slugs []string, processor *HubPackageProcessor[T]) []T {
	results := []T{}
	for _, slug := range slugs {
		content, err := LoadPackageFromHub(slug, processor)
		if err != nil {
			util.GetLogger().Warn(fmt.Sprintf("Failed to load %s %q: %s", processor.Type, slug, err.Error()))
			continue
		}
		results = append(results, content)
	}
	return results
}
