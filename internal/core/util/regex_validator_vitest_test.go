// 正则校验测试：清洗、转义、字面量判定及 ripgrep 查询准备。
// 来源：core/util/regexValidator.vitest.ts
package util

import (
	"strings"
	"testing"
)

func TestValidateAndSanitizeRegex(t *testing.T) {
	t.Run("accepts valid basic regex patterns", func(t *testing.T) {
		result := ValidateAndSanitizeRegex(`function\s+\w+`)
		if !result.IsValid || result.SanitizedQuery != `function\s+\w+` || result.Error != "" || result.Warning != "" {
			t.Errorf("result = %#v", result)
		}
	})

	t.Run("fixes triple-escaped sequences", func(t *testing.T) {
		result := ValidateAndSanitizeRegex(`\\\`)
		if !result.IsValid || result.SanitizedQuery != `\\` {
			t.Errorf("result = %#v", result)
		}
		if !strings.Contains(result.Warning, "Fixed: Triple backslash sequences") {
			t.Errorf("warning = %q", result.Warning)
		}
	})

	t.Run("fixes raw tab and newline characters", func(t *testing.T) {
		tab := ValidateAndSanitizeRegex("hello\tworld")
		if !tab.IsValid || tab.SanitizedQuery != `hello\tworld` || !strings.Contains(tab.Warning, "Fixed: Raw whitespace characters") {
			t.Errorf("tab = %#v", tab)
		}
		newline := ValidateAndSanitizeRegex("line1\nline2")
		if newline.SanitizedQuery != `line1\nline2` || !strings.Contains(newline.Warning, "Fixed: Raw whitespace characters") {
			t.Errorf("newline = %#v", newline)
		}
	})

	t.Run("warns about unescaped brackets without fixing", func(t *testing.T) {
		result := ValidateAndSanitizeRegex("hello[world]")
		if !result.IsValid || result.SanitizedQuery != "hello[world]" {
			t.Errorf("result = %#v", result)
		}
		if !strings.Contains(result.Warning, "Warning: Unescaped brackets or parentheses") {
			t.Errorf("warning = %q", result.Warning)
		}
	})

	t.Run("handles multiple issues", func(t *testing.T) {
		result := ValidateAndSanitizeRegex("function()\t\\\\\\")
		if !result.IsValid || result.SanitizedQuery != `function()\t\\` {
			t.Errorf("sanitized = %q", result.SanitizedQuery)
		}
		if !strings.Contains(result.Warning, "Fixed: Raw whitespace characters") ||
			!strings.Contains(result.Warning, "Fixed: Triple backslash sequences") {
			t.Errorf("warning = %q", result.Warning)
		}
	})

	t.Run("warns about lookbehind assertions", func(t *testing.T) {
		result := ValidateAndSanitizeRegex("(?<=foo)bar")
		if !result.IsValid {
			t.Errorf("result = %#v", result)
		}
		if !strings.Contains(result.Warning, "Lookahead/lookbehind assertions require ripgrep to be compiled with PCRE2") {
			t.Errorf("warning = %q", result.Warning)
		}
	})
}

func TestEscapeLiteralForRegex(t *testing.T) {
	cases := map[string]string{
		"hello.world":        `hello\.world`,
		"test*":              `test\*`,
		"file+":              `file\+`,
		"query?":             `query\?`,
		"array[0]":           `array\[0\]`,
		"{key}":              `\{key\}`,
		"func()":             `func\(\)`,
		"$regex.test(input)": `\$regex\.test\(input\)`,
		"hello world":        "hello world",
	}
	for input, want := range cases {
		if got := EscapeLiteralForRegex(input); got != want {
			t.Errorf("EscapeLiteralForRegex(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestLooksLikeLiteralSearch(t *testing.T) {
	literalCases := []string{"hello.world", "test*", "func()", "array[0]"}
	for _, query := range literalCases {
		if !LooksLikeLiteralSearch(query) {
			t.Errorf("LooksLikeLiteralSearch(%q) = false, want true", query)
		}
	}
	regexCases := []string{`hello\.world`, `\d+`, `[a-z]+`, `a{2,4}`}
	for _, query := range regexCases {
		if LooksLikeLiteralSearch(query) {
			t.Errorf("LooksLikeLiteralSearch(%q) = true, want false", query)
		}
	}
	for _, query := range []string{"hello world", "simple text"} {
		if LooksLikeLiteralSearch(query) {
			t.Errorf("LooksLikeLiteralSearch(%q) = true, want false", query)
		}
	}
}

func TestPrepareQueryForRipgrep(t *testing.T) {
	cases := []struct {
		name        string
		query       string
		wantQuery   string
		wantWarning string
		noWarning   bool
	}{
		{"literal-looking query unchanged", "hello.world", "hello.world", "", true},
		{"sanitizes regex patterns", "function\t\\\\\\", `function\t\\`, "Fixed:", false},
		{"plain text unchanged", "hello world", "hello world", "", true},
		{"file pattern", "*.js", "*.js", "", false},
		{"function call", "console.log()", "console.log()", "Warning: Unescaped brackets", false},
		{"proper regex untouched", `function\s+\w+`, `function\s+\w+`, "", true},
		{"triple-escaped quote", `\\\"`, `\\"`, "Fixed:", false},
		{"newline tab sequences", "\n\t", `\n\t`, "Fixed:", false},
		{"dollar signs in shell pattern", "$(command)", "$(command)", "", false},
		{"escaped dollar signs", `\$\(`, `\$\(`, "", true},
		{"character classes preserved", "[a-zA-Z0-9_-]+", "[a-zA-Z0-9_-]+", "Warning: Unescaped brackets", false},
		{"quantifiers preserved", `\w{2,5}`, `\w{2,5}`, "", true},
		{"lookarounds preserved", `(?<!\w)test(?!\w)`, `(?<!\w)test(?!\w)`, "Lookahead/lookbehind assertions", false},
		{"escaped metacharacters untouched", `console\.log\(\)`, `console\.log\(\)`, "", true},
		{"already escaped tab untouched", `\\t`, `\\t`, "", true},
		{"windows paths untouched", `C:\\Users\\file`, `C:\\Users\\file`, "", true},
		{"quoted regex untouched", `"\d+\s+\w+"`, `"\d+\s+\w+"`, "", true},
		{"json with escaped quotes", `"key": "value"`, `"key": "value"`, "", true},
		{"urls with query params", `https://api\.example\.com\?param=\w+`, `https://api\.example\.com\?param=\w+`, "", true},
		{"file paths with metacharacters", `/path/to/file\.[jt]sx?`, `/path/to/file\.[jt]sx?`, "Warning: Unescaped brackets", false},
		{"mixed escaped and unescaped", `\w+\s*\(`, `\w+\s*\(`, "", true},
		{"math expressions", "a + b * c", "a + b * c", "", true},
		{"word boundaries", `\bclass\b`, `\bclass\b`, "", true},
		{"negated character classes", "[^a-z]+", "[^a-z]+", "Warning: Unescaped brackets", false},
		{"ipv4 addresses", "192.168.1.1", "192.168.1.1", "", true},
		{"hex colors", "#[0-9a-fA-F]{6}", "#[0-9a-fA-F]{6}", "Warning: Unescaped brackets", false},
		{"regex alternation", "(foo|bar)", "(foo|bar)", "Warning: Unescaped brackets", false},
		{"escaped alternation", `\(foo\|bar\)`, `\(foo\|bar\)`, "", true},
		{"sql like pattern", "name LIKE '%john%'", "name LIKE '%john%'", "", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			result := PrepareQueryForRipgrep(tc.query)
			if result.Query != tc.wantQuery {
				t.Errorf("query = %q, want %q", result.Query, tc.wantQuery)
			}
			if tc.noWarning {
				if result.Warning != "" {
					t.Errorf("warning = %q, want empty", result.Warning)
				}
			} else if tc.wantWarning != "" {
				if !strings.Contains(result.Warning, tc.wantWarning) {
					t.Errorf("warning = %q, want substring %q", result.Warning, tc.wantWarning)
				}
			}
		})
	}
}
