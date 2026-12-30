// 重复调用建议测试：相同工具与参数连续达到阈值时给出提醒并随结果发送。
//
// 来源：extensions/cli/src/stream/streamChatResponse.repeatCall.test.ts
package stream_test

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/loop"
	stream "github.com/linanwanttodo/TNT/internal/core/stream"
)

func TestRepeatCallGuardComposesAdvice(t *testing.T) {
	guard := loop.NewRepeatCallGuard(nil)
	for i := 0; i < 2; i++ {
		if note := guard.Record("Read", `{"filepath":"/x.txt"}`); note != nil {
			t.Fatalf("unexpected advice at call %d: %q", i+1, *note)
		}
	}
	third := guard.Record("Read", `{"filepath":"/x.txt"}`)
	if third == nil {
		t.Fatal("missing advice at third call")
	}
	if !strings.Contains(*third, "Read") || !strings.Contains(*third, "3 times in a row") {
		t.Fatalf("advice = %q", *third)
	}
	var fifth *string
	for i := 0; i < 2; i++ {
		fifth = guard.Record("Read", `{"filepath":"/x.txt"}`)
	}
	if fifth == nil || !strings.Contains(*fifth, "5 times in a row") || !strings.Contains(*fifth, "filepath") {
		t.Fatalf("fifth advice = %v", fifth)
	}
}

func TestRepeatCallAdviceFormatsAsTailReminder(t *testing.T) {
	guard := loop.NewRepeatCallGuard(nil)
	var note *string
	for i := 0; i < 3; i++ {
		note = guard.Record("Read", `{"filepath":"/x.txt"}`)
	}
	if note == nil {
		t.Fatal("missing advice")
	}
	wrapped := stream.FormatTailReminder(*note)
	if !strings.Contains(wrapped, "<system-reminder>") {
		t.Fatalf("reminder = %q", wrapped)
	}
}
