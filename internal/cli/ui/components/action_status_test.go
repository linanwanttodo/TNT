// ActionStatus 测试：状态行终端转义安全、token 计数门控、停滞检测与颜色。
//
// 来源：extensions/cli/src/ui/components/ActionStatus.test.tsx
package components

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

func t191SetLocaleEn(t *testing.T) {
	t.Helper()
	i18n.SetLocale(i18n.LocaleEn)
	t.Cleanup(func() { i18n.SetLocale(i18n.LocaleEn) })
}

func intPtr(value int) *int { return &value }

func TestActionStatusTerminalSafety(t *testing.T) {
	t191SetLocaleEn(t)
	esc := string(rune(0x1b))
	bel := string(rune(0x07))

	t.Run("does not pass a control sequence from the status message through", func(t *testing.T) {
		frame := RenderActionStatus(ActionStatusProps{
			Visible:   true,
			StartTime: 1000,
			Message:   "working" + esc + "]0;pwned" + bel + " on",
		}, 1000)
		if strings.Contains(frame, esc+"]0;") {
			t.Fatalf("frame leaked control sequence: %q", frame)
		}
		if !strings.Contains(frame, "working") || !strings.Contains(frame, "on") {
			t.Fatalf("frame missing message text: %q", frame)
		}
	})

	t.Run("does not pass a control sequence from the extra hint through", func(t *testing.T) {
		frame := RenderActionStatus(ActionStatusProps{
			Visible:        true,
			StartTime:      1000,
			Message:        "working",
			AdditionalHint: "hint" + esc + "]2;evil" + bel + " tail",
		}, 1000)
		if strings.Contains(frame, esc+"]2;") {
			t.Fatalf("frame leaked control sequence: %q", frame)
		}
		if !strings.Contains(frame, "tail") {
			t.Fatalf("frame missing hint tail: %q", frame)
		}
	})
}

func TestActionStatusTokenGating(t *testing.T) {
	t191SetLocaleEn(t)

	t.Run("shows the counter as soon as the stream produced tokens", func(t *testing.T) {
		frame := RenderActionStatus(ActionStatusProps{
			Visible:    true,
			StartTime:  0,
			Message:    "Thinking",
			TokenCount: intPtr(400),
		}, 0)
		if !strings.Contains(frame, "400 tokens") {
			t.Fatalf("frame missing token counter: %q", frame)
		}
	})

	t.Run("hides the counter while the stream is silent", func(t *testing.T) {
		frame := RenderActionStatus(ActionStatusProps{Visible: true, StartTime: 0, Message: "Thinking"}, 0)
		if strings.Contains(frame, "tokens") {
			t.Fatalf("frame should hide token counter: %q", frame)
		}
	})

	t.Run("shows the counter immediately in verbose mode", func(t *testing.T) {
		frame := RenderActionStatus(ActionStatusProps{
			Visible:    true,
			StartTime:  1000,
			Message:    "Thinking",
			TokenCount: intPtr(123),
			Verbose:    true,
		}, 1000)
		if !strings.Contains(frame, "↓ 123 tokens") {
			t.Fatalf("frame missing verbose token counter: %q", frame)
		}
	})
}

func TestActionStatusStallDetection(t *testing.T) {
	t191SetLocaleEn(t)

	t.Run("turns a stall on exactly at the threshold", func(t *testing.T) {
		if IsOutputStalled(StallThresholdMs-1, 0, intPtr(40), false) {
			t.Fatal("stall should be false below threshold")
		}
		if !IsOutputStalled(StallThresholdMs, 0, intPtr(40), false) {
			t.Fatal("stall should be true at threshold")
		}
	})

	t.Run("does not call a running tool a stall", func(t *testing.T) {
		if IsOutputStalled(60_000, 0, intPtr(40), true) {
			t.Fatal("active tools should not be flagged as a stall")
		}
	})

	t.Run("has nothing to stall when the caller reports no output", func(t *testing.T) {
		if IsOutputStalled(60_000, 0, nil, false) {
			t.Fatal("missing token count should not be flagged as a stall")
		}
	})

	t.Run("paints the spinner and message red only while stalled", func(t *testing.T) {
		message, spinner := StatusColors(true, "dim", "gray")
		if message != "red" || spinner != "red" {
			t.Fatalf("stalled colors = %q/%q, want red/red", message, spinner)
		}
		message, spinner = StatusColors(false, "dim", "gray")
		if message != "dim" || spinner != "gray" {
			t.Fatalf("running colors = %q/%q, want dim/gray", message, spinner)
		}
	})
}
