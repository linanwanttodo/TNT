// extractContentFromCodeBlock 的 parity 测试。
// 来源：core/llm/utils/extractContentFromCodeBlocks.vitest.ts
package utils

import "testing"

func TestExtractContentFromCodeBlock(t *testing.T) {
	cases := []struct {
		name    string
		content string
		path    string
		want    string
		found   bool
	}{
		{
			name:    "language and filepath",
			content: "```typescript src/main.ts\nconst x = 1;\n```",
			path:    "src/main.ts",
			want:    "const x = 1;",
			found:   true,
		},
		{
			name:    "filepath only",
			content: "```test.js\nclass Calculator { }\n```",
			path:    "test.js",
			want:    "class Calculator { }",
			found:   true,
		},
		{
			name:    "line ranges",
			content: "```js test.js (19-25)\nfunction test() {}\n```",
			path:    "test.js",
			want:    "function test() {}",
			found:   true,
		},
		{
			name: "multiple code blocks",
			content: "```typescript src/main.ts\nconst x = 1;\n```\n" +
				"```test.js\nclass Calculator { }\n```\n" +
				"```js utils.js (19-25)\nfunction test() {}\n```",
			path:  "test.js",
			want:  "class Calculator { }",
			found: true,
		},
		{
			name:    "special regex characters",
			content: "```typescript src/special+chars.ts[123]\nconst special = true;\n```",
			path:    "src/special+chars.ts[123]",
			want:    "const special = true;",
			found:   true,
		},
		{
			name: "multiline content",
			content: "```typescript src/multi-line.ts\n" +
				"function example() {\n" +
				"  const x = 1;\n" +
				"  return x + 2;\n" +
				"}\n" +
				"```",
			path:  "src/multi-line.ts",
			want:  "function example() {\n  const x = 1;\n  return x + 2;\n}",
			found: true,
		},
		{
			name:    "missing path",
			content: "```typescript src/main.ts\nconst x = 1;\n```",
			path:    "nonexistent.ts",
			found:   false,
		},
		{
			name:    "directory structure",
			content: "```js src/components/Button.jsx\nconst Button = () => <button>Click me</button>;\n```",
			path:    "src/components/Button.jsx",
			want:    "const Button = () => <button>Click me</button>;",
			found:   true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := ExtractContentFromCodeBlock(tc.content, tc.path)
			if ok != tc.found || got != tc.want {
				t.Fatalf("got (%q, %v), want (%q, %v)", got, ok, tc.want, tc.found)
			}
		})
	}

	content := "```typescript src/utils.ts\nconst util = {};\n```\n" +
		"```typescript src/utils/index.ts\nconst index = {};\n```"
	if got, ok := ExtractContentFromCodeBlock(content, "src/utils.ts"); !ok || got != "const util = {};" {
		t.Fatalf("exact path src/utils.ts got (%q,%v)", got, ok)
	}
	if got, ok := ExtractContentFromCodeBlock(content, "src/utils/index.ts"); !ok || got != "const index = {};" {
		t.Fatalf("exact path index got (%q,%v)", got, ok)
	}
}
