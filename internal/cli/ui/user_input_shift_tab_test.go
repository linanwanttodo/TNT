// Shift+Tab 模式循环测试：Ask → Plan → Auto → YOLO → Ask，不再弹出旧菜单。
// 来源：extensions/cli/src/ui/UserInput.shiftTab.test.tsx
package ui

import (
	"strings"
	"testing"
)

func TestComposerShiftTabCycle(t *testing.T) {
	h := newUI183Composer(t, func(opts *UserInputOptions) {
		opts.InitialMode = "default"
	})
	badges := []string{h.frame()}
	for i := 0; i < 5; i++ {
		h.feed("\x1b[Z")
		badges = append(badges, h.frame())
	}
	if !strings.Contains(badges[1], "Plan") {
		t.Fatalf("badge 1 = %q", badges[1])
	}
	if !strings.Contains(badges[2], "Auto") {
		t.Fatalf("badge 2 = %q", badges[2])
	}
	if !strings.Contains(badges[3], "YOLO") {
		t.Fatalf("badge 3 = %q", badges[3])
	}
	if !strings.Contains(badges[4], "Ask") {
		t.Fatalf("badge 4 = %q", badges[4])
	}
	if strings.Contains(badges[1], "Ask before writes and commands") || strings.Contains(badges[1], "Esc to cancel") {
		t.Fatalf("mode menu should be gone:\n%s", badges[1])
	}
}
