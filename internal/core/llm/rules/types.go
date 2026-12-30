// 文件用途：规则策略类型（on/off 开关表）。
// 来源：core/llm/rules/types.ts
package rules

// RulePolicy 是单条规则的策略开关。
type RulePolicy string

const (
	// RulePolicyOn 表示策略开启（按正常匹配逻辑生效）。
	RulePolicyOn RulePolicy = "on"
	// RulePolicyOff 表示策略关闭（永不应用）。
	RulePolicyOff RulePolicy = "off"
)

// RulePolicies 按规则名映射策略。
type RulePolicies map[string]RulePolicy
