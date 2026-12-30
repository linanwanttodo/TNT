// Markdown 思考标签测试：多个 think 块、多行思考块、代码块内标签保持字面。
//
// 来源：extensions/cli/src/ui/MarkdownRenderer.thinking.test.tsx
package ui

import (
	"strings"
	"testing"
)

func TestTNT250MarkdownThinking(t *testing.T) {
	t.Run("handles multiple thinking tags", func(t *testing.T) {
		content := "Text <think>First thought</think> middle <think>Second thought</think> end"
		frame := tnt250MDOf(content)
		if !strings.Contains(frame, "First thought") || !strings.Contains(frame, "Second thought") {
			t.Fatalf("frame:\n%s", frame)
		}
	})

	t.Run("handles thinking tags with multiline content", func(t *testing.T) {
		content := "<think>\n    This is a multiline\n    thinking block\n    </think>"
		frame := tnt250MDOf(content)
		if !strings.Contains(frame, "This is a multiline") || !strings.Contains(frame, "thinking block") {
			t.Fatalf("frame:\n%s", frame)
		}
	})

	t.Run("ignores thinking tags inside code blocks", func(t *testing.T) {
		content := "```\n<think>This should not be processed</think>\n```"
		frame := tnt250MDOf(content)
		if !strings.Contains(frame, "<think>This should not be processed</think>") {
			t.Fatalf("frame:\n%s", frame)
		}
	})
}
