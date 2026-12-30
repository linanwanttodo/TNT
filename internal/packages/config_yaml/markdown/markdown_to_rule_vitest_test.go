// 来源：packages/config-yaml/src/markdown/markdownToRule.vitest.ts
package markdown

import (
	"reflect"
	"testing"

	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/interfaces"
)

func strPtr(s string) *string { return &s }
func boolPtr(b bool) *bool    { return &b }

func TestMarkdownToRule(t *testing.T) {
	mockID := interfaces.FilePackageIdentifier("file:///path/to/file")
	rel := "/path/to/"

	t.Run("convert markdown with frontmatter to rule", func(t *testing.T) {
		content := "---\nglobs: \"**/test/**/*.kt\"\nname: Custom Name\n---\n\n# Test Rule\n\nThis is a test rule."
		result := MarkdownToRule(content, mockID, &rel)
		if result.Rule != "# Test Rule\n\nThis is a test rule." {
			t.Fatalf("rule = %q", result.Rule)
		}
		if result.Globs != "/path/to/**/test/**/*.kt" {
			t.Fatalf("globs = %v", result.Globs)
		}
		if result.Name != "Custom Name" {
			t.Fatalf("name = %q", result.Name)
		}
	})

	t.Run("parse markdown with YAML frontmatter", func(t *testing.T) {
		content := "---\nglobs: \"**/test/**/*.kt\"\n---\n\n# Test Rule\n\nThis is a test rule."
		result := MarkdownToRule(content, mockID, &rel)
		if result.Globs != "/path/to/**/test/**/*.kt" {
			t.Fatalf("globs = %v", result.Globs)
		}
		if result.Rule != "# Test Rule\n\nThis is a test rule." {
			t.Fatalf("rule = %q", result.Rule)
		}
		if result.Name != "to/file" {
			t.Fatalf("name = %q", result.Name)
		}
	})

	t.Run("missing frontmatter", func(t *testing.T) {
		content := "# Test Rule\n\nThis is a test rule without frontmatter."
		result := MarkdownToRule(content, mockID, &rel)
		if result.Globs != "/path/to/**/*" {
			t.Fatalf("globs = %v", result.Globs)
		}
		if result.Rule != content {
			t.Fatalf("rule = %q", result.Rule)
		}
		if result.Name != "to/file" {
			t.Fatalf("name = %q", result.Name)
		}
	})

	t.Run("empty frontmatter", func(t *testing.T) {
		content := "---\n---\n\n# Test Rule\n\nThis is a test rule with empty frontmatter."
		result := MarkdownToRule(content, mockID, &rel)
		if result.Globs != "/path/to/**/*" {
			t.Fatalf("globs = %v", result.Globs)
		}
		if result.Rule != "# Test Rule\n\nThis is a test rule with empty frontmatter." {
			t.Fatalf("rule = %q", result.Rule)
		}
		if result.Name != "to/file" {
			t.Fatalf("name = %q", result.Name)
		}
	})

	t.Run("glob pattern for file extensions", func(t *testing.T) {
		content := "---\nglobs: \"*.ts\"\nname: glob pattern testing\n---\n  \n  # Test Rule\n  \n  This is a test rule."
		result := MarkdownToRule(content, mockID, &rel)
		if result.Globs != "/path/to/**/*.ts" {
			t.Fatalf("globs = %v", result.Globs)
		}
	})

	t.Run("glob pattern for dotfiles", func(t *testing.T) {
		content := "---\nglobs: \".gitignore\"\nname: glob pattern testing\n---\n\n# Test Rule\n\nThis is a test rule."
		result := MarkdownToRule(content, mockID, &rel)
		if result.Globs != "/path/to/**/.gitignore" {
			t.Fatalf("globs = %v", result.Globs)
		}
	})

	t.Run("works in root as base directory", func(t *testing.T) {
		content := "---\nglobs: \"src/**/Dockerfile\"\nname: glob pattern testing\n---\n\n# Test Rule\n\nThis is a test rule."
		result := MarkdownToRule(content, interfaces.FilePackageIdentifier("file:///"), nil)
		if result.Globs != "src/**/Dockerfile" {
			t.Fatalf("globs = %v", result.Globs)
		}
	})

	t.Run("multiple globs", func(t *testing.T) {
		content := "---\nglobs: [\"**/nested/**/deeper/**/*.rs\", \".zshrc1\", \"**abc**\", \"*xyz*\"]\nname: glob pattern testing\n---\n\n# Test Rule\n\nThis is a test rule."
		result := MarkdownToRule(content, mockID, &rel)
		want := []any{
			"/path/to/**/nested/**/deeper/**/*.rs",
			"/path/to/**/.zshrc1",
			"/path/to/**abc**",
			"/path/to/**/*xyz*",
		}
		if !reflect.DeepEqual(result.Globs, want) {
			t.Fatalf("globs = %#v", result.Globs)
		}
	})

	t.Run("does not prepend inside .tnt", func(t *testing.T) {
		content := "---\nglobs: \".git\"\nname: glob pattern testing\n---\n\n# Test Rule\n\nThis is a test rule."
		dir := "/Documents/myproject/.tnt/"
		id := interfaces.FilePackageIdentifier("file:///Documents/myproject/.tnt/rules/rule1.md")
		result := MarkdownToRule(content, id, &dir)
		if result.Globs != ".git" {
			t.Fatalf("globs = %v", result.Globs)
		}
	})

	t.Run("frontmatter with whitespace", func(t *testing.T) {
		content := "---\nglobs: \"**/test/**/*.kt\"\n---\n\n# Test Rule\n\nThis is a test rule."
		result := MarkdownToRule(content, mockID, &rel)
		if result.Globs != "/path/to/**/test/**/*.kt" {
			t.Fatalf("globs = %v", result.Globs)
		}
		if result.Rule != "# Test Rule\n\nThis is a test rule." {
			t.Fatalf("rule = %q", result.Rule)
		}
		if result.Name != "to/file" {
			t.Fatalf("name = %q", result.Name)
		}
	})

	t.Run("CRLF line endings", func(t *testing.T) {
		content := "---\r\nglobs: \"**/test/**/*.kt\"\r\n---\r\n\r\n# Test Rule\r\n\r\nThis is a test rule."
		result := MarkdownToRule(content, mockID, &rel)
		if result.Globs != "/path/to/**/test/**/*.kt" {
			t.Fatalf("globs = %v", result.Globs)
		}
		if result.Rule != "# Test Rule\n\nThis is a test rule." {
			t.Fatalf("rule = %q", result.Rule)
		}
		if result.Name != "to/file" {
			t.Fatalf("name = %q", result.Name)
		}
	})

	t.Run("malformed frontmatter", func(t *testing.T) {
		content := "---\nglobs: - \"**/test/**/*.kt\"\ninvalid: yaml: content\n---\n\n# Test Rule\n\nThis is a test rule."
		result := MarkdownToRule(content, mockID, &rel)
		if result.Globs != "/path/to/**/*" {
			t.Fatalf("globs = %v", result.Globs)
		}
		if result.Rule != content {
			t.Fatalf("rule = %q", result.Rule)
		}
		if result.Name != "to/file" {
			t.Fatalf("name = %q", result.Name)
		}
	})

	t.Run("description from frontmatter", func(t *testing.T) {
		content := "---\nglobs: \"**/test/**/*.kt\"\nname: Test Rule\ndescription: This is a rule description from frontmatter\n---\n\n# Test Rule\n\nThis is the content of the rule."
		result := MarkdownToRule(content, mockID, nil)
		if result.Description == nil || *result.Description != "This is a rule description from frontmatter" {
			t.Fatalf("description = %v", result.Description)
		}
	})

	t.Run("alwaysApply from frontmatter", func(t *testing.T) {
		content := "---\nglobs: \"**/test/**/*.kt\"\nname: Test Rule\nalwaysApply: false\n---\n\n# Test Rule\n\nThis is a rule with alwaysApply explicitly set to false."
		result := MarkdownToRule(content, mockID, nil)
		if result.AlwaysApply == nil || *result.AlwaysApply {
			t.Fatalf("alwaysApply = %v", result.AlwaysApply)
		}
	})

	t.Run("invokable true/false", func(t *testing.T) {
		base := "---\nglobs: \"**/test/**/*.kt\"\nname: Test Rule\ninvokable: %s\n---\n\n# Test Rule\n\nBody."
		trueResult := MarkdownToRule(replaceOnce(base, "%s", "true"), mockID, nil)
		if trueResult.Invokable == nil || !*trueResult.Invokable {
			t.Fatalf("invokable = %v", trueResult.Invokable)
		}
		falseResult := MarkdownToRule(replaceOnce(base, "%s", "false"), mockID, nil)
		if falseResult.Invokable == nil || *falseResult.Invokable {
			t.Fatalf("invokable = %v", falseResult.Invokable)
		}
	})

	t.Run("invokable with alwaysApply", func(t *testing.T) {
		content := "---\nalwaysApply: true\ninvokable: true\nname: Test Rule\n---\n\n# Test Rule\n\nBody."
		result := MarkdownToRule(content, mockID, nil)
		if result.AlwaysApply == nil || !*result.AlwaysApply || result.Invokable == nil || !*result.Invokable {
			t.Fatalf("alwaysApply=%v invokable=%v", result.AlwaysApply, result.Invokable)
		}
	})

	t.Run("not include invokable when absent", func(t *testing.T) {
		content := "---\nglobs: \"**/test/**/*.kt\"\nname: Test Rule\n---\n\n# Test Rule\n\nBody."
		result := MarkdownToRule(content, mockID, nil)
		if result.Invokable != nil {
			t.Fatalf("invokable = %v", result.Invokable)
		}
	})
}

func replaceOnce(s, old, new string) string {
	idx := -1
	for i := 0; i+len(old) <= len(s); i++ {
		if s[i:i+len(old)] == old {
			idx = i
			break
		}
	}
	if idx < 0 {
		return s
	}
	return s[:idx] + new + s[idx+len(old):]
}

func TestGetRuleName(t *testing.T) {
	t.Run("frontmatter name takes priority", func(t *testing.T) {
		fm := RuleFrontmatter{"name": "Custom Rule Name"}
		id := interfaces.FilePackageIdentifier("file:///path/to/my-rule.md")
		if got := GetRuleName(fm, id); got != "Custom Rule Name" {
			t.Fatalf("got = %q", got)
		}
	})

	t.Run("last two path segments for file identifier", func(t *testing.T) {
		id := interfaces.FilePackageIdentifier("file:///long/path/to/rules/my-rule.md")
		if got := GetRuleName(RuleFrontmatter{}, id); got != "rules/my-rule.md" {
			t.Fatalf("got = %q", got)
		}
	})

	t.Run("mixed slashes", func(t *testing.T) {
		id := interfaces.FilePackageIdentifier("file:///path/to\\rules/my-rule.md")
		if got := GetRuleName(RuleFrontmatter{}, id); got != "rules/my-rule.md" {
			t.Fatalf("got = %q", got)
		}
	})

	t.Run("single segment path", func(t *testing.T) {
		id := interfaces.FilePackageIdentifier("file:///my-rule.md")
		if got := GetRuleName(RuleFrontmatter{}, id); got != "my-rule.md" {
			t.Fatalf("got = %q", got)
		}
	})

	t.Run("two segment path", func(t *testing.T) {
		id := interfaces.FilePackageIdentifier("file:///rules/my-rule.md")
		if got := GetRuleName(RuleFrontmatter{}, id); got != "rules/my-rule.md" {
			t.Fatalf("got = %q", got)
		}
	})

	t.Run("display name for slug identifiers", func(t *testing.T) {
		id := interfaces.SlugPackageIdentifier("test-owner", "my-rule-package", "v1.0.0")
		if got := GetRuleName(RuleFrontmatter{}, id); got != "my-rule-package" {
			t.Fatalf("got = %q", got)
		}
	})

	t.Run("empty string name falls back to path", func(t *testing.T) {
		fm := RuleFrontmatter{"name": ""}
		id := interfaces.FilePackageIdentifier("file:///path/to/rules/my-rule.md")
		if got := GetRuleName(fm, id); got != "rules/my-rule.md" {
			t.Fatalf("got = %q", got)
		}
	})
}
