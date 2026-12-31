// LiveToolOutput 文本上限测试。
//
// 来源：core/tools/liveOutput.vitest.ts
package tools

import (
	"strings"
	"testing"
)

func TestLiveToolOutput(t *testing.T) {
	t.Run("bounds the accumulated text and keeps the newest tail", func(t *testing.T) {
		live := NewLiveToolOutput(nil)
		live.Append(strings.Repeat("a", MaxLiveOutputChars+25))
		live.Append("tail")
		if len(live.text) != MaxLiveOutputChars {
			t.Fatalf("expected %d chars, got %d", MaxLiveOutputChars, len(live.text))
		}
		if !strings.HasSuffix(live.text, "tail") {
			t.Fatal("expected text to end with tail")
		}
	})
}

func TestLiveToolOutputStopPublishingAfterDispose(t *testing.T) {
	var published []string
	previous := liveOutputSink
	liveOutputSink = func(_ string, text string) { published = append(published, text) }
	t.Cleanup(func() { liveOutputSink = previous })

	live := NewLiveToolOutput(&ToolRunContext{ToolCallID: "call-1"})
	live.Dispose()
	live.Replace("late output")
	live.Append("more")
	live.Flush()
	if len(published) != 0 {
		t.Fatalf("disposed live output must not publish, got %v", published)
	}
}
