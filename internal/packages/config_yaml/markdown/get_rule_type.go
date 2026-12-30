// 依据 rule 的 globs/regex/description/alwaysApply 判定规则类型。
//
// 来源：packages/config-yaml/src/markdown/getRuleType.ts
package markdown

import (
	"strings"

	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas"
)

// RuleType 是规则类型枚举。
type RuleType string

const (
	RuleTypeAlways         RuleType = "Always"
	RuleTypeAutoAttached   RuleType = "Auto Attached"
	RuleTypeAgentRequested RuleType = "Agent Requested"
	RuleTypeManual         RuleType = "Manual"
)

// RuleTypeDescriptions 是各类型的说明文案。
var RuleTypeDescriptions = map[RuleType]string{
	RuleTypeAlways:         "Always included in model context",
	RuleTypeAutoAttached:   "Included when files matching a glob pattern are referenced",
	RuleTypeAgentRequested: "Available to AI, which decides whether to include it. Must provide a description",
	RuleTypeManual:         "Only included when explicitly mentioned using @ruleName",
}

func hasMeaningfulPattern(value any) bool {
	if value == nil {
		return false
	}
	switch v := value.(type) {
	case string:
		return strings.TrimSpace(v) != ""
	case []string:
		return len(v) > 0
	case []any:
		return len(v) > 0
	default:
		return false
	}
}

// GetRuleType 判定规则类型：有 globs/regex → Auto Attached；
// description 且 alwaysApply=false → Agent Requested；alwaysApply=false 无描述 → Manual；否则 Always。
func GetRuleType(rule schemas.RuleObject) RuleType {
	if hasMeaningfulPattern(rule.Globs) || hasMeaningfulPattern(rule.Regex) {
		return RuleTypeAutoAttached
	}

	hasDescription := rule.Description != nil && strings.TrimSpace(*rule.Description) != ""
	alwaysApplyFalse := rule.AlwaysApply != nil && !*rule.AlwaysApply

	if hasDescription && alwaysApplyFalse {
		return RuleTypeAgentRequested
	}
	if alwaysApplyFalse && !hasDescription {
		return RuleTypeManual
	}
	return RuleTypeAlways
}
