// MemoizedMessage 内容格式化测试：用户/助手前缀、思考折叠、图片与附件占位符、JSON 回退。
//
// 来源：extensions/cli/src/ui/components/MemoizedMessage.formatDisplay.test.tsx
package components

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/cli/ui"
	"github.com/linanwanttodo/TNT/internal/core"
)

func memTestHistoryItem(content any) core.ChatHistoryItem {
	return core.ChatHistoryItem{
		Message:      core.ChatMessage{Role: "user", Content: content},
		ContextItems: []core.ContextItemWithID{},
	}
}

func TestMemoizedMessageFormatDisplay(t *testing.T) {
	t191SetLocaleEn(t)
	t.Cleanup(ui.ResetReasoningFold)

	t.Run("marks a user turn with its own prefix, not the model's", func(t *testing.T) {
		userFrame := MemoizedMessageProps{Item: memTestHistoryItem("my question"), Index: 0}.Render()
		assistantFrame := MemoizedMessageProps{
			Item: core.ChatHistoryItem{
				Message:      core.ChatMessage{Role: "assistant", Content: "my answer"},
				ContextItems: []core.ContextItemWithID{},
			},
			Index: 1,
		}.Render()
		if !strings.Contains(userFrame, "> my question") {
			t.Fatalf("user frame missing prefix: %q", userFrame)
		}
		if !strings.Contains(assistantFrame, "my answer") {
			t.Fatalf("assistant frame missing answer: %q", assistantFrame)
		}
		if strings.Contains(assistantFrame, "✦") || strings.Contains(assistantFrame, "> my answer") {
			t.Fatalf("assistant frame has wrong marker: %q", assistantFrame)
		}
	})

	t.Run("folds stored reasoning until it is expanded above the answer", func(t *testing.T) {
		item := core.ChatHistoryItem{
			Message:      core.ChatMessage{Role: "assistant", Content: "the answer"},
			ContextItems: []core.ContextItemWithID{},
			Reasoning:    &core.Reasoning{Active: false, Text: "checking the parser", StartAt: 0},
		}
		folded := MemoizedMessageProps{Item: item, Index: 0}.Render()
		if !strings.Contains(folded, "Thinking  click to expand") {
			t.Fatalf("folded frame missing hint: %q", folded)
		}
		if strings.Contains(folded, "checking the parser") {
			t.Fatalf("folded frame leaked reasoning: %q", folded)
		}
		ui.ToggleReasoningExpanded()
		frame := MemoizedMessageProps{Item: item, Index: 0}.Render()
		if !strings.Contains(frame, "checking the parser") {
			t.Fatalf("expanded frame missing reasoning: %q", frame)
		}
		if strings.Index(frame, "checking the parser") >= strings.Index(frame, "the answer") {
			t.Fatalf("reasoning should appear above the answer: %q", frame)
		}
	})

	t.Run("should display string content as-is", func(t *testing.T) {
		frame := MemoizedMessageProps{Item: memTestHistoryItem("Just a simple text message"), Index: 1}.Render()
		if !strings.Contains(frame, "Just a simple text message") {
			t.Fatalf("frame = %q", frame)
		}
	})

	t.Run("should display message with images using placeholders", func(t *testing.T) {
		parts := []core.MessagePart{
			{Type: "text", Text: "Here is an image: "},
			{Type: "imageUrl", ImageURL: &core.ImageURLPart{URL: "data:image/png;base64,abc123"}},
			{Type: "text", Text: " and some more text"},
		}
		frame := MemoizedMessageProps{Item: memTestHistoryItem(parts), Index: 1}.Render()
		if !strings.Contains(frame, "Here is an image: [Image #1] and some more text") {
			t.Fatalf("frame = %q", frame)
		}
		if strings.Contains(frame, "data:image/png;base64,abc123") || strings.Contains(frame, "imageUrl") {
			t.Fatalf("frame leaked raw image data: %q", frame)
		}
	})

	t.Run("should display message with multiple images using incrementing placeholders", func(t *testing.T) {
		parts := []core.MessagePart{
			{Type: "text", Text: "First "},
			{Type: "imageUrl", ImageURL: &core.ImageURLPart{URL: "data:image/png;base64,abc123"}},
			{Type: "text", Text: " then text "},
			{Type: "imageUrl", ImageURL: &core.ImageURLPart{URL: "data:image/jpeg;base64,def456"}},
			{Type: "text", Text: " end"},
		}
		frame := MemoizedMessageProps{Item: memTestHistoryItem(parts), Index: 1}.Render()
		if !strings.Contains(frame, "First [Image #1] then text [Image #2] end") {
			t.Fatalf("frame = %q", frame)
		}
		if strings.Contains(frame, "data:image/png;base64") || strings.Contains(frame, "data:image/jpeg;base64") {
			t.Fatalf("frame leaked raw image data: %q", frame)
		}
	})

	t.Run("should display message with only images", func(t *testing.T) {
		parts := []core.MessagePart{
			{Type: "imageUrl", ImageURL: &core.ImageURLPart{URL: "data:image/png;base64,abc123"}},
			{Type: "imageUrl", ImageURL: &core.ImageURLPart{URL: "data:image/png;base64,def456"}},
		}
		frame := MemoizedMessageProps{Item: memTestHistoryItem(parts), Index: 1}.Render()
		if !strings.Contains(frame, "[Image #1][Image #2]") {
			t.Fatalf("frame = %q", frame)
		}
	})

	t.Run("should handle empty text parts gracefully", func(t *testing.T) {
		parts := []core.MessagePart{
			{Type: "text", Text: ""},
			{Type: "imageUrl", ImageURL: &core.ImageURLPart{URL: "data:image/png;base64,abc123"}},
			{Type: "text", Text: ""},
		}
		frame := MemoizedMessageProps{Item: memTestHistoryItem(parts), Index: 1}.Render()
		if !strings.Contains(frame, "[Image #1]") {
			t.Fatalf("frame = %q", frame)
		}
		if strings.Contains(frame, "data:image/png;base64") {
			t.Fatalf("frame leaked raw image data: %q", frame)
		}
	})

	t.Run("should display text-only message parts as regular string", func(t *testing.T) {
		parts := []core.MessagePart{{Type: "text", Text: "Just text, no images here"}}
		frame := MemoizedMessageProps{Item: memTestHistoryItem(parts), Index: 1}.Render()
		if !strings.Contains(frame, "Just text, no images here") {
			t.Fatalf("frame = %q", frame)
		}
	})

	t.Run("should handle unknown part types by converting to JSON", func(t *testing.T) {
		parts := []any{
			map[string]any{"type": "text", "text": "Start "},
			map[string]any{"type": "unknown", "data": map[string]any{"some": "data"}},
			map[string]any{"type": "text", "text": " end"},
		}
		frame := MemoizedMessageProps{Item: memTestHistoryItem(parts), Index: 1}.Render()
		if !strings.Contains(frame, `Start {"type":"unknown","data":{"some":"data"}} end`) {
			t.Fatalf("frame = %q", frame)
		}
	})

	t.Run("should handle non-array non-string content by converting to JSON", func(t *testing.T) {
		frame := MemoizedMessageProps{Item: memTestHistoryItem(map[string]any{"someObject": "data"}), Index: 1}.Render()
		if !strings.Contains(frame, `{"someObject":"data"}`) {
			t.Fatalf("frame = %q", frame)
		}
	})

	t.Run("displays attachment parts as placeholders", func(t *testing.T) {
		parts := []core.MessagePart{
			{Type: "text", Text: "see "},
			{Type: "attachment", Attachment: &core.AttachmentRef{
				Kind: "image",
				Ref:  "abc",
				Mime: "image/png",
				Size: 10,
				Name: "shot.png",
			}},
		}
		frame := MemoizedMessageProps{Item: memTestHistoryItem(parts), Index: 1}.Render()
		if !strings.Contains(frame, "see [Image: shot.png]") {
			t.Fatalf("frame = %q", frame)
		}
		if strings.Contains(frame, "abc") {
			t.Fatalf("frame leaked attachment ref: %q", frame)
		}
	})
}
