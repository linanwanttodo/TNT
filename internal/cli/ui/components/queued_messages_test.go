// QueuedMessages 测试：空队列不渲染、按顺序每行一条、控制键只在最后一行、多行折叠。
//
// 来源：extensions/cli/src/ui/components/QueuedMessages.test.tsx
package components

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/cli/stream"
)

func queuedTestMessage(id, text string) stream.QueuedMessage {
	return stream.QueuedMessage{ID: id, Message: text, Timestamp: 0}
}

func TestQueuedMessages(t *testing.T) {
	t191SetLocaleEn(t)

	t.Run("renders nothing when the queue is empty", func(t *testing.T) {
		if frame := RenderQueuedMessages(QueuedMessagesProps{}); frame != "" {
			t.Fatalf("frame = %q, want empty", frame)
		}
	})

	t.Run("renders one row per queued message in order", func(t *testing.T) {
		frame := RenderQueuedMessages(QueuedMessagesProps{Messages: []stream.QueuedMessage{
			queuedTestMessage("a", "first"),
			queuedTestMessage("b", "second"),
		}})
		if !strings.Contains(frame, "[queued] first") || !strings.Contains(frame, "[queued] second") {
			t.Fatalf("frame = %q", frame)
		}
		if strings.Index(frame, "first") >= strings.Index(frame, "second") {
			t.Fatalf("messages out of order: %q", frame)
		}
	})

	t.Run("trails the queue controls on the last queued row only", func(t *testing.T) {
		frame := RenderQueuedMessages(QueuedMessagesProps{Messages: []stream.QueuedMessage{
			queuedTestMessage("a", "first"),
			queuedTestMessage("b", "second"),
		}})
		if !strings.Contains(frame, "ctrl+x remove") || !strings.Contains(frame, "ctrl+r edit") {
			t.Fatalf("frame missing queue controls: %q", frame)
		}
		if strings.Count(frame, "ctrl+x remove") != 1 {
			t.Fatalf("queue controls should appear once: %q", frame)
		}
		if strings.Index(frame, "ctrl+x remove") <= strings.Index(frame, "[queued] first") {
			t.Fatalf("controls should trail the newest entry: %q", frame)
		}
	})

	t.Run("flattens a multi-line message into one row", func(t *testing.T) {
		frame := RenderQueuedMessages(QueuedMessagesProps{Messages: []stream.QueuedMessage{
			queuedTestMessage("a", "one\ntwo"),
		}})
		if !strings.Contains(frame, "[queued] one two") {
			t.Fatalf("frame = %q", frame)
		}
	})
}
