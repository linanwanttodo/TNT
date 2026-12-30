// extractPathsFromCodeBlocks 的 parity 测试。
// 来源：core/llm/utils/extractPathsFromCodeBlocks.vitest.ts
package utils

import (
	"reflect"
	"testing"
)

func TestExtractPathsFromCodeBlocks(t *testing.T) {
	cases := []struct {
		name    string
		content string
		want    []string
	}{
		{
			name:    "language and filepath",
			content: "```typescript src/main.ts\nconst x = 1;\n```",
			want:    []string{"src/main.ts"},
		},
		{
			name:    "filepath only",
			content: "```test.js\nclass Calculator { }\n```",
			want:    []string{"test.js"},
		},
		{
			name:    "line ranges",
			content: "```js test.js (19-25)\nfunction test() {}\n```",
			want:    []string{"test.js"},
		},
		{
			name: "multiple code blocks",
			content: "```typescript src/main.ts\nconst x = 1;\n```\n" +
				"```test.js\nclass Calculator { }\n```\n" +
				"```js utils.js (19-25)\nfunction test() {}\n```",
			want: []string{"src/main.ts", "test.js", "utils.js"},
		},
		{
			name:    "no file paths",
			content: "```typescript\nconst x = 1;\n```",
			want:    []string{},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ExtractPathsFromCodeBlocks(tc.content)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}
