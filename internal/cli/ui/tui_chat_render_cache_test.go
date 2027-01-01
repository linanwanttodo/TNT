package ui

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

func TestTUIChatTranscriptCacheInvalidates(t *testing.T) {
	i18n.SetLocale(i18n.LocaleEn)
	t.Setenv("TNT_ALT_SCREEN", "1")
	chat := t18TranscriptChat()
	chat.ChatHistory = []core.ChatHistoryItem{
		t18HistoryItem("assistant", "first answer"),
	}
	if frame := chat.View(); !strings.Contains(frame, "first answer") {
		t.Fatalf("missing initial answer: %s", frame)
	}

	// 就地改写为等长内容，指纹必须变化并重新渲染。
	chat.ChatHistory[0].Message.Content = "other answer"
	if frame := chat.View(); !strings.Contains(frame, "other answer") || strings.Contains(frame, "first answer") {
		t.Fatalf("stale transcript after content change: %s", frame)
	}

	chat.StreamingText = "streaming body"
	if frame := chat.View(); !strings.Contains(frame, "streaming body") {
		t.Fatalf("missing streaming text: %s", frame)
	}

	chat.ChatHistory[0].ToolCallStates = []core.ToolCallState{{
		ToolCallID: "t1",
		Status:     "success",
		ToolCall:   core.ToolCall{Function: core.ToolCallFunction{Name: "Bash"}},
		Output:     []core.ContextItem{{Content: "tool output line"}},
	}}
	chat.ExpandedTools[toolKeyForTest(chat, 0, 0)] = true
	if frame := chat.View(); !strings.Contains(frame, "tool output line") {
		t.Fatalf("missing expanded tool output: %s", frame)
	}
	chat.ExpandedTools[toolKeyForTest(chat, 0, 0)] = false
	if frame := chat.View(); strings.Contains(frame, "tool output line") {
		t.Fatalf("tool output did not collapse: %s", frame)
	}
}

func toolKeyForTest(chat *TUIChat, index, toolIndex int) string {
	return itoa(index) + ":" + itoa(toolIndex) + ":" + chat.ChatHistory[index].ToolCallStates[toolIndex].ToolCallID
}
