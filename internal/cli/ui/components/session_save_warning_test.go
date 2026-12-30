// SessionSaveWarning 测试：成功时为空、失败显示原因、超长原因截断。
// 来源：extensions/cli/src/ui/components/SessionSaveWarning.test.tsx
package components

import (
	"errors"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/session"
)

func TestSessionSaveWarning(t *testing.T) {
	previous := i18n.GetLocale()
	i18n.SetLocale(i18n.LocaleEn)
	t.Cleanup(func() {
		i18n.SetLocale(previous)
		session.ClearLastSessionSaveFailure()
	})

	t.Run("renders nothing when last save succeeded", func(t *testing.T) {
		if got := RenderSessionSaveWarning(); got != "" {
			t.Fatalf("got %q, want empty", got)
		}
	})

	t.Run("shows the failure reason", func(t *testing.T) {
		session.RecordSessionSaveFailure(errors.New("ENOSPC: no space left on device"))
		frame := RenderSessionSaveWarning()
		if !strings.Contains(frame, "Save failed") || !strings.Contains(frame, "ENOSPC: no space left on device") {
			t.Fatalf("unexpected frame %q", frame)
		}
		session.ClearLastSessionSaveFailure()
	})

	t.Run("truncates a long failure reason", func(t *testing.T) {
		long := strings.Repeat("x", 120)
		session.RecordSessionSaveFailure(errors.New(long))
		frame := RenderSessionSaveWarning()
		if !strings.Contains(frame, "...") {
			t.Fatalf("expected ellipsis in %q", frame)
		}
		if strings.Contains(frame, long) {
			t.Fatalf("long reason should be truncated: %q", frame)
		}
		session.ClearLastSessionSaveFailure()
	})
}
