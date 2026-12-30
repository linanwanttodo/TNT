// 文件用途：alwaysApply 规则应用测试（嵌套目录规则、消息内文件引用、off 策略覆盖）。
// 来源：core/llm/rules/alwaysApplyRules.vitest.ts
package rules

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

func TestAlwaysApplyRulesApplication(t *testing.T) {
	alwaysApplyRule := core.RuleWithSource{
		RuleMetadata: core.RuleMetadata{
			Name:        "Always Apply Rule",
			AlwaysApply: ruleBoolPtr(true),
			Source:      "rules-block",
			SourceFile:  ".tnt/always-apply.md",
		},
		Rule: "This rule should always be applied",
	}
	nestedDirRule := core.RuleWithSource{
		RuleMetadata: core.RuleMetadata{
			Name:       "Nested Directory Rule",
			Source:     "rules-block",
			SourceFile: "nested-folder/rules.md",
		},
		Rule: "This rule applies to files in the nested directory",
	}
	simpleMessage := core.ChatMessage{Role: "user", Content: "Can you help me understand how this works?"}

	t.Run("should apply alwaysApply rules even with no file references", func(t *testing.T) {
		got := GetApplicableRules(&simpleMessage, []core.RuleWithSource{alwaysApplyRule, nestedDirRule}, nil, nil)
		if len(got) != 1 || !containsRuleName(got, "Always Apply Rule") || containsRuleName(got, "Nested Directory Rule") {
			t.Fatalf("got %v", ruleNames(got))
		}
	})

	nestedFileContext := ruleFileContext("context1", "nested-folder/example.ts", "export const example = () => {...}", "example.ts", "Example file")
	t.Run("should apply nested directory rules to files in that directory", func(t *testing.T) {
		got := GetApplicableRules(nil, []core.RuleWithSource{alwaysApplyRule, nestedDirRule}, []core.ContextItemWithID{nestedFileContext}, nil)
		if len(got) != 2 || !containsRuleName(got, "Always Apply Rule") || !containsRuleName(got, "Nested Directory Rule") {
			t.Fatalf("got %v", ruleNames(got))
		}
	})

	outsideFileContext := ruleFileContext("context2", "src/utils/helper.ts", "export const helper = () => {...}", "helper.ts", "Helper utility")
	t.Run("should NOT apply nested directory rules to files outside that directory", func(t *testing.T) {
		got := GetApplicableRules(nil, []core.RuleWithSource{alwaysApplyRule, nestedDirRule}, []core.ContextItemWithID{outsideFileContext}, nil)
		if len(got) != 1 || !containsRuleName(got, "Always Apply Rule") || containsRuleName(got, "Nested Directory Rule") {
			t.Fatalf("got %v", ruleNames(got))
		}
	})

	messageWithFile := core.ChatMessage{
		Role:    "user",
		Content: "Can you help with this file?\n```ts nested-folder/example.ts\nexport const example = () => {...}\n```",
	}
	t.Run("should correctly apply rules when a file is mentioned in a message", func(t *testing.T) {
		got := GetApplicableRules(&messageWithFile, []core.RuleWithSource{alwaysApplyRule, nestedDirRule}, nil, nil)
		if len(got) != 2 || !containsRuleName(got, "Always Apply Rule") || !containsRuleName(got, "Nested Directory Rule") {
			t.Fatalf("got %v", ruleNames(got))
		}
	})

	t.Run("should always apply rules with alwaysApply regardless of message or context", func(t *testing.T) {
		got := GetApplicableRules(nil, []core.RuleWithSource{alwaysApplyRule}, nil, nil)
		if len(got) != 1 || !containsRuleName(got, "Always Apply Rule") {
			t.Fatalf("no context: got %v", ruleNames(got))
		}
		helloMessage := core.ChatMessage{Role: "user", Content: "Hello, can you help me?"}
		got = GetApplicableRules(&helloMessage, []core.RuleWithSource{alwaysApplyRule}, nil, nil)
		if len(got) != 1 || !containsRuleName(got, "Always Apply Rule") {
			t.Fatalf("hello message: got %v", ruleNames(got))
		}
	})

	globalRule := core.RuleWithSource{
		RuleMetadata: core.RuleMetadata{
			Name:        "Global Rule",
			AlwaysApply: ruleBoolPtr(true),
			Source:      "rules-block",
			SourceFile:  "src/some/path.md",
		},
		Rule: "This rule has alwaysApply: true but is blocked by rulePolicies",
	}
	t.Run("should respect 'off' rulePolicies over alwaysApply when there are no file paths", func(t *testing.T) {
		got := GetApplicableRules(&simpleMessage, []core.RuleWithSource{globalRule}, nil, RulePolicies{"Global Rule": RulePolicyOff})
		if len(got) != 0 || containsRuleName(got, "Global Rule") {
			t.Fatalf("got %v", ruleNames(got))
		}
	})
}
