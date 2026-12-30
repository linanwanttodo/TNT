// ThinkingMessage 测试：流式展开、空输入、段落折叠、点击与 Ctrl+O 切换、
// locale 文案，以及 MemoizedMessage 的 think 标签处理。
// 来源：extensions/cli/src/ui/components/ThinkingMessage.test.tsx
package components

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/cli/ui"
	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

func c192ThinkingFrame(thought string, streaming bool) string {
	m := NewThinkingMessage(ThinkingMessageProps{Thought: thought, IsStreaming: streaming})
	return strings.Join(m.Render(), "\n")
}

func TestThinkingMessage(t *testing.T) {
	previous := i18n.GetLocale()
	i18n.SetLocale(i18n.LocaleEn)
	t.Cleanup(func() {
		ui.ResetReasoningFold()
		i18n.SetLocale(previous)
	})

	t.Run("renders every thought line while streaming", func(t *testing.T) {
		thought := "Analyzing user requirements\nChecking package dependencies\nFinalizing plan"
		frame := c192ThinkingFrame(thought, true)
		for _, want := range []string{"Analyzing user requirements", "Checking package dependencies", "Finalizing plan"} {
			if !strings.Contains(frame, want) {
				t.Fatalf("missing %q:\n%s", want, frame)
			}
		}
		if strings.Contains(frame, "Thinking  click to expand") || strings.Contains(frame, "│") {
			t.Fatalf("unexpected decoration:\n%s", frame)
		}
	})

	t.Run("handles empty thoughts gracefully", func(t *testing.T) {
		if got := c192ThinkingFrame("", false); got != "" {
			t.Fatalf("got %q, want empty", got)
		}
	})

	t.Run("keeps a streaming thought readable", func(t *testing.T) {
		if got := c192ThinkingFrame("Processing", true); !strings.Contains(got, "Processing") {
			t.Fatalf("unexpected frame %q", got)
		}
	})

	t.Run("draws block without border", func(t *testing.T) {
		if got := c192ThinkingFrame("one\ntwo", true); strings.Contains(got, "│") {
			t.Fatalf("unexpected border:\n%s", got)
		}
	})

	t.Run("keeps paragraph breaks between thought runs", func(t *testing.T) {
		frame := strings.Join(NewThinkingMessage(ThinkingMessageProps{
			Thought:     "first paragraph\n\n\nsecond paragraph",
			IsStreaming: true,
		}).Render(), "\n")
		lines := strings.Split(frame, "\n")
		if !containsLine(lines, "first paragraph") || !containsLine(lines, "second paragraph") {
			t.Fatalf("missing paragraphs:\n%s", frame)
		}
		blanks := 0
		for _, line := range lines {
			if strings.TrimSpace(line) == "" {
				blanks++
			}
		}
		if blanks != 1 {
			t.Fatalf("blank lines = %d, want 1:\n%s", blanks, frame)
		}
	})

	t.Run("folds a finished block and toggles it on click", func(t *testing.T) {
		ui.ResetReasoningFold()
		message := NewThinkingMessage(ThinkingMessageProps{Thought: "one line\ntwo line"})
		folded := strings.Join(message.Render(), "\n")
		if !strings.Contains(folded, "Thinking  click to expand") || strings.Contains(folded, "one line") {
			t.Fatalf("unexpected folded state:\n%s", folded)
		}
		message.Click()
		if expanded := strings.Join(message.Render(), "\n"); !strings.Contains(expanded, "one line") {
			t.Fatalf("click should expand:\n%s", expanded)
		}
		message.Click()
		again := strings.Join(message.Render(), "\n")
		if !strings.Contains(again, "Thinking  click to expand") || strings.Contains(again, "one line") {
			t.Fatalf("second click should fold:\n%s", again)
		}
	})

	t.Run("folds the live block once streaming ends", func(t *testing.T) {
		ui.ResetReasoningFold()
		message := NewThinkingMessage(ThinkingMessageProps{Thought: "live thought", IsStreaming: true})
		if live := strings.Join(message.Render(), "\n"); !strings.Contains(live, "live thought") {
			t.Fatalf("streaming block should be visible:\n%s", live)
		}
		message.Props.IsStreaming = false
		done := strings.Join(message.Render(), "\n")
		if !strings.Contains(done, "Thinking  click to expand") || strings.Contains(done, "live thought") {
			t.Fatalf("finished block should fold:\n%s", done)
		}
	})

	t.Run("expands and folds every finished block on Ctrl+O", func(t *testing.T) {
		ui.ResetReasoningFold()
		thought := "first line\nsecond line"
		ui.ToggleReasoningExpanded()
		expanded := c192ThinkingFrame(thought, false)
		if !strings.Contains(expanded, "first line") || strings.Contains(expanded, "Thinking...") {
			t.Fatalf("unexpected expanded frame:\n%s", expanded)
		}
		ui.ToggleReasoningExpanded()
		folded := c192ThinkingFrame(thought, false)
		if !strings.Contains(folded, "Thinking  click to expand") || strings.Contains(folded, "first line") {
			t.Fatalf("unexpected folded frame:\n%s", folded)
		}
	})

	t.Run("translates folded label with active locale", func(t *testing.T) {
		ui.ResetReasoningFold()
		i18n.SetLocale(i18n.LocaleZhCN)
		defer i18n.SetLocale(i18n.LocaleEn)
		frame := c192ThinkingFrame("first line", false)
		if !strings.Contains(frame, "思考过程  点击展开") || strings.Contains(frame, "Thinking...") {
			t.Fatalf("unexpected zh frame:\n%s", frame)
		}
	})
}

func TestMemoizedMessageWithThinkTags(t *testing.T) {
	previous := i18n.GetLocale()
	i18n.SetLocale(i18n.LocaleEn)
	t.Cleanup(func() {
		ui.ResetReasoningFold()
		i18n.SetLocale(previous)
	})

	t.Run("extracts think tag and renders thought when reasoning expanded", func(t *testing.T) {
		ui.ResetReasoningFold()
		ui.ToggleReasoningExpanded()
		item := core.ChatHistoryItem{
			Message: core.ChatMessage{
				Role:    "assistant",
				Content: "<think>Step 1: check files</think>Here is the final answer.",
			},
			ContextItems: []core.ContextItemWithID{},
		}
		frame := MemoizedMessageProps{Item: item, Index: 1}.Render()
		if !strings.Contains(frame, "Step 1: check files") || !strings.Contains(frame, "Here is the final answer.") {
			t.Fatalf("unexpected frame:\n%s", frame)
		}
		if strings.Contains(frame, "<think>") || strings.Contains(frame, "</think>") {
			t.Fatalf("raw think tags leaked:\n%s", frame)
		}
	})

	t.Run("shows folded reasoning for first and follow-up turns", func(t *testing.T) {
		ui.ResetReasoningFold()
		history := []core.ChatHistoryItem{
			{Message: core.ChatMessage{Role: "user", Content: "hi"}, ContextItems: []core.ContextItemWithID{}},
			{
				Message:      core.ChatMessage{Role: "assistant", Content: "hello"},
				ContextItems: []core.ContextItemWithID{},
				Reasoning:    &core.Reasoning{Active: false, Text: "first thought", StartAt: 0, EndAt: c192Int64Ptr(1)},
			},
			{Message: core.ChatMessage{Role: "user", Content: "what model"}, ContextItems: []core.ContextItemWithID{}},
			{
				Message:      core.ChatMessage{Role: "assistant", Content: "unknown"},
				ContextItems: []core.ContextItemWithID{},
				Reasoning:    &core.Reasoning{Active: false, Text: "second thought", StartAt: 2, EndAt: c192Int64Ptr(3)},
			},
		}
		frames := make([]string, 0, len(history))
		for index, item := range history {
			frames = append(frames, MemoizedMessageProps{Item: item, Index: index}.Render())
		}
		frame := strings.Join(frames, "\n")
		if count := strings.Count(frame, "Thinking  click to expand"); count != 2 {
			t.Fatalf("folded reasoning count = %d, want 2:\n%s", count, frame)
		}
		if strings.Contains(frame, "first thought") || strings.Contains(frame, "second thought") {
			t.Fatalf("thoughts should be folded:\n%s", frame)
		}
	})

	t.Run("folds an unclosed think block instead of showing raw tag", func(t *testing.T) {
		ui.ResetReasoningFold()
		item := core.ChatHistoryItem{
			Message:      core.ChatMessage{Role: "assistant", Content: "<think>Ongoing reasoning stream"},
			ContextItems: []core.ContextItemWithID{},
		}
		frame := MemoizedMessageProps{Item: item, Index: 1}.Render()
		if !strings.Contains(frame, "Thinking  click to expand") {
			t.Fatalf("missing folded hint:\n%s", frame)
		}
		if strings.Contains(frame, "Ongoing reasoning stream") || strings.Contains(frame, "<think>") {
			t.Fatalf("raw stream leaked:\n%s", frame)
		}
	})
}

func containsLine(lines []string, target string) bool {
	for _, line := range lines {
		if strings.TrimSpace(line) == target {
			return true
		}
	}
	return false
}
