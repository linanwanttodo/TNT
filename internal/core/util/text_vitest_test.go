// 文本小工具测试。
//
// 来源：core/util/text.vitest.ts
package util

import "testing"

func TestCapitalizeFirstLetter(t *testing.T) {
	cases := map[string]string{
		"hello":  "Hello",
		"world":  "World",
		"Hello":  "Hello",
		"a":      "A",
		"A":      "A",
		"":       "",
		"123abc": "123abc",
		"@hello": "@hello",
		"!world": "!world",
	}
	for input, want := range cases {
		if got := CapitalizeFirstLetter(input); got != want {
			t.Errorf("CapitalizeFirstLetter(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestReplaceEscapedCharacters(t *testing.T) {
	cases := map[string]string{
		"Hello\\nWorld":                       "Hello\nWorld",
		"Hello\\tWorld":                       "Hello\tWorld",
		"Hello\\rWorld":                       "Hello\rWorld",
		"Hello\\\\World":                      "Hello\\World",
		`Hello\"World`:                        `Hello"World`,
		`Hello\'World`:                        "Hello'World",
		"Line1\\nLine2\\tTabbed\\\\Backslash": "Line1\nLine2\tTabbed\\Backslash",
		"Hello World":                         "Hello World",
		"":                                    "",
		"Hello\\xWorld":                       "Hello\\xWorld",
	}
	for input, want := range cases {
		if got := ReplaceEscapedCharacters(input); got != want {
			t.Errorf("ReplaceEscapedCharacters(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestEscapeForSVG(t *testing.T) {
	cases := map[string]string{
		"Hello & World":               "Hello &amp; World",
		"Hello < World":               "Hello &lt; World",
		"Hello > World":               "Hello &gt; World",
		`Hello "World"`:               "Hello &quot;World&quot;",
		"Hello 'World'":               "Hello &apos;World&apos;",
		"Hello\nWorld":                "Hello\\nWorld",
		"Hello\tWorld":                "Hello\\tWorld",
		"Hello\rWorld":                "Hello\\rWorld",
		"Line1\nLine2&<>\"'Tab\tHere": "Line1\\nLine2&amp;&lt;&gt;&quot;&apos;Tab\\tHere",
		"":                            "",
		"\n\t\r":                      "\\n\\t\\r",
		"Hello World 123":             "Hello World 123",
		"function test() {\n  console.log(\"Hello & World\");\n  return true;\n}": "function test() {\\n  console.log(&quot;Hello &amp; World&quot;);\\n  return true;\\n}",
		"&<>\"'\n\t\r": "&amp;&lt;&gt;&quot;&apos;\\n\\t\\r",
	}
	for input, want := range cases {
		if got := EscapeForSVG(input); got != want {
			t.Errorf("EscapeForSVG(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestKebabOfStr(t *testing.T) {
	cases := map[string]string{
		"camelCase":              "camel-case",
		"someVariableName":       "some-variable-name",
		"PascalCase":             "pascal-case",
		"SomeClassName":          "some-class-name",
		"hello world":            "hello-world",
		"multiple   spaces":      "multiple-spaces",
		"snake_case":             "snake-case",
		"multiple___underscores": "multiple-underscores",
		"mixedCase_with spaces":  "mixed-case-with-spaces",
		"PascalCase_Snake SPACE": "pascal-case-snake-space",
		"already-kebab":          "already-kebab",
		"version2Beta":           "version2-beta",
		"test123Case":            "test123-case",
		"":                       "",
		"A":                      "a",
		"a":                      "a",
		"hello@world":            "hello@world",
		"test.file.name":         "test.file.name",
		"UPPERCASE":              "uppercase",
		"MiXeD cAsE":             "mi-xe-d-c-as-e",
	}
	for input, want := range cases {
		if got := KebabOfStr(input); got != want {
			t.Errorf("KebabOfStr(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestKebabOfThemeStr(t *testing.T) {
	cases := map[string]string{
		"hello world":            "hello-world",
		"multiple   spaces":      "multiple-spaces",
		"snake_case":             "snake-case",
		"multiple___underscores": "multiple-underscores",
		"mixed_ case":            "mixed-case",
		"theme name_variant":     "theme-name-variant",
		"UPPERCASE":              "uppercase",
		"MiXeD CaSe":             "mixed-case",
		"already-kebab":          "already-kebab",
		"":                       "",
		"A":                      "a",
		"a":                      "a",
		"hello@world":            "hello@world",
		"test.file.name":         "test.file.name",
		"camelCase":              "camelcase",
		"PascalCase":             "pascalcase",
		"theme_v2 beta":          "theme-v2-beta",
		"version_123_FINAL":      "version-123-final",
		"theme_v2 (beta)":        "theme-v2-beta",
		"Gruvbox Dark (Hard)":    "gruvbox-dark-hard",
	}
	for input, want := range cases {
		if got := KebabOfThemeStr(input); got != want {
			t.Errorf("KebabOfThemeStr(%q) = %q, want %q", input, got, want)
		}
	}
}
