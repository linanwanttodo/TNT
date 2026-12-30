// 来源：packages/config-yaml/src/markdown/createMarkdownRule.vitest.ts
package markdown

import (
	"reflect"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/interfaces"
)

func TestSanitizeRuleName(t *testing.T) {
	cases := map[string]string{
		"My Test Rule":          "my-test-rule",
		"Rule with @#$% chars":  "rule-with-chars",
		"Multiple   spaces":     "multiple-spaces",
		"UPPERCASE-rule":        "uppercase-rule",
		"already-sanitized":     "already-sanitized",
		"":                      "",
		"   ":                   "",
		"123":                   "123",
		"rule-with-numbers-123": "rule-with-numbers-123",
	}
	for input, want := range cases {
		if got := SanitizeRuleName(input); got != want {
			t.Errorf("SanitizeRuleName(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestCreateMarkdownWithFrontmatter(t *testing.T) {
	t.Run("creates formatted markdown", func(t *testing.T) {
		frontmatter := RuleFrontmatterOutput{
			Name:        stringPtr("Test Rule"),
			Description: stringPtr("A test rule"),
			Globs:       "*.ts",
		}
		markdown := "# Test Rule\n\nThis is a test rule."
		result := CreateMarkdownWithFrontmatter(frontmatter, markdown)
		for _, want := range []string{"name: Test Rule", "description: A test rule", "globs:", "*.ts", "---\n\n# Test Rule\n\nThis is a test rule."} {
			if !strings.Contains(result, want) {
				t.Errorf("result %q missing %q", result, want)
			}
		}
	})

	t.Run("empty frontmatter", func(t *testing.T) {
		result := CreateMarkdownWithFrontmatter(RuleFrontmatterOutput{}, "# Simple Rule\n\nJust markdown content.")
		want := "---\n{}\n---\n\n# Simple Rule\n\nJust markdown content."
		if result != want {
			t.Fatalf("result =\n%s\nwant =\n%s", result, want)
		}
	})

	t.Run("roundtrip", func(t *testing.T) {
		originalFrontmatter := RuleFrontmatterOutput{
			Name:        stringPtr("Roundtrip Test"),
			Description: stringPtr("Testing roundtrip parsing"),
			Globs:       []any{"*.js", "*.ts"},
			AlwaysApply: boolPtr(true),
		}
		originalMarkdown := "# Roundtrip Test\n\nThis should parse back correctly."
		created := CreateMarkdownWithFrontmatter(originalFrontmatter, originalMarkdown)
		parsed := MarkdownToRule(created, interfaces.FilePackageIdentifier("/path/to/folder"), nil)
		if parsed.Name != "Roundtrip Test" {
			t.Fatalf("name = %q", parsed.Name)
		}
		if parsed.Description == nil || *parsed.Description != "Testing roundtrip parsing" {
			t.Fatalf("description = %v", parsed.Description)
		}
		if !reflect.DeepEqual(parsed.Globs, []any{"*.js", "*.ts"}) {
			t.Fatalf("globs = %#v", parsed.Globs)
		}
		if parsed.AlwaysApply == nil || !*parsed.AlwaysApply {
			t.Fatalf("alwaysApply = %v", parsed.AlwaysApply)
		}
		if parsed.Rule != originalMarkdown {
			t.Fatalf("rule = %q", parsed.Rule)
		}
	})
}

func TestCreateRuleMarkdown(t *testing.T) {
	mockID := interfaces.FilePackageIdentifier("/path/to/folder")

	t.Run("all options", func(t *testing.T) {
		result := CreateRuleMarkdown("Test Rule", "This is the rule content", RuleMarkdownOptions{
			Description: stringPtr("Test description"),
			Globs:       []any{"*.ts", "*.js"},
			AlwaysApply: boolPtr(true),
		})
		parsed := MarkdownToRule(result, mockID, nil)
		if parsed.Description == nil || *parsed.Description != "Test description" {
			t.Fatalf("description = %v", parsed.Description)
		}
		if !reflect.DeepEqual(parsed.Globs, []any{"*.ts", "*.js"}) {
			t.Fatalf("globs = %#v", parsed.Globs)
		}
		if parsed.AlwaysApply == nil || !*parsed.AlwaysApply {
			t.Fatalf("alwaysApply = %v", parsed.AlwaysApply)
		}
		if parsed.Rule != "This is the rule content" {
			t.Fatalf("rule = %q", parsed.Rule)
		}
	})

	t.Run("minimal options", func(t *testing.T) {
		result := CreateRuleMarkdown("Simple Rule", "Simple content")
		parsed := MarkdownToRule(result, mockID, nil)
		if parsed.Description != nil || parsed.Globs != nil || parsed.AlwaysApply != nil {
			t.Fatalf("unexpected fields: %#v", parsed)
		}
		if parsed.Rule != "Simple content" {
			t.Fatalf("rule = %q", parsed.Rule)
		}
	})

	t.Run("string globs", func(t *testing.T) {
		result := CreateRuleMarkdown("String Glob Rule", "Content", RuleMarkdownOptions{Globs: "*.py"})
		parsed := MarkdownToRule(result, mockID, nil)
		if parsed.Globs != "*.py" {
			t.Fatalf("globs = %#v", parsed.Globs)
		}
	})

	t.Run("trims description and globs", func(t *testing.T) {
		result := CreateRuleMarkdown("Trim Test", "Content", RuleMarkdownOptions{
			Description: stringPtr("  spaced description  "),
			Globs:       "  *.ts  ",
		})
		parsed := MarkdownToRule(result, mockID, nil)
		if parsed.Description == nil || *parsed.Description != "spaced description" {
			t.Fatalf("description = %v", parsed.Description)
		}
		if parsed.Globs != "*.ts" {
			t.Fatalf("globs = %#v", parsed.Globs)
		}
	})

	t.Run("alwaysApply false explicitly", func(t *testing.T) {
		result := CreateRuleMarkdown("Always Apply False", "Content", RuleMarkdownOptions{AlwaysApply: boolPtr(false)})
		parsed := MarkdownToRule(result, mockID, nil)
		if parsed.AlwaysApply == nil || *parsed.AlwaysApply {
			t.Fatalf("alwaysApply = %v", parsed.AlwaysApply)
		}
	})
}
