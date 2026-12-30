// 语法高亮测试：语言识别表驱动用例与缓存复用（同代码/同语言/同主题命中）。
//
// 来源：extensions/cli/src/ui/SyntaxHighlighter.test.ts
package ui

import (
	"reflect"
	"testing"
)

func TestDetectLanguage(t *testing.T) {
	cases := []struct {
		name string
		code string
		want string
	}{
		{"import", `import React from 'react';`, "javascript"},
		{"require", `const fs = require('fs');`, "javascript"},
		{"function", `function myFunction() { return true; }`, "javascript"},
		{"interface", `interface User { name: string; }`, "typescript"},
		{"type", `type UserType = { name: string; };`, "typescript"},
		{"python def", "def my_function():\n    return True", "python"},
		{"python class", "class MyClass:\n    def __init__(self):\n        pass", "python"},
		{"java class", "public class MyClass {\n    public static void main(String[] args) {\n    }\n}", "java"},
		{"c include", "#include <stdio.h>\nint main() {\n    return 0;\n}", "c"},
		{"cpp namespace", "using namespace std;\nint main() {\n    return 0;\n}", "cpp"},
		{"csharp using", "using System;\npublic class Program {\n    public static void Main() {\n    }\n}", "csharp"},
		{"go package", "package main\nimport \"fmt\"\nfunc main() {\n    fmt.Println(\"Hello, World!\")\n}", "go"},
		{"rust fn", "fn main() {\n    println!(\"Hello, World!\");\n}", "rust"},
		{"php tag", "<?php\necho \"Hello, World!\";\n?>", "php"},
		{"sql select", "SELECT * FROM users WHERE id = 1;", "sql"},
		{"sql lowercase", "select name from users where active = true;", "sql"},
		{"json object", "{\n  \"name\": \"John\",\n  \"age\": 30\n}", "json"},
		{"bash shebang", "#!/bin/bash\necho \"Hello, World!\"", "bash"},
		{"html doctype", "<!DOCTYPE html>\n<html>\n<head>\n    <title>Test</title>\n</head>\n</html>", "html"},
		{"html tag", "<html>\n<body>\n    <h1>Hello</h1>\n</body>\n</html>", "html"},
		{"css media", "@media screen and (max-width: 600px) {\n    body {\n        font-size: 14px;\n    }\n}", "css"},
		{"markdown header", "# Main Title\n## Subtitle\nThis is some content.", "markdown"},
		{"unknown", "some random code that doesn't match any pattern", "javascript"},
		{"empty", "", "javascript"},
		{"whitespace", "   \n    \n    ", "javascript"},
		{"first pattern wins", "import { Component } from 'react';\ninterface Props {\n    name: string;\n}", "javascript"},
		{"multiline", "\n    import React from 'react';\n    \n    const component = () => {\n        return <div>Hello</div>;\n    };\n    ", "javascript"},
		{"leading whitespace", "    def my_function():\n        return True", "python"},
		{"yaml document", "---\nname: John\nage: 30", "yaml"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := DetectLanguage(tc.code); got != tc.want {
				t.Fatalf("DetectLanguage() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestHighlightCodeCache(t *testing.T) {
	code := "const x = require('y');\nfunction f(a) { return a + 1; }"
	otherTheme := DefaultSyntaxTheme
	otherTheme.Keyword = "#ff00ff"

	pointer := func(spans []HighlightSpan) uintptr {
		if len(spans) == 0 {
			return 0
		}
		return reflect.ValueOf(spans).Pointer()
	}

	t.Run("reuses the tokens of an identical request", func(t *testing.T) {
		first := HighlightCode(code, "javascript", DefaultSyntaxTheme, nil)
		second := HighlightCode(code, "javascript", DefaultSyntaxTheme, nil)
		if pointer(first) != pointer(second) {
			t.Fatalf("identical request was not cached")
		}
	})

	t.Run("re-highlights when the code changes", func(t *testing.T) {
		first := HighlightCode(code, "javascript", DefaultSyntaxTheme, nil)
		changed := HighlightCode(code+"\n", "javascript", DefaultSyntaxTheme, nil)
		if pointer(first) == pointer(changed) {
			t.Fatalf("changed code reused the cached tokens")
		}
	})

	t.Run("re-highlights when the language changes", func(t *testing.T) {
		js := HighlightCode(code, "javascript", DefaultSyntaxTheme, nil)
		py := HighlightCode(code, "python", DefaultSyntaxTheme, nil)
		if pointer(js) == pointer(py) {
			t.Fatalf("language change reused the cached tokens")
		}
	})

	t.Run("re-highlights when the theme changes", func(t *testing.T) {
		plain := HighlightCode(code, "javascript", DefaultSyntaxTheme, nil)
		themed := HighlightCode(code, "javascript", otherTheme, nil)
		if pointer(plain) == pointer(themed) {
			t.Fatalf("theme change reused the cached tokens")
		}
	})
}

func TestLanguageFromFileName(t *testing.T) {
	cases := map[string]string{
		"src/app.tsx": "typescript",
		"Dockerfile":  "bash",
		"a/b/main.go": "go",
		"README.md":   "markdown",
		"unknown.xyz": "",
		"noext":       "",
	}
	for file, want := range cases {
		if got := LanguageFromFileName(file); got != want {
			t.Fatalf("LanguageFromFileName(%q) = %q, want %q", file, got, want)
		}
	}
}

func TestDiffFilePath(t *testing.T) {
	diff := "diff --git a/a.txt b/b.txt\n--- a/a.txt\n+++ b/b.txt\n@@ -1 +1 @@\n"
	if got := DiffFilePath(diff); got != "a.txt" {
		t.Fatalf("DiffFilePath = %q, want a.txt", got)
	}
	if got := DiffFilePath("--- /dev/null\n+++ /dev/null\n"); got != "" {
		t.Fatalf("DiffFilePath(/dev/null) = %q, want empty", got)
	}
}
