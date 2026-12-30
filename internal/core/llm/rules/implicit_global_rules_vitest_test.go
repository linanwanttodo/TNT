// 文件用途：隐式全局规则（alwaysApply/globs 缺省的根级规则）应用测试。
// 来源：core/llm/rules/implicitGlobalRules.vitest.ts
package rules

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

func TestImplicitGlobalRulesApplication(t *testing.T) {
	implicitGlobalRule := core.RuleWithSource{
		RuleMetadata: core.RuleMetadata{
			Name:       "Implicit Global Rule",
			Source:     "rules-block",
			SourceFile: ".tnt/global-rule.md",
		},
		Rule: "This rule should be applied to all messages (implicit global)",
	}
	explicitGlobalRule := core.RuleWithSource{
		RuleMetadata: core.RuleMetadata{
			Name:        "Explicit Global Rule",
			AlwaysApply: ruleBoolPtr(true),
			Source:      "rules-block",
			SourceFile:  ".tnt/explicit-global.md",
		},
		Rule: "This rule should always be applied (explicit global)",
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

	t.Run("should apply rules with no alwaysApply and no globs to all messages, even with no file references", func(t *testing.T) {
		got := GetApplicableRules(&simpleMessage, []core.RuleWithSource{implicitGlobalRule, explicitGlobalRule, nestedDirRule}, nil, nil)
		if len(got) != 2 || !containsRuleName(got, "Implicit Global Rule") || !containsRuleName(got, "Explicit Global Rule") || containsRuleName(got, "Nested Directory Rule") {
			t.Fatalf("got %v", ruleNames(got))
		}
	})

	t.Run("should treat root-level rules with no globs as global rules", func(t *testing.T) {
		rootNoGlobsRule := core.RuleWithSource{
			RuleMetadata: core.RuleMetadata{
				Name:       "Root No Globs Rule",
				Source:     "rules-block",
				SourceFile: ".tnt/rules.md",
			},
			Rule: "This is a root-level rule with no globs",
		}
		got := GetApplicableRules(nil, []core.RuleWithSource{rootNoGlobsRule}, nil, nil)
		if len(got) != 1 || got[0].Name != "Root No Globs Rule" {
			t.Fatalf("got %v", ruleNames(got))
		}
	})

	t.Run("should apply implicit global rules alongside file-specific rules", func(t *testing.T) {
		messageWithFile := core.ChatMessage{
			Role:    "user",
			Content: "Can you help with this file?\n```ts nested-folder/example.ts\nexport const example = () => {...}\n```",
		}
		got := GetApplicableRules(&messageWithFile, []core.RuleWithSource{implicitGlobalRule, explicitGlobalRule, nestedDirRule}, nil, nil)
		if len(got) != 3 || !containsRuleName(got, "Implicit Global Rule") || !containsRuleName(got, "Explicit Global Rule") || !containsRuleName(got, "Nested Directory Rule") {
			t.Fatalf("got %v", ruleNames(got))
		}
	})

	t.Run("should apply implicit global rules for first message without code", func(t *testing.T) {
		firstMessage := core.ChatMessage{Role: "user", Content: "Hello, can you help me?"}
		assistantRule := core.RuleWithSource{
			RuleMetadata: core.RuleMetadata{
				Name:       "Assistant Guidelines",
				Source:     "rules-block",
				SourceFile: ".tnt/rules.md",
			},
			Rule: "SOLID Design Principles - Coding Assistant Guidelines",
		}
		got := GetApplicableRules(&firstMessage, []core.RuleWithSource{assistantRule}, nil, nil)
		if len(got) != 1 || got[0].Name != "Assistant Guidelines" {
			t.Fatalf("got %v", ruleNames(got))
		}
	})
}
