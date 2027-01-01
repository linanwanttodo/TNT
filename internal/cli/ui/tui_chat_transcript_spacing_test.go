// 对话区版式：块间各留一行空行、思考块与正文隔一行、用户消息两格缩进、
// 助手正文左缩进一列、只有工具调用的步骤紧跟下一块。
package ui

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

func tSpacingLines(t *testing.T, history []core.ChatHistoryItem) []string {
	t.Helper()
	t18SetLocale(t, i18n.LocaleEn)
	ResetReasoningFold()
	t.Cleanup(ResetReasoningFold)
	chat := t18Chat("")
	chat.ShowIntroMessage = false
	chat.ChatHistory = history
	out := make([]string, 0, len(history)*3)
	for _, line := range strings.Split(chat.View(), "\n") {
		out = append(out, line)
	}
	return out
}

func tSpacingIndex(lines []string, substr string) int {
	for index, line := range lines {
		if strings.Contains(line, substr) {
			return index
		}
	}
	return -1
}

func TestTUIChatTranscriptSpacing(t *testing.T) {
	lines := tSpacingLines(t, []core.ChatHistoryItem{
		{Message: core.ChatMessage{Role: "user", Content: "hi"}},
		{Message: core.ChatMessage{Role: "assistant", Content: "hello"}, Reasoning: &core.Reasoning{Text: "thought"}},
		{Message: core.ChatMessage{Role: "assistant"}, ToolCallStates: []core.ToolCallState{{
			ToolCallID: "c1",
			ToolCall:   core.ToolCall{ID: "c1", Type: "function", Function: core.ToolCallFunction{Name: "Bash"}},
			Status:     "generated",
		}}},
		{Message: core.ChatMessage{Role: "assistant", Content: "done"}},
	})

	userIndex := tSpacingIndex(lines, "hi")
	if userIndex < 0 || !strings.HasPrefix(lines[userIndex], "  > ") {
		t.Fatalf("user line should be indented two columns with pointer: %q", lines[userIndex])
	}
	if userIndex+1 >= len(lines) || strings.TrimSpace(lines[userIndex+1]) != "" {
		t.Fatalf("blank line expected after the user message: %v", lines[userIndex:userIndex+2])
	}
	thinkingIndex := tSpacingIndex(lines, "Thinking  click to expand")
	if thinkingIndex < 0 || strings.TrimSpace(lines[thinkingIndex+1]) != "" {
		t.Fatalf("one blank line expected between the thinking block and the answer: %v", lines)
	}
	answerIndex := thinkingIndex + 2
	if answerIndex >= len(lines) || !strings.HasPrefix(lines[answerIndex], " hello") {
		t.Fatalf("assistant answer should be indented one column: %q", lines[answerIndex])
	}
	if answerIndex+1 >= len(lines) || strings.TrimSpace(lines[answerIndex+1]) != "" {
		t.Fatalf("blank line expected after the assistant message")
	}
	toolIndex := tSpacingIndex(lines, "Bash")
	if toolIndex < 0 || strings.Contains(lines[toolIndex+1], "done") == false {
		t.Fatalf("tool-only step should sit tight against the next block: %v", lines[toolIndex:toolIndex+2])
	}
}
