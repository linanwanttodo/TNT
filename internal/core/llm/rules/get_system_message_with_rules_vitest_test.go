// 文件用途：规则同目录 glob 匹配、规则策略与内容正则匹配测试。
// 来源：core/llm/rules/getSystemMessageWithRules.vitest.ts
package rules

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

func TestRuleColocationGlobMatching(t *testing.T) {
	t.Run("should restrict rules by their directory when no globs specified", func(t *testing.T) {
		componentRule := core.RuleWithSource{
			RuleMetadata: core.RuleMetadata{
				Name:       "Components Rule",
				Source:     "rules-block",
				SourceFile: "src/components/rules.md",
			},
			Rule: "Use functional components with hooks",
		}
		matchingFiles := []string{"src/components/Button.tsx", "src/components/Form.jsx"}
		if !ShouldApplyRule(componentRule, matchingFiles, nil, nil) {
			t.Fatal("expected matching files to apply")
		}
		nonMatchingFiles := []string{"src/utils/helpers.ts", "src/redux/slice.ts"}
		if ShouldApplyRule(componentRule, nonMatchingFiles, nil, nil) {
			t.Fatal("expected non-matching files not to apply")
		}
	})

	t.Run("should combine directory restriction with explicit globs", func(t *testing.T) {
		tsxComponentRule := core.RuleWithSource{
			RuleMetadata: core.RuleMetadata{
				Name:       "TSX Components Rule",
				Globs:      "**/*.tsx",
				Source:     "rules-block",
				SourceFile: "src/components/rules.md",
			},
			Rule: "Use TypeScript with React components",
		}
		if !ShouldApplyRule(tsxComponentRule, []string{"src/components/Button.tsx", "src/components/Form.tsx"}, nil, nil) {
			t.Fatal("expected tsx files in directory to match")
		}
		if ShouldApplyRule(tsxComponentRule, []string{"src/components/OldButton.jsx"}, nil, nil) {
			t.Fatal("expected non-tsx file not to match")
		}
		if ShouldApplyRule(tsxComponentRule, []string{"src/pages/Home.tsx", "src/App.tsx"}, nil, nil) {
			t.Fatal("expected tsx files outside directory not to match")
		}
	})

	t.Run("should apply root-level rules to all files", func(t *testing.T) {
		rootRule := core.RuleWithSource{
			RuleMetadata: core.RuleMetadata{
				Name:       "Root Rule",
				Source:     "rules-block",
				SourceFile: "/path/to/repo/.tnt/rules.md",
			},
			Rule: "Follow project standards",
		}
		files := []string{"src/components/Button.tsx", "src/redux/slice.ts", "src/utils/helpers.ts"}
		if !ShouldApplyRule(rootRule, files, nil, nil) {
			t.Fatal("expected root rule to apply to all files")
		}
	})

	t.Run("should respect alwaysApply override regardless of directory", func(t *testing.T) {
		alwaysApplyRule := core.RuleWithSource{
			RuleMetadata: core.RuleMetadata{
				Name:        "Always Apply Rule",
				AlwaysApply: ruleBoolPtr(true),
				Source:      "rules-block",
				SourceFile:  "src/specific/rules.md",
			},
			Rule: "Follow these guidelines always",
		}
		files := []string{"src/components/Button.tsx", "src/redux/slice.ts", "src/utils/helpers.ts"}
		if !ShouldApplyRule(alwaysApplyRule, files, nil, nil) {
			t.Fatal("expected alwaysApply rule to apply everywhere")
		}
		neverApplyRule := core.RuleWithSource{
			RuleMetadata: core.RuleMetadata{
				Name:        "Never Apply Rule",
				AlwaysApply: ruleBoolPtr(false),
				Source:      "rules-block",
				SourceFile:  "src/specific/rules.md",
			},
			Rule: "This rule should never apply",
		}
		if ShouldApplyRule(neverApplyRule, files, nil, nil) {
			t.Fatal("expected neverApply rule not to apply")
		}
	})

	t.Run("should support complex directory + glob combinations", func(t *testing.T) {
		testExclusionRule := core.RuleWithSource{
			RuleMetadata: core.RuleMetadata{
				Name:       "Test Exclusion Rule",
				Globs:      []string{"**/*.ts", "!**/*.test.ts", "!**/*.spec.ts"},
				Source:     "rules-block",
				SourceFile: "src/utils/rules.md",
			},
			Rule: "Apply to TS files but not test files",
		}
		if !ShouldApplyRule(testExclusionRule, []string{"src/utils/helpers.ts"}, nil, nil) {
			t.Fatal("expected regular ts file in utils to match")
		}
		if ShouldApplyRule(testExclusionRule, []string{"src/utils/helpers.test.ts"}, nil, nil) {
			t.Fatal("expected test ts file not to match")
		}
		if ShouldApplyRule(testExclusionRule, []string{"src/models/user.ts"}, nil, nil) {
			t.Fatal("expected file outside utils not to match")
		}
	})
}

func TestRulePolicies(t *testing.T) {
	componentRule := core.RuleWithSource{
		RuleMetadata: core.RuleMetadata{
			Name:       "Components Rule",
			Source:     "rules-block",
			SourceFile: "src/components/rules.md",
		},
		Rule: "Use functional components with hooks",
	}
	testFiles := []string{"src/components/Button.tsx"}
	nonMatchingFiles := []string{"src/utils/helpers.ts"}

	t.Run("should never apply rules with 'off' policy regardless of file paths", func(t *testing.T) {
		rulePolicies := RulePolicies{"Components Rule": RulePolicyOff}
		if ShouldApplyRule(componentRule, testFiles, rulePolicies, nil) {
			t.Fatal("expected off policy to block rule")
		}
		alwaysApplyRule := core.RuleWithSource{
			RuleMetadata: core.RuleMetadata{
				Name:        "Always Apply Rule",
				AlwaysApply: ruleBoolPtr(true),
				Source:      "rules-block",
				SourceFile:  "src/components/rules.md",
			},
			Rule: "This rule would normally always apply",
		}
		offPolicies := RulePolicies{"Always Apply Rule": RulePolicyOff}
		if ShouldApplyRule(alwaysApplyRule, testFiles, offPolicies, nil) {
			t.Fatal("expected off policy to override alwaysApply")
		}
	})

	t.Run("should apply 'on' policy rules based on normal matching logic", func(t *testing.T) {
		rulePolicies := RulePolicies{"Components Rule": RulePolicyOn}
		if !ShouldApplyRule(componentRule, testFiles, rulePolicies, nil) {
			t.Fatal("expected matching files to apply")
		}
		if ShouldApplyRule(componentRule, nonMatchingFiles, rulePolicies, nil) {
			t.Fatal("expected non-matching files not to apply")
		}
	})

	t.Run("should use default behavior when no policy is specified", func(t *testing.T) {
		rulePolicies := RulePolicies{}
		if !ShouldApplyRule(componentRule, testFiles, rulePolicies, nil) {
			t.Fatal("expected matching files to apply")
		}
		if ShouldApplyRule(componentRule, nonMatchingFiles, rulePolicies, nil) {
			t.Fatal("expected non-matching files not to apply")
		}
	})

	t.Run("should handle policy interaction with global rules", func(t *testing.T) {
		rootRule := core.RuleWithSource{
			RuleMetadata: core.RuleMetadata{
				Name:       "Root Rule",
				Source:     "rules-block",
				SourceFile: "/my/project/.tnt/rules.md",
			},
			Rule: "Follow project standards",
		}
		if ShouldApplyRule(rootRule, testFiles, RulePolicies{"Root Rule": RulePolicyOff}, nil) {
			t.Fatal("expected off policy to override global rule")
		}
		if !ShouldApplyRule(rootRule, testFiles, RulePolicies{"Root Rule": RulePolicyOn}, nil) {
			t.Fatal("expected on policy to keep global rule behavior")
		}
	})

	t.Run("should prioritize 'off' policy over alwaysApply and directory restrictions", func(t *testing.T) {
		complexRule := core.RuleWithSource{
			RuleMetadata: core.RuleMetadata{
				Name:        "Complex Rule",
				AlwaysApply: ruleBoolPtr(true),
				Globs:       "**/*.ts",
				Source:      "rules-block",
				SourceFile:  "src/utils/rules.md",
			},
			Rule: "This rule has complex matching logic",
		}
		if ShouldApplyRule(complexRule, []string{"src/utils/test.ts"}, RulePolicies{"Complex Rule": RulePolicyOff}, nil) {
			t.Fatal("expected off policy to win over everything")
		}
	})
}

func TestContentPatternMatching(t *testing.T) {
	t.Run("should apply rules when file content matches pattern", func(t *testing.T) {
		reactComponentRule := core.RuleWithSource{
			RuleMetadata: core.RuleMetadata{
				Name:       "React Component Rule",
				Regex:      "export (function|const) \\w+.*\\(",
				Source:     "rules-block",
				SourceFile: "src/components/rules.md",
			},
			Rule: "Follow React component standards",
		}
		filePath := "src/components/Button.tsx"
		fileContents := map[string]string{
			filePath: "export function Button() { return <button>Click me</button> }",
		}
		if !ShouldApplyRule(reactComponentRule, []string{filePath}, nil, fileContents) {
			t.Fatal("expected matching content to apply rule")
		}
		nonMatchingContents := map[string]string{
			filePath: "import React from 'react'; // Just an import, not a component",
		}
		if ShouldApplyRule(reactComponentRule, []string{filePath}, nil, nonMatchingContents) {
			t.Fatal("expected non-matching content not to apply rule")
		}
	})

	t.Run("should support multiple regex as an array", func(t *testing.T) {
		multiPatternRule := core.RuleWithSource{
			RuleMetadata: core.RuleMetadata{
				Name:       "Multi-Pattern Rule",
				Regex:      []string{"function\\s+\\w+", "class\\s+\\w+"},
				Source:     "rules-block",
				SourceFile: "src/utils/rules.md",
			},
			Rule: "Apply to functions or classes",
		}
		filePath := "src/utils/helper.ts"
		if !ShouldApplyRule(multiPatternRule, []string{filePath}, nil, map[string]string{
			filePath: "function formatDate(date) { return date.toISOString(); }",
		}) {
			t.Fatal("expected function content to match")
		}
		if !ShouldApplyRule(multiPatternRule, []string{filePath}, nil, map[string]string{
			filePath: "class DateFormatter { format(date) { return date.toISOString(); } }",
		}) {
			t.Fatal("expected class content to match")
		}
		if ShouldApplyRule(multiPatternRule, []string{filePath}, nil, map[string]string{
			filePath: "const PI = 3.14159;",
		}) {
			t.Fatal("expected non-matching content not to match")
		}
	})

	t.Run("should apply rules based on both globs and regex when both are specified", func(t *testing.T) {
		typescriptClassRule := core.RuleWithSource{
			RuleMetadata: core.RuleMetadata{
				Name:       "TypeScript Class Rule",
				Globs:      "**/*.ts",
				Regex:      "class\\s+\\w+",
				Source:     "rules-block",
				SourceFile: "src/models/rules.md",
			},
			Rule: "Follow class standards in TypeScript",
		}
		tsFilePath := "src/models/User.ts"
		jsFilePath := "src/models/Product.js"
		if !ShouldApplyRule(typescriptClassRule, []string{tsFilePath}, nil, map[string]string{
			tsFilePath: "export class User { constructor(public name: string) {} }",
		}) {
			t.Fatal("expected ts file with class to match")
		}
		if ShouldApplyRule(typescriptClassRule, []string{tsFilePath}, nil, map[string]string{
			tsFilePath: "export const createUser = (name: string) => ({ name });",
		}) {
			t.Fatal("expected ts file without class not to match")
		}
		if ShouldApplyRule(typescriptClassRule, []string{jsFilePath}, nil, map[string]string{
			jsFilePath: "export class Product { constructor(name) { this.name = name; } }",
		}) {
			t.Fatal("expected js file not to match due to glob")
		}
	})

	t.Run("should extract file content from messages for pattern matching", func(t *testing.T) {
		arrowFunctionRule := core.RuleWithSource{
			RuleMetadata: core.RuleMetadata{
				Name:       "Arrow Function Rule",
				Regex:      "const\\s+\\w+\\s*=\\s*\\(",
				Source:     "rules-block",
				SourceFile: "src/utils/rules.md",
			},
			Rule: "Use arrow functions for better this binding",
		}
		messageWithArrowFn := core.ChatMessage{
			Role:    "user",
			Content: "Can you check this code?\n```typescript src/utils/formatter.ts\nconst format = (date) => {\n  return date.toISOString();\n};\n```",
		}
		contextItem := ruleFileContext("formatter", "src/utils/formatter.ts", "const format = (date) => {\n  return date.toISOString();\n};", "formatter.ts", "Utility formatter")
		got := GetApplicableRules(&messageWithArrowFn, []core.RuleWithSource{arrowFunctionRule}, []core.ContextItemWithID{contextItem}, nil)
		if len(got) != 1 || got[0].Name != "Arrow Function Rule" {
			t.Fatalf("expected rule to apply, got %v", ruleNames(got))
		}

		messageWithoutArrowFn := core.ChatMessage{
			Role:    "user",
			Content: "Can you check this code?\n```typescript src/utils/formatter.ts\nfunction format(date) {\n  return date.toISOString();\n}\n```",
		}
		nonMatchingContextItem := ruleFileContext("formatter2", "src/utils/formatter.ts", "function format(date) {\n  return date.toISOString();\n}", "formatter.ts", "Utility formatter")
		got = GetApplicableRules(&messageWithoutArrowFn, []core.RuleWithSource{arrowFunctionRule}, []core.ContextItemWithID{nonMatchingContextItem}, nil)
		if len(got) != 0 {
			t.Fatalf("expected no rule, got %v", ruleNames(got))
		}
	})

	t.Run("should handle invalid regex gracefully", func(t *testing.T) {
		invalidRegexRule := core.RuleWithSource{
			RuleMetadata: core.RuleMetadata{
				Name:       "Invalid Regex Rule",
				Regex:      "([unclosed parenthesis",
				Source:     "rules-block",
				SourceFile: "src/utils/rules.md",
			},
			Rule: "This rule has an invalid regex pattern",
		}
		filePath := "src/utils/helper.ts"
		fileContents := map[string]string{filePath: "function helper() { return true; }"}
		if ShouldApplyRule(invalidRegexRule, []string{filePath}, nil, fileContents) {
			t.Fatal("expected invalid regex not to apply rule")
		}
	})

	t.Run("should respect directory restrictions for pattern rules", func(t *testing.T) {
		nestedPatternRule := core.RuleWithSource{
			RuleMetadata: core.RuleMetadata{
				Name:       "Nested Pattern Rule",
				Regex:      "interface\\s+\\w+",
				Source:     "rules-block",
				SourceFile: "src/models/rules.md",
			},
			Rule: "Apply only to model files with interfaces",
		}
		modelFilePath := "src/models/User.ts"
		modelContents := map[string]string{
			modelFilePath: "export interface User { id: string; name: string; }",
		}
		if !ShouldApplyRule(nestedPatternRule, []string{modelFilePath}, nil, modelContents) {
			t.Fatal("expected matching file in directory to apply")
		}
		utilFilePath := "src/utils/types.ts"
		utilContents := map[string]string{
			utilFilePath: "export interface Config { apiUrl: string; timeout: number; }",
		}
		if ShouldApplyRule(nestedPatternRule, []string{utilFilePath}, nil, utilContents) {
			t.Fatal("expected file outside directory not to apply")
		}
	})
}
