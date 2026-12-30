// stripThinkTags 测试：移除已闭合的大小写精确 <think> 块并压缩多余空行。
// TS 测试自带这份私有实现（chat.ts 当时并未导出），Go 侧同样放在测试内保持对照。
//
// 来源：extensions/cli/src/commands/stripThinkTags.test.ts
package commands

import (
	"regexp"
	"strings"
	"testing"
)

var (
	thinkTagPattern     = regexp.MustCompile(`(?s)<think>.*?</think>`)
	blankLineRunPattern = regexp.MustCompile(`\n\s*\n\s*\n`)
)

func stripThinkTagsForTest(response string) string {
	// 只移除小写 <think> 块，并保留未闭合标签。
	cleaned := thinkTagPattern.ReplaceAllString(response, "")
	cleaned = blankLineRunPattern.ReplaceAllString(cleaned, "\n\n")
	return strings.TrimSpace(cleaned)
}

func TestStripThinkTags(t *testing.T) {
	cases := []struct {
		name  string
		input string
		want  string
	}{
		{
			name: "removes simple think tags",
			input: "<think>\nThis is a thought\n</think>\n\n" +
				"This is the actual content",
			want: "This is the actual content",
		},
		{
			name: "removes multiple think tag blocks",
			input: "<think>First thought</think>\n\nContent 1\n\n" +
				"<think>Second thought</think>\n\nContent 2",
			want: "Content 1\n\nContent 2",
		},
		{
			name: "handles think tags with nested content",
			input: "<think>\nI need to think about:\n1. Step one\n2. Step two\n   - Sub step\n</think>\n\n" +
				"Final result",
			want: "Final result",
		},
		{
			name: "reduces excess whitespace",
			input: "<think>Remove this</think>\n\n\n\nContent with lots of space\n\n\n\n" +
				"More content",
			want: "Content with lots of space\n\nMore content",
		},
		{
			name:  "handles content without think tags",
			input: "#!/bin/bash\necho \"Hello World\"\n\nThis has no think tags.",
			want:  "#!/bin/bash\necho \"Hello World\"\n\nThis has no think tags.",
		},
		{
			name:  "handles empty think tags",
			input: "<think></think>\n\nContent after empty think tag",
			want:  "Content after empty think tag",
		},
		{
			name:  "handles think tags at the end",
			input: "Content at the beginning\n\n<think>\nThis thought is at the end\n</think>",
			want:  "Content at the beginning",
		},
		{
			name: "handles complex whitespace patterns",
			input: "<think>Remove</think>\n    \n    \nContent with indented whitespace\n    \n    \n" +
				"More content",
			want: "Content with indented whitespace\n\nMore content",
		},
		{
			name:  "handles think tags with special characters",
			input: "<think>\nSpecial chars: !@#$%^&*()\nCode: const x = () => { return \"test\"; }\n</think>\n\nActual content",
			want:  "Actual content",
		},
		{
			name: "is case sensitive for think tags",
			input: "<THINK>This should not be removed</THINK>\n<Think>This should not be removed</Think>\n" +
				"<think>This should be removed</think>\n\nContent",
			want: "<THINK>This should not be removed</THINK>\n<Think>This should not be removed</Think>\n\nContent",
		},
		{
			name:  "handles malformed think tags gracefully",
			input: "<think>Unclosed think tag\n\nContent should remain",
			want:  "<think>Unclosed think tag\n\nContent should remain",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := stripThinkTagsForTest(tc.input); got != tc.want {
				t.Errorf("stripThinkTags(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}

func TestStripThinkTagsComplexWhitespaceAssertions(t *testing.T) {
	result := stripThinkTagsForTest("<think>Remove</think>\n    \n    \nContent with indented whitespace\n    \n    \nMore content")
	if blankLineRunPattern.MatchString(result) {
		t.Errorf("result still contains triple newlines: %q", result)
	}
	for _, part := range []string{"Content with indented whitespace", "More content"} {
		if !strings.Contains(result, part) {
			t.Errorf("result missing %q", part)
		}
	}
}
