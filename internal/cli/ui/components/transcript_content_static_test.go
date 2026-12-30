// 转录内容在非 alternate screen 下的渲染测试：历史与流式尾部都要出现。
// 来源：extensions/cli/src/ui/components/TranscriptContent.static.test.tsx
package components

import (
	"os"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

func TestTranscriptContentWithoutAlternateScreen(t *testing.T) {
	previous, had := os.LookupEnv("TNT_ALT_SCREEN")
	os.Setenv("TNT_ALT_SCREEN", "0")
	t.Cleanup(func() {
		if had {
			os.Setenv("TNT_ALT_SCREEN", previous)
		} else {
			os.Unsetenv("TNT_ALT_SCREEN")
		}
	})

	history := []core.ChatHistoryItem{
		{Message: core.ChatMessage{Role: "user", Content: "old question"}},
	}
	renderMessage := func(item core.ChatHistoryItem, _ int, _ []core.ChatHistoryItem) string {
		if text, ok := item.Message.Content.(string); ok {
			return text
		}
		return ""
	}
	renderWith := func(streaming string) string {
		return RenderTranscriptContent(MainContentProps{
			ShowIntroMessage:   false,
			ChatHistory:        history,
			RenderMessage:      renderMessage,
			StreamingText:      streaming,
			StreamingReasoning: "",
		})
	}

	frame := renderWith("a")
	frame += "\n" + renderWith("a b")
	frame += "\n" + renderWith("a b c")
	if !strings.Contains(frame, "old question") {
		t.Fatalf("frame missing history: %q", frame)
	}
	if !strings.Contains(renderWith("a b c"), "a b c") {
		t.Fatalf("frame missing streaming tail")
	}
}
