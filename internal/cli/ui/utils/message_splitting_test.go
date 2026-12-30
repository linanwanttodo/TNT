// Markdown 安全拆分点测试。
// 来源：extensions/cli/src/ui/utils/messageSplitting.test.ts（原文件基于 Gemini CLI，Apache-2.0）
package utils

import "testing"

func TestFindLastSafeSplitPoint(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    int
	}{
		{
			name:    "splits at the last double newline when not in a code block",
			content: "paragraph1\n\nparagraph2\n\nparagraph3",
			want:    24, // 第二个 \n\n 之后
		},
		{
			name:    "returns content length when no safe split point is found",
			content: "longstringwithoutanysafesplitpoint",
			want:    len("longstringwithoutanysafesplitpoint"),
		},
		{
			name:    "prioritizes \\n\\n over the very end when the end is not in a code block",
			content: "Some text here.\n\nAnd more text here.",
			want:    17, // \n\n 之后
		},
		{
			name:    "returns content length when the only \\n\\n is inside a code block and the end is not",
			content: "```\nignore this\n\nnewline\n```KeepThis",
			want:    len("```\nignore this\n\nnewline\n```KeepThis"),
		},
		{
			name:    "identifies the last \\n\\n even when followed by text outside a code block",
			content: "First part.\n\nSecond part.\n\nThird part, then some more text.",
			// "First part.\n\n" 13 字节，"Second part.\n\n" 14 字节，共 27。
			want: 27,
		},
		{
			name:    "returns content length when content is empty",
			content: "",
			want:    0,
		},
		{
			name:    "returns content length when content has no newlines and no code blocks",
			content: "Single line of text",
			want:    len("Single line of text"),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := FindLastSafeSplitPoint(tt.content); got != tt.want {
				t.Fatalf("FindLastSafeSplitPoint(%q) = %d, want %d", tt.content, got, tt.want)
			}
		})
	}
}
