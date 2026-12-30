// 无头超时设置与武装的测试；同时检查 chat.go 确实持有这个截止时间。
//
// 来源：extensions/cli/src/commands/headlessTimeout.test.ts
package commands

import (
	"context"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

func TestResolveTimeoutSeconds(t *testing.T) {
	t.Run("falls back to the default when nothing usable is given", func(t *testing.T) {
		if got := ResolveTimeoutSeconds(nil); got != HEADLESS_DEFAULT_TIMEOUT_SECONDS {
			t.Errorf("nil = %d, want %d", got, HEADLESS_DEFAULT_TIMEOUT_SECONDS)
		}
		for _, raw := range []string{"", "abc", "-5"} {
			value := raw
			if got := ResolveTimeoutSeconds(&value); got != HEADLESS_DEFAULT_TIMEOUT_SECONDS {
				t.Errorf("%q = %d, want %d", raw, got, HEADLESS_DEFAULT_TIMEOUT_SECONDS)
			}
		}
	})

	t.Run("keeps a usable value, including the zero that means no deadline", func(t *testing.T) {
		fortyFive, zero := "45", "0"
		if got := ResolveTimeoutSeconds(&fortyFive); got != 45 {
			t.Errorf("45 = %d, want 45", got)
		}
		if got := ResolveTimeoutSeconds(&zero); got != 0 {
			t.Errorf("0 = %d, want 0", got)
		}
	})
}

func TestArmTimeout(t *testing.T) {
	t.Run("reports and aborts once the seconds pass", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		var fired int32
		cancelTimeout := ArmTimeout(cancel, 1, func() { atomic.AddInt32(&fired, 1) })

		time.Sleep(200 * time.Millisecond)
		if atomic.LoadInt32(&fired) != 0 || ctx.Err() != nil {
			t.Fatalf("fired=%d err=%v before the deadline", fired, ctx.Err())
		}
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) && atomic.LoadInt32(&fired) == 0 {
			time.Sleep(20 * time.Millisecond)
		}
		if atomic.LoadInt32(&fired) != 1 || ctx.Err() == nil {
			t.Fatalf("fired=%d err=%v after the deadline", fired, ctx.Err())
		}
		cancelTimeout()
	})

	t.Run("cancels before the deadline and then never fires", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		var fired int32
		cancelTimeout := ArmTimeout(cancel, 1, func() { atomic.AddInt32(&fired, 1) })

		cancelTimeout()
		time.Sleep(1200 * time.Millisecond)
		if atomic.LoadInt32(&fired) != 0 || ctx.Err() != nil {
			t.Fatalf("fired=%d err=%v, want none", fired, ctx.Err())
		}
	})

	t.Run("arms nothing for a non-positive deadline", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		var fired int32
		ArmTimeout(cancel, 0, func() { atomic.AddInt32(&fired, 1) })
		time.Sleep(50 * time.Millisecond)
		if atomic.LoadInt32(&fired) != 0 || ctx.Err() != nil {
			t.Fatalf("fired=%d err=%v, want none", fired, ctx.Err())
		}
	})
}

func TestHeadlessStreamCallHoldsDeadline(t *testing.T) {
	// 纯机制之外，这里钉住运行路径确实用了它：与其他源码形状守卫一样，
	// 只读持有这个承诺的函数体，而不是整个文件。
	source, err := os.ReadFile("chat.go")
	if err != nil {
		t.Fatalf("read chat.go: %v", err)
	}
	text := string(source)
	start := strings.Index(text, "func getStreamingResponse(")
	end := strings.Index(text, "// 处理并输出响应")
	if start < 0 || end < 0 || end <= start {
		t.Fatal("could not slice getStreamingResponse from chat.go")
	}
	body := text[start:end]

	if !strings.Contains(body, "ArmTimeout(") {
		t.Error("getStreamingResponse does not arm the deadline")
	}
	if !strings.Contains(body, "cancelTimeout()") {
		t.Error("getStreamingResponse does not cancel the deadline")
	}
	if !strings.Contains(body, `i18n.T("chat.timedOut"`) {
		t.Error("getStreamingResponse does not name the timeout to the user")
	}
	if !strings.Contains(body, "deadlineSeconds = *timeoutSeconds") {
		t.Error("getStreamingResponse does not let the flag win over the environment setting")
	}

	notice := i18n.T("chat.timedOut", map[string]any{"seconds": 2})
	for _, fragment := range []string{"--request-timeout", "TNT_HEADLESS_TIMEOUT", "2"} {
		if !strings.Contains(notice, fragment) {
			t.Errorf("timedOut notice %q missing %q", notice, fragment)
		}
	}
}
