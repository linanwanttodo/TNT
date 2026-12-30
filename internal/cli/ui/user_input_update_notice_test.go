// 更新提示测试：更新状态不再出现在 composer 页脚（提示移到了 intro banner）。
// 来源：extensions/cli/src/ui/UserInput.updateNotice.test.tsx
package ui

import (
	"strings"
	"testing"
)

func TestComposerFooterOmitsUpdateNotice(t *testing.T) {
	t.Run("omits an available update from the footer row", func(t *testing.T) {
		h := newUI183Composer(t, nil)
		lines := strings.Split(h.frame(), "\n")
		footer := lines[len(lines)-1]
		if strings.Contains(footer, "Update available") || strings.Contains(footer, "v0.1.0") {
			t.Fatalf("footer = %q", footer)
		}
	})

	t.Run("omits an in-progress update from the footer row", func(t *testing.T) {
		h := newUI183Composer(t, nil)
		frame := h.frame()
		if strings.Contains(frame, "Updating") || strings.Contains(frame, "42%") {
			t.Fatalf("frame:\n%s", frame)
		}
	})
}
