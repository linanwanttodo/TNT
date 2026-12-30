// 文件用途：advisorPrompt 的等价测试（摘要渲染、用户原文提取、请求组装）。
// 来源：core/advisor/advisorPrompt.vitest.ts
package advisor

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

func histItem(role string, content any) core.ChatHistoryItem {
	return core.ChatHistoryItem{Message: core.ChatMessage{Role: role, Content: content}}
}

func TestBuildAdvisorTranscript(t *testing.T) {
	t.Run("renders user, assistant and tool turns in order", func(t *testing.T) {
		history := []core.ChatHistoryItem{
			histItem("system", "You are TNT."),
			histItem("user", "Fix the failing test"),
			{Message: core.ChatMessage{
				Role:    "assistant",
				Content: "Running it.",
				ToolCalls: []core.ToolCallDelta{{
					ID:       "call-1",
					Type:     "function",
					Function: &core.ToolCallFunction{Name: "Bash", Arguments: `{"command":"npm test"}`},
				}},
			}},
			{Message: core.ChatMessage{Role: "tool", Content: "1 failed", ToolCallID: "call-1"}},
		}
		transcript := BuildAdvisorTranscript(history, DefaultAdvisorTranscriptLimits)
		if !strings.Contains(transcript, "user: Fix the failing test") {
			t.Fatalf("missing user turn: %s", transcript)
		}
		if !strings.Contains(transcript, "assistant: Running it. | calls Bash(") {
			t.Fatalf("missing assistant tool call: %s", transcript)
		}
		if !strings.Contains(transcript, "tool result: 1 failed") {
			t.Fatalf("missing tool result: %s", transcript)
		}
		if strings.Index(transcript, "Fix the failing test") >= strings.Index(transcript, "tool result: 1 failed") {
			t.Fatalf("turns out of order: %s", transcript)
		}
	})

	t.Run("renders text parts from a multi-part message", func(t *testing.T) {
		transcript := BuildAdvisorTranscript([]core.ChatHistoryItem{
			histItem("user", []core.MessagePart{
				{Type: "text", Text: "Read the file"},
				{Type: "imageUrl", ImageURL: &core.ImageURLPart{URL: "data:image/png;base64,AA"}},
			}),
		}, DefaultAdvisorTranscriptLimits)
		if !strings.Contains(transcript, "user: Read the file") {
			t.Fatalf("missing text part: %s", transcript)
		}
		if strings.Contains(transcript, "data:image") {
			t.Fatalf("image part should not be rendered: %s", transcript)
		}
	})

	t.Run("skips items with nothing to say", func(t *testing.T) {
		transcript := BuildAdvisorTranscript([]core.ChatHistoryItem{
			histItem("user", "   "), histItem("assistant", ""),
		}, DefaultAdvisorTranscriptLimits)
		if transcript != "(no earlier turns)" {
			t.Fatalf("transcript = %q", transcript)
		}
	})

	t.Run("keeps only the newest items within the limit", func(t *testing.T) {
		history := make([]core.ChatHistoryItem, 0, 40)
		for i := 0; i < 40; i++ {
			history = append(history, histItem("user", formatTurn(i)))
		}
		lines := strings.Split(BuildAdvisorTranscript(history, DefaultAdvisorTranscriptLimits), "\n")
		if len(lines) != DefaultAdvisorTranscriptLimits.MaxItems {
			t.Fatalf("lines = %d, want %d", len(lines), DefaultAdvisorTranscriptLimits.MaxItems)
		}
		if !strings.Contains(lines[0], "turn-16") {
			t.Fatalf("first line = %q", lines[0])
		}
		if !strings.Contains(lines[len(lines)-1], "turn-39") {
			t.Fatalf("last line = %q", lines[len(lines)-1])
		}
	})

	t.Run("caps a single long item and marks the cut", func(t *testing.T) {
		transcript := BuildAdvisorTranscript([]core.ChatHistoryItem{
			histItem("tool", strings.Repeat("x", 5000)),
		}, DefaultAdvisorTranscriptLimits)
		if len(transcript) > DefaultAdvisorTranscriptLimits.MaxCharsPerItem+len("tool result: ")+3 {
			t.Fatalf("transcript too long: %d", len(transcript))
		}
		if !strings.HasSuffix(transcript, "...") {
			t.Fatalf("expected cut marker, got %q", transcript[len(transcript)-10:])
		}
	})
}

func formatTurn(i int) string {
	return "turn-" + itoa(i)
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	var digits []byte
	for i > 0 {
		digits = append([]byte{byte('0' + i%10)}, digits...)
		i /= 10
	}
	return string(digits)
}

func TestAdvisorUserText(t *testing.T) {
	t.Run("strips the harness notes", func(t *testing.T) {
		text := AdvisorUserText(histItem("user", "<system-reminder>\nCurrent time: 00:00\n</system-reminder>\n\nFix the build"))
		if text != "Fix the build" {
			t.Fatalf("text = %q", text)
		}
	})

	t.Run("prefers the text the user typed", func(t *testing.T) {
		item := core.ChatHistoryItem{
			Message:  core.ChatMessage{Role: "user", Content: "served prompt"},
			UserText: "typed prompt",
		}
		if got := AdvisorUserText(item); got != "typed prompt" {
			t.Fatalf("text = %q", got)
		}
	})

	t.Run("skips a message that was nothing but notes", func(t *testing.T) {
		if got := AdvisorUserText(histItem("user", "<system-reminder>only a note</system-reminder>")); got != "" {
			t.Fatalf("text = %q", got)
		}
	})
}

func TestLastUserTask(t *testing.T) {
	got := LastUserTask([]core.ChatHistoryItem{
		histItem("user", "first"),
		histItem("assistant", "ok"),
		histItem("user", "<system-reminder>clock</system-reminder>\n\nsecond"),
	})
	if got != "second" {
		t.Fatalf("task = %q", got)
	}
	got = LastUserTask([]core.ChatHistoryItem{
		histItem("user", "Review the diff"),
		histItem("user", "<system-reminder>Current time</system-reminder>"),
	})
	if got != "Review the diff" {
		t.Fatalf("task = %q", got)
	}
	if got := LastUserTask([]core.ChatHistoryItem{histItem("system", "rules")}); got != "" {
		t.Fatalf("task = %q", got)
	}
}

func TestBuildAdvisorMessages(t *testing.T) {
	withTask := BuildAdvisorMessages("user: hi", "Make the build pass")
	if !strings.Contains(withTask.System, "strict JSON") {
		t.Fatalf("system prompt missing contract: %s", withTask.System)
	}
	if !strings.HasPrefix(withTask.User, "The task the agent is working on:") {
		t.Fatalf("user = %q", withTask.User)
	}
	if !strings.Contains(withTask.User, "Make the build pass") || !strings.Contains(withTask.User, "Transcript:\nuser: hi") {
		t.Fatalf("user = %q", withTask.User)
	}
	withoutTask := BuildAdvisorMessages("user: hi", "")
	if withoutTask.User != "Transcript:\nuser: hi" {
		t.Fatalf("user = %q", withoutTask.User)
	}
}
