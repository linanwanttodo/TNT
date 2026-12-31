// Exec 前缀规则 DSL：用声明式规则描述命令前缀的裁决，带 justification 与
// match/not_match 自测样例；编译时用样例自测，样例不符合同步报错。
package permissions

import (
	"errors"
	"fmt"
	"strings"
)

// ExecRule 是一条声明式命令前缀规则。Pattern 是命令词前缀（如 ["git", "status"]），
// Decision 是裁决，Justification 是理由，Match/NotMatch 是加载时的自测样例。
type ExecRule struct {
	Pattern       []string         `json:"pattern"`
	Decision      PermissionPolicy `json:"decision"`
	Justification string           `json:"justification,omitempty"`
	Match         []string         `json:"match,omitempty"`
	NotMatch      []string         `json:"notMatch,omitempty"`
}

// ExecRulePattern 校验声明并返回编译后的 Bash 规则形状（前缀 + 通配符）。
func (r ExecRule) ExecRulePattern() (string, error) {
	if len(r.Pattern) == 0 {
		return "", errors.New("exec rule needs at least one pattern word")
	}
	if r.Decision != PermissionAllow && r.Decision != PermissionAsk && r.Decision != PermissionExclude {
		return "", fmt.Errorf("exec rule decision %q must be allow, ask or exclude", r.Decision)
	}
	for _, word := range r.Pattern {
		if word == "" || strings.ContainsAny(word, "*? \t\r\n;|&<>`$()") {
			return "", fmt.Errorf("exec rule pattern word %q must be a plain command word", word)
		}
	}
	return strings.Join(r.Pattern, " ") + "*", nil
}

// ExecRuleMatches 报告一条命令是否命中已编译的规则。
func ExecRuleMatches(policy ToolPermissionPolicy, command string) bool {
	return MatchesToolPattern("Bash", policy.Tool, map[string]any{"command": command}, policy.Permission)
}

// Compile 把规则编译为策略并跑自测样例；样例不符合同步报错。
func (r ExecRule) Compile() (ToolPermissionPolicy, error) {
	shape, err := r.ExecRulePattern()
	if err != nil {
		return ToolPermissionPolicy{}, err
	}
	policy, err := ParseToolPattern("Bash("+shape+")", r.Decision)
	if err != nil {
		return ToolPermissionPolicy{}, err
	}
	policy.Justification = strings.TrimSpace(r.Justification)
	for _, example := range r.Match {
		if !ExecRuleMatches(policy, example) {
			return ToolPermissionPolicy{}, fmt.Errorf("exec rule %q: match example %q did not match", shape, example)
		}
	}
	for _, example := range r.NotMatch {
		if ExecRuleMatches(policy, example) {
			return ToolPermissionPolicy{}, fmt.Errorf("exec rule %q: not_match example %q matched", shape, example)
		}
	}
	return policy, nil
}

// ParseExecRules 编译一组声明式规则；任何一条无效或自测失败都直接报错。
func ParseExecRules(rules []ExecRule) ([]ToolPermissionPolicy, error) {
	policies := make([]ToolPermissionPolicy, 0, len(rules))
	for _, rule := range rules {
		policy, err := rule.Compile()
		if err != nil {
			return nil, err
		}
		policies = append(policies, policy)
	}
	return policies, nil
}
