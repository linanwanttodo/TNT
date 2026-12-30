// 文件用途：alwaysApply 行为测试（true 恒应用、false 需 glob 命中、undefined 默认全局/按 glob）。
// 来源：core/llm/rules/alwaysApply.vitest.ts
package rules

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

func ruleBoolPtr(v bool) *bool { return &v }

func ruleFileContext(itemID, path, content, name, description string) core.ContextItemWithID {
	return core.ContextItemWithID{
		ContextItem: core.ContextItem{
			Content:     content,
			Name:        name,
			Description: description,
			URI:         &core.ContextItemUri{Type: "file", Value: path},
		},
		ID: core.ContextItemID{ProviderTitle: "file", ItemID: itemID},
	}
}

func ruleNames(rules []core.RuleWithSource) []string {
	out := make([]string, 0, len(rules))
	for _, r := range rules {
		out = append(out, r.Name)
	}
	return out
}

func containsRuleName(rules []core.RuleWithSource, name string) bool {
	for _, r := range rules {
		if r.Name == name {
			return true
		}
	}
	return false
}

func TestAlwaysApplyBehavior(t *testing.T) {
	matchingFileContext := ruleFileContext("match1", "src/components/Button.tsx", "export const Button = () => {...}", "Button.tsx", "Component file")
	nonMatchingFileContext := ruleFileContext("nonmatch1", "src/utils/helper.js", "export const helper = () => {...}", "helper.js", "Helper file")
	messageWithoutFile := core.ChatMessage{Role: "user", Content: "Can you help me understand how this works?"}

	alwaysApplyRule := core.RuleWithSource{
		RuleMetadata: core.RuleMetadata{
			Name:        "Always Apply Rule",
			AlwaysApply: ruleBoolPtr(true),
			Globs:       "**/*.tsx",
			Source:      "rules-block",
			SourceFile:  ".tnt/rules.md",
		},
		Rule: "This rule should always be applied",
	}

	t.Run("alwaysApply: true - Always include the rule, regardless of file context", func(t *testing.T) {
		got := GetApplicableRules(&messageWithoutFile, []core.RuleWithSource{alwaysApplyRule}, nil, nil)
		if len(got) != 1 || got[0].Name != "Always Apply Rule" {
			t.Fatalf("no context: got %v", ruleNames(got))
		}
		got = GetApplicableRules(nil, []core.RuleWithSource{alwaysApplyRule}, []core.ContextItemWithID{matchingFileContext}, nil)
		if len(got) != 1 || got[0].Name != "Always Apply Rule" {
			t.Fatalf("matching file: got %v", ruleNames(got))
		}
		got = GetApplicableRules(nil, []core.RuleWithSource{alwaysApplyRule}, []core.ContextItemWithID{nonMatchingFileContext}, nil)
		if len(got) != 1 || got[0].Name != "Always Apply Rule" {
			t.Fatalf("non-matching file: got %v", ruleNames(got))
		}
	})

	conditionalRule := core.RuleWithSource{
		RuleMetadata: core.RuleMetadata{
			Name:        "Conditional Rule",
			AlwaysApply: ruleBoolPtr(false),
			Globs:       "**/*.tsx",
			Source:      "rules-block",
			SourceFile:  ".tnt/rules.md",
		},
		Rule: "Apply only to matching files",
	}
	neverApplyRule := core.RuleWithSource{
		RuleMetadata: core.RuleMetadata{
			Name:        "Never Apply Rule",
			AlwaysApply: ruleBoolPtr(false),
			Source:      "rules-block",
			SourceFile:  ".tnt/rules.md",
		},
		Rule: "This rule should never apply",
	}

	t.Run("alwaysApply: false - Only include if globs exist AND match file context", func(t *testing.T) {
		got := GetApplicableRules(&messageWithoutFile, []core.RuleWithSource{conditionalRule, neverApplyRule}, nil, nil)
		if len(got) != 0 {
			t.Fatalf("no context: got %v", ruleNames(got))
		}
		got = GetApplicableRules(nil, []core.RuleWithSource{conditionalRule, neverApplyRule}, []core.ContextItemWithID{matchingFileContext}, nil)
		if len(got) != 1 || got[0].Name != "Conditional Rule" || containsRuleName(got, "Never Apply Rule") {
			t.Fatalf("matching file: got %v", ruleNames(got))
		}
		got = GetApplicableRules(nil, []core.RuleWithSource{conditionalRule, neverApplyRule}, []core.ContextItemWithID{nonMatchingFileContext}, nil)
		if len(got) != 0 {
			t.Fatalf("non-matching file: got %v", ruleNames(got))
		}
	})

	defaultNoGlobsRule := core.RuleWithSource{
		RuleMetadata: core.RuleMetadata{
			Name:       "Default No Globs Rule",
			Source:     "rules-block",
			SourceFile: ".tnt/rules.md",
		},
		Rule: "Default rule with no globs",
	}
	defaultWithGlobsRule := core.RuleWithSource{
		RuleMetadata: core.RuleMetadata{
			Name:       "Default With Globs Rule",
			Source:     "rules-block",
			SourceFile: ".tnt/rules.md",
			Globs:      "**/*.tsx",
		},
		Rule: "Default rule with globs",
	}

	t.Run("alwaysApply: undefined - Default behavior: include if no globs exist OR globs exist and match", func(t *testing.T) {
		got := GetApplicableRules(&messageWithoutFile, []core.RuleWithSource{defaultNoGlobsRule, defaultWithGlobsRule}, nil, nil)
		if len(got) != 1 || got[0].Name != "Default No Globs Rule" || containsRuleName(got, "Default With Globs Rule") {
			t.Fatalf("no context: got %v", ruleNames(got))
		}
		got = GetApplicableRules(nil, []core.RuleWithSource{defaultNoGlobsRule, defaultWithGlobsRule}, []core.ContextItemWithID{matchingFileContext}, nil)
		if len(got) != 2 || !containsRuleName(got, "Default No Globs Rule") || !containsRuleName(got, "Default With Globs Rule") {
			t.Fatalf("matching file: got %v", ruleNames(got))
		}
		got = GetApplicableRules(nil, []core.RuleWithSource{defaultNoGlobsRule, defaultWithGlobsRule}, []core.ContextItemWithID{nonMatchingFileContext}, nil)
		if len(got) != 1 || got[0].Name != "Default No Globs Rule" || containsRuleName(got, "Default With Globs Rule") {
			t.Fatalf("non-matching file: got %v", ruleNames(got))
		}
	})
}
