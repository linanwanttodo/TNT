// 规则字符串的统一表示：解析、分发明细、生成“总是允许”规则与合并优先级。
//
// 来源：core/permissions/rules.ts
package permissions

import (
	"errors"
	"regexp"
	"strings"
)

// ToolRuleArgumentKeys 是每个工具真实接收受限值的参数键。
var ToolRuleArgumentKeys = map[string]string{
	"Write":        "filepath",
	"Edit":         "file_path",
	"MultiEdit":    "file_path",
	"Read":         "filepath",
	"Delete":       "filepath",
	"NotebookEdit": "filepath",
	"ApplyPatch":   "patch",
	"List":         "dirpath",
	"Search":       "pattern",
	"Fetch":        "url",
	"Diff":         "path",
}

var (
	typedRulePattern     = regexp.MustCompile(`^(command|path|domain):([\s\S]*)$`)
	toolPatternRule      = regexp.MustCompile(`^([^(]+?)(?:\(([\s\S]*)\))?$`)
	policyRuleAssign     = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)
	policyRuleWhitespace = regexp.MustCompile(`\s+`)
)

// ParseToolPattern 把一条规则字符串解析为规范策略。
func ParseToolPattern(pattern string, permission PermissionPolicy) (ToolPermissionPolicy, error) {
	trimmedPattern := strings.TrimSpace(pattern)
	if match := typedRulePattern.FindStringSubmatch(trimmedPattern); match != nil {
		subjectPattern := strings.TrimSpace(match[2])
		if subjectPattern == "" {
			return ToolPermissionPolicy{}, errors.New("Invalid tool pattern: " + pattern)
		}
		return ToolPermissionPolicy{
			Tool:           "*",
			Permission:     permission,
			Subject:        match[1],
			SubjectPattern: subjectPattern,
		}, nil
	}

	match := toolPatternRule.FindStringSubmatch(pattern)
	if match == nil || (strings.Contains(pattern, "(") && !strings.HasSuffix(strings.TrimRightFunc(pattern, isSpaceRune), ")")) {
		return ToolPermissionPolicy{}, errors.New("Invalid tool pattern: " + pattern)
	}
	toolName := match[1]
	args := ""
	hasArgs := match[2] != ""
	if hasArgs {
		args = match[2]
	}
	normalizedName := strings.TrimSpace(toolName)
	if normalizedName == "" {
		return ToolPermissionPolicy{}, errors.New("Invalid permission rule: " + pattern)
	}
	trimmedArgs := strings.TrimSpace(args)
	if trimmedArgs == "" {
		return ToolPermissionPolicy{Tool: normalizedName, Permission: permission}, nil
	}
	if normalizedName == "Bash" {
		return ToolPermissionPolicy{Tool: "Bash(" + trimmedArgs + ")", Permission: permission}, nil
	}
	argKey, ok := ToolRuleArgumentKeys[normalizedName]
	if !ok {
		argKey = "pattern"
	}
	return ToolPermissionPolicy{
		Tool:            normalizedName,
		Permission:      permission,
		ArgumentMatches: map[string]any{argKey: trimmedArgs},
	}, nil
}

func isSpaceRune(r rune) bool {
	return r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\v' || r == '\f'
}

// ParseToolPatterns 解析规则列表，跳过并报告无法读取的条目。
func ParseToolPatterns(patterns []string, permission PermissionPolicy, onSkip func(pattern string, err error)) []ToolPermissionPolicy {
	policies := []ToolPermissionPolicy{}
	for _, pattern := range patterns {
		parsed, err := ParseToolPattern(pattern, permission)
		if err != nil {
			if onSkip != nil {
				onSkip(pattern, err)
			}
			continue
		}
		policies = append(policies, parsed)
	}
	return policies
}

// PermissionRuleLists 是一层的 allow/ask/deny/exclude 规则文本。
type PermissionRuleLists struct {
	Allow   []string `json:"allow,omitempty"`
	Ask     []string `json:"ask,omitempty"`
	Deny    []string `json:"deny,omitempty"`
	Exclude []string `json:"exclude,omitempty"`
}

// RuleListsToPolicies 把一层的规则列表转换为策略；更严格的排在前面。
func RuleListsToPolicies(lists PermissionRuleLists, onSkip func(pattern string, err error)) []ToolPermissionPolicy {
	policies := []ToolPermissionPolicy{}
	policies = append(policies, ParseToolPatterns(lists.Deny, PermissionExclude, onSkip)...)
	policies = append(policies, ParseToolPatterns(lists.Exclude, PermissionExclude, onSkip)...)
	policies = append(policies, ParseToolPatterns(lists.Ask, PermissionAsk, onSkip)...)
	policies = append(policies, ParseToolPatterns(lists.Allow, PermissionAllow, onSkip)...)
	return policies
}

var multiCommandPrograms = map[string]struct{}{
	"git": {}, "npm": {}, "npx": {}, "yarn": {}, "pnpm": {}, "bun": {}, "docker": {},
	"podman": {}, "kubectl": {}, "helm": {}, "cargo": {}, "go": {}, "make": {},
	"systemctl": {}, "service": {}, "brew": {}, "apt": {}, "apt-get": {}, "dnf": {},
	"yum": {}, "pip": {}, "pip3": {}, "uv": {}, "terraform": {}, "aws": {}, "gcloud": {},
	"az": {}, "gh": {}, "env": {}, "xargs": {}, "bash": {}, "sh": {}, "zsh": {},
	"python": {}, "python3": {}, "node": {}, "ruby": {}, "perl": {}, "awk": {},
	"gawk": {}, "mawk": {}, "nawk": {}, "find": {}, "fd": {}, "sed": {}, "sort": {},
	"timeout": {}, "watch": {},
}

var bareAlwaysTools = map[string]struct{}{
	"AskQuestion": {}, "CheckBackgroundJob": {}, "Checklist": {}, "CodebaseSearch": {}, "SessionSearch": {}, "ContextSearch": {},
	"Completion": {}, "Diagnostics": {}, "EnterPlanMode": {}, "Exit": {}, "Glob": {},
	"ListSubagents": {}, "Skills": {}, "Status": {}, "TaskGet": {}, "TaskList": {},
	"TaskOutput": {}, "Todo": {}, "ToolSearch": {}, "WebSearch": {},
}

func stringArg(args map[string]any, key string) (string, bool) {
	if args == nil {
		return "", false
	}
	value, ok := args[key]
	if !ok || value == nil {
		return "", false
	}
	text, ok := value.(string)
	return text, ok
}

// GeneratePolicyRule 为“总是允许”的回答生成永久规则；无法安全限定范围时返回 nil。
func GeneratePolicyRule(toolName string, toolArgs map[string]any) *string {
	if toolName == "Bash" {
		if commandRaw, ok := stringArg(toolArgs, "command"); ok && commandRaw != "" {
			command := strings.TrimSpace(commandRaw)
			segments := CommandSegments(command)
			if len(segments) == 0 {
				return nil
			}
			if len(segments) > 1 ||
				IsCommandRiskyAlone(segments[0]) ||
				HasUnsafeShapeArguments(segments[0]) ||
				HasRedirection(segments[0]) ||
				policyRuleAssign.MatchString(segments[0]) {
				rule := "Bash(" + command + ")"
				return &rule
			}
			shapeWords := []string{}
			for _, word := range policyRuleWhitespace.Split(segments[0], -1) {
				if strings.HasPrefix(word, "-") || len(shapeWords) == 2 {
					break
				}
				shapeWords = append(shapeWords, word)
			}
			if len(shapeWords) == 0 {
				rule := "Bash(" + command + ")"
				return &rule
			}
			program := shapeWords[0]
			if slash := strings.LastIndexByte(program, '/'); slash >= 0 {
				program = program[slash+1:]
			}
			if len(shapeWords) == 1 {
				if _, ok := multiCommandPrograms[program]; ok {
					rule := "Bash(" + command + ")"
					return &rule
				}
			}
			rule := "Bash(" + strings.Join(shapeWords, " ") + "*)"
			return &rule
		}
	}

	if toolName == "ApplyPatch" {
		if patch, ok := stringArg(toolArgs, "patch"); ok {
			paths := ExtractPatchPaths(patch)
			if len(paths) == 1 {
				rule := "ApplyPatch(" + paths[0] + ")"
				return &rule
			}
			if len(paths) > 1 {
				directories := make([][]string, len(paths))
				for i, file := range paths {
					parts := strings.Split(strings.ReplaceAll(file, "\\", "/"), "/")
					directories[i] = parts[:len(parts)-1]
				}
				common := []string{}
				for i := 0; ; i++ {
					if i >= len(directories[0]) {
						break
					}
					segment := directories[0][i]
					if segment == ".." {
						break
					}
					same := true
					for _, dir := range directories {
						if i >= len(dir) || dir[i] != segment {
							same = false
							break
						}
					}
					if !same {
						break
					}
					common = append(common, segment)
				}
				if len(common) > 0 {
					rule := "ApplyPatch(" + strings.Join(common, "/") + "/**)"
					return &rule
				}
				rule := "ApplyPatch(" + paths[0] + ")"
				return &rule
			}
			return nil
		}
	}

	if _, ok := bareAlwaysTools[toolName]; ok {
		rule := toolName
		return &rule
	}
	keys := []string{}
	if argKey, ok := ToolRuleArgumentKeys[toolName]; ok {
		keys = append(keys, argKey)
	}
	keys = append(keys, "filepath", "file_path", "path", "dirpath", "url", "pattern", "query")
	for _, key := range keys {
		if value, ok := stringArg(toolArgs, key); ok && strings.TrimSpace(value) != "" {
			rule := toolName + "(" + strings.TrimSpace(value) + ")"
			return &rule
		}
	}
	return nil
}

// PermissionSources 是策略来源，按优先级从高到低拼接。
type PermissionSources struct {
	CommandLineFlags *PermissionRuleLists
	SettingsPolicies []ToolPermissionPolicy
	AgentPolicies    []ToolPermissionPolicy
	UseDefaults      *bool
}

// ResolvePermissionPrecedence 按 flags → agent → settings → defaults 拼接策略层。
func ResolvePermissionPrecedence(sources PermissionSources) []ToolPermissionPolicy {
	policies := []ToolPermissionPolicy{}
	if sources.CommandLineFlags != nil {
		policies = append(policies, RuleListsToPolicies(*sources.CommandLineFlags, nil)...)
	}
	if len(sources.AgentPolicies) > 0 {
		policies = append(policies, sources.AgentPolicies...)
	}
	if len(sources.SettingsPolicies) > 0 {
		policies = append(policies, sources.SettingsPolicies...)
	}
	if sources.UseDefaults == nil || *sources.UseDefaults {
		policies = append(policies, GetDefaultToolPolicies()...)
	}
	return policies
}
