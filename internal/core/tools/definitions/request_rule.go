// 请求规则工具定义（动态生成）：列出 Agent Requested 类型的规则及其描述。
// 来源：core/tools/definitions/requestRule.ts
package definitions

import (
	"fmt"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/packages/terminal_security"
)

// RequestRuleArgs 是请求规则工具的参数。
type RequestRuleArgs struct {
	Name string `json:"name"`
}

// ruleHasGlobs 对应 JS 的 `!rule.globs` 判断：nil 与空字符串视为无 globs。
func ruleHasGlobs(globs any) bool {
	if globs == nil {
		return false
	}
	if s, ok := globs.(string); ok {
		return s != ""
	}
	return true
}

// ruleFieldOrUndefined 对齐 TS 模板字符串展开 undefined 字段的输出。
func ruleFieldOrUndefined(value string) string {
	if value == "" {
		return "undefined"
	}
	return value
}

func getAvailableRules(rules []core.RuleWithSource) string {
	// 必须显式 alwaysApply === false 且没有 globs。
	lines := make([]string, 0, len(rules))
	for _, rule := range rules {
		if rule.AlwaysApply != nil && !*rule.AlwaysApply && !ruleHasGlobs(rule.Globs) {
			lines = append(lines, ruleFieldOrUndefined(rule.Name)+": "+ruleFieldOrUndefined(rule.Description))
		}
	}
	if len(lines) == 0 {
		return "No rules available."
	}
	return strings.Join(lines, "\n")
}

// GetRequestRuleDescription 生成请求规则工具的描述文本。
func GetRequestRuleDescription(rules []core.RuleWithSource) string {
	prefix := "Use this tool to retrieve additional 'rules' that contain more context/instructions based on their descriptions. Available rules:\n"
	return prefix + getAvailableRules(rules)
}

func getRequestRuleSystemMessageDescription(rules []core.RuleWithSource) string {
	prefix := fmt.Sprintf(`To retrieve "rules" that contain more context/instructions based on their descriptions, use the %s tool with the name of the rule. The available rules are:
`, BuiltInToolNames.RequestRule)
	availableRules := getAvailableRules(rules)
	suffix := "\n\nFor example, you might respond with:"
	return prefix + availableRules + suffix
}

// RequestRuleTool 对应 TS 的 requestRuleTool（GetTool）。
var RequestRuleTool core.GetTool = func(params core.ConfigDependentToolParams) (core.Tool, error) {
	return core.Tool{
		Type:         "function",
		DisplayTitle: "Request Rules",
		WouldLikeTo:  "request rule {{{ name }}}",
		IsCurrently:  "reading rule {{{ name }}}",
		HasAlready:   "read rule {{{ name }}}",
		Group:        BuiltInGroupName,
		Readonly:     false,
		Function: core.ToolFunction{
			Name:        BuiltInToolNames.RequestRule,
			Description: GetRequestRuleDescription(params.Rules),
			Parameters: map[string]any{
				"type":     "object",
				"required": []any{"name"},
				"properties": map[string]any{
					"name": map[string]any{
						"type":        "string",
						"description": "Name of the rule",
					},
				},
			},
		},
		SystemMessageDescription: &core.ToolSystemMessageDescription{
			Prefix: getRequestRuleSystemMessageDescription(params.Rules),
			ExampleArgs: []any{
				[]any{"name", "rule_name"},
			},
		},
		DefaultToolPolicy: terminal_security.ToolPolicyDisabled,
	}, nil
}
