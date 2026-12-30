// CompactionBoundary 测试：边界行只画分隔线，MemoizedMessage 的压缩项不打印摘要正文。
//
// 来源：extensions/cli/src/ui/components/CompactionBoundary.test.tsx
package components

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

func TestCompactionBoundary(t *testing.T) {
	t191SetLocaleEn(t)

	t.Run("labels the boundary and keeps the summary out of the transcript", func(t *testing.T) {
		frame := RenderCompactionBoundary()
		if !strings.Contains(frame, "context compacted") {
			t.Fatalf("frame missing boundary label: %q", frame)
		}
		if strings.Contains(frame, "recap") {
			t.Fatalf("frame should not contain recap: %q", frame)
		}
	})

	t.Run("MemoizedMessage compaction item renders only the boundary rule", func(t *testing.T) {
		summary := "older turns were replaced by this summary"
		item := core.ChatHistoryItem{
			Message:             core.ChatMessage{Role: "assistant", Content: summary},
			ConversationSummary: summary,
			CompactionCheckpoint: &core.CompactionCheckpoint{
				Kind:         "compact-checkpoint",
				CompactionID: "test-checkpoint",
			},
		}
		frame := MemoizedMessageProps{Item: item, Index: 1}.Render()
		if !strings.Contains(frame, "context compacted") {
			t.Fatalf("frame missing boundary label: %q", frame)
		}
		if strings.Contains(frame, summary) {
			t.Fatalf("frame should not print the summary body: %q", frame)
		}
	})
}
