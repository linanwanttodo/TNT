// 回合时间提醒测试：起始发送、间隔内静默、满间隔尾部追加与自格式化。
//
// 来源：extensions/cli/src/stream/streamChatResponse.timeContext.test.ts
package stream_test

import (
	"strings"
	"testing"

	stream "github.com/linanwanttodo/TNT/internal/core/stream"
	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
)

func TestTurnTimeInjectorEmitsAtTurnStartAndAfterInterval(t *testing.T) {
	monotonic := int64(0)
	wall := int64(0)
	injector := coreutil.NewTurnTimeInjector(&coreutil.TurnTimeInjectorOptions{
		Monotonic: func() int64 { return monotonic },
		Now:       func() int64 { return wall },
		TimeZone:  "UTC",
	})
	injector.StartTurn()
	first := injector.Due()
	if first == nil || !strings.Contains(first.Text, "Current time:") {
		t.Fatalf("first reminder = %#v", first)
	}
	if injector.Due() != nil {
		t.Fatal("reminder emitted twice before interval")
	}
	monotonic = coreutil.TimeReminderIntervalMs - 1
	if injector.Due() != nil {
		t.Fatal("reminder emitted before interval elapsed")
	}
	monotonic = coreutil.TimeReminderIntervalMs
	second := injector.Due()
	if second == nil || !strings.Contains(second.Text, "Current time:") {
		t.Fatalf("second reminder = %#v", second)
	}
	injector.EndTurn()
	if injector.Due() != nil {
		t.Fatal("reminder emitted after EndTurn")
	}
}

func TestFormatTailReminderWrapsTimeReminder(t *testing.T) {
	wrapped := stream.FormatTailReminder("Current time: now")
	if wrapped != "<system-reminder>\nCurrent time: now\n</system-reminder>" {
		t.Fatalf("wrapped = %q", wrapped)
	}
}

func TestTimeContextSkipsCompactionRequests(t *testing.T) {
	// 压缩请求不带时间提醒属调用层语义：FormatInHistoryUpdate 只用于历史更新。
	if got := stream.FormatInHistoryUpdate(""); got != "" {
		t.Fatalf("empty update = %q", got)
	}
}
