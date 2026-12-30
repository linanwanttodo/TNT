// 文件用途：规则同目录 glob 匹配测试（通用/目录规则/负向 glob/多文件）。
// 来源：core/llm/rules/ruleColocation.vitest.ts
package rules

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

func TestRuleColocationGlobPatterns(t *testing.T) {
	rules := map[string]core.RuleWithSource{
		"generalRule": {
			RuleMetadata: core.RuleMetadata{
				Name:       "General Rule",
				Source:     "colocated-markdown",
				SourceFile: "src/rules.md",
			},
			Rule: "Follow coding standards",
		},
		"reduxRule": {
			RuleMetadata: core.RuleMetadata{
				Name:       "Redux Rule",
				Globs:      "src/redux/**/*.{ts,tsx}",
				Source:     "colocated-markdown",
				SourceFile: "src/redux/rules.md",
			},
			Rule: "Use Redux Toolkit",
		},
		"componentRule": {
			RuleMetadata: core.RuleMetadata{
				Name:       "Component Rule",
				Globs:      []string{"src/components/**/*.tsx", "src/components/**/*.jsx"},
				Source:     "colocated-markdown",
				SourceFile: "src/components/rules.md",
			},
			Rule: "Use functional components",
		},
		"alwaysApplyRule": {
			RuleMetadata: core.RuleMetadata{
				Name:        "Always Apply Rule",
				AlwaysApply: ruleBoolPtr(true),
				Globs:       "src/specific/**/*.ts",
				Source:      "colocated-markdown",
				SourceFile:  ".tnt/rules.md",
			},
			Rule: "Follow these guidelines always",
		},
		"neverApplyRule": {
			RuleMetadata: core.RuleMetadata{
				Name:        "Never Apply Rule",
				AlwaysApply: ruleBoolPtr(false),
				Source:      "colocated-markdown",
				SourceFile:  ".tnt/rules.md",
			},
			Rule: "This rule should only apply to matching files",
		},
		"conditionalRule": {
			RuleMetadata: core.RuleMetadata{
				Name:        "Conditional Rule",
				AlwaysApply: ruleBoolPtr(false),
				Globs:       "src/utils/**/*.ts",
				Source:      "colocated-markdown",
				SourceFile:  "src/utils/rules.md",
			},
			Rule: "Apply only to matching files",
		},
	}

	t.Run("should apply general rules (no globs) to any file", func(t *testing.T) {
		paths := []string{"src/app.ts", "src/redux/slice.ts", "src/components/Button.tsx"}
		if !ShouldApplyRule(rules["generalRule"], paths, nil, nil) {
			t.Fatal("expected general rule to apply")
		}
	})

	t.Run("should apply redux rules to files in redux directory", func(t *testing.T) {
		paths := []string{"src/redux/slice.ts", "src/redux/store.tsx"}
		if !ShouldApplyRule(rules["reduxRule"], paths, nil, nil) {
			t.Fatal("expected redux rule to apply")
		}
	})

	t.Run("should not apply redux rules to files outside redux directory", func(t *testing.T) {
		paths := []string{"src/app.ts", "src/components/Button.tsx"}
		if ShouldApplyRule(rules["reduxRule"], paths, nil, nil) {
			t.Fatal("expected redux rule not to apply")
		}
	})

	t.Run("should apply component rules to component files", func(t *testing.T) {
		paths := []string{"src/components/Button.tsx", "src/components/Form.jsx"}
		if !ShouldApplyRule(rules["componentRule"], paths, nil, nil) {
			t.Fatal("expected component rule to apply")
		}
	})

	t.Run("should not apply component rules to non-component files", func(t *testing.T) {
		paths := []string{"src/redux/slice.ts", "src/components/utils.ts"}
		if ShouldApplyRule(rules["componentRule"], paths, nil, nil) {
			t.Fatal("expected component rule not to apply")
		}
	})

	t.Run("should always apply rules with alwaysApply: true regardless of file path", func(t *testing.T) {
		paths := []string{"src/app.ts", "not/matching/anything.js"}
		if !ShouldApplyRule(rules["alwaysApplyRule"], paths, nil, nil) {
			t.Fatal("expected alwaysApply rule to apply")
		}
	})

	t.Run("should not apply rules with alwaysApply: false and no globs", func(t *testing.T) {
		paths := []string{"src/app.ts", "not/matching/anything.js"}
		if ShouldApplyRule(rules["neverApplyRule"], paths, nil, nil) {
			t.Fatal("expected neverApply rule not to apply")
		}
	})

	t.Run("should apply rules with alwaysApply: false only when globs match", func(t *testing.T) {
		if !ShouldApplyRule(rules["conditionalRule"], []string{"src/utils/helper.ts"}, nil, nil) {
			t.Fatal("expected conditional rule to apply for matching path")
		}
		if ShouldApplyRule(rules["conditionalRule"], []string{"src/app.ts"}, nil, nil) {
			t.Fatal("expected conditional rule not to apply for non-matching path")
		}
	})

	nestedRule := core.RuleWithSource{
		RuleMetadata: core.RuleMetadata{
			Name:       "Nested Rule",
			Globs:      "src/features/auth/utils/**/*.ts",
			Source:     "colocated-markdown",
			SourceFile: "src/features/auth/utils/rules.md",
		},
		Rule: "Follow nested module standards",
	}
	t.Run("should apply nested rules to files in the same directory and subdirectories", func(t *testing.T) {
		paths := []string{
			"src/features/auth/utils/helpers.ts",
			"src/features/auth/utils/validation.ts",
			"src/features/auth/utils/nested/more.ts",
		}
		if !ShouldApplyRule(nestedRule, paths, nil, nil) {
			t.Fatal("expected nested rule to apply")
		}
	})
	t.Run("should not apply nested rules to files outside that directory structure", func(t *testing.T) {
		paths := []string{
			"src/features/auth/components/Login.tsx",
			"src/features/profile/utils/helpers.ts",
		}
		if ShouldApplyRule(nestedRule, paths, nil, nil) {
			t.Fatal("expected nested rule not to apply")
		}
	})

	mixedRule := core.RuleWithSource{
		RuleMetadata: core.RuleMetadata{
			Name:       "Mixed Files Rule",
			Globs:      "src/**/[!.]*.ts",
			Source:     "colocated-markdown",
			SourceFile: "src/rules.md",
		},
		Rule: "Apply to ts files but not test files",
	}
	t.Run("should apply to matching files that are not excluded", func(t *testing.T) {
		paths := []string{"src/utils/helper.ts", "src/components/utils.ts"}
		if !ShouldApplyRule(mixedRule, paths, nil, nil) {
			t.Fatal("expected mixed rule to apply")
		}
	})

	t.Run("should not apply to test files with correct pattern matching", func(t *testing.T) {
		testExclusionRule := core.RuleWithSource{
			RuleMetadata: core.RuleMetadata{
				Name:        "Test Exclusion Rule",
				Globs:       []string{"src/**/*.ts", "!src/**/*.test.ts", "!src/**/*.spec.ts"},
				AlwaysApply: ruleBoolPtr(false),
				Source:      "colocated-markdown",
				SourceFile:  "src/rules.md",
			},
			Rule: "Don't apply to test files",
		}
		if !ShouldApplyRule(testExclusionRule, []string{"src/utils/helper.ts"}, nil, nil) {
			t.Fatal("expected non-test file to match")
		}
	})

	t.Run("should apply if at least one file matches and is not excluded", func(t *testing.T) {
		paths := []string{"src/utils/helper.ts", "src/utils/helper.test.ts"}
		if !ShouldApplyRule(mixedRule, paths, nil, nil) {
			t.Fatal("expected mixed rule to apply when at least one file matches")
		}
	})
}
