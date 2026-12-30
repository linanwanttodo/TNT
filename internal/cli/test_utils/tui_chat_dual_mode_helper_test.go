// TUIChat 双模式辅助函数的冒烟守卫（对应 TS 的 defined 断言）。
//
// 来源：extensions/cli/test-utils/TUIChat.dualModeHelper.test.ts
package test_utils

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/cli/ui"
)

func TestTUIChatDualModeHelper(t *testing.T) {
	t.Run("exports helper functions", func(t *testing.T) {
		// Go vet 不允许函数与 nil 比较，这里改为实际调用一次确认可用。
		ran := 0
		RunBothModes(t, "smoke", func(t *testing.T, mode TestMode) {
			if mode != TestModeLocal && mode != TestModeRemote {
				t.Fatalf("unexpected mode %q", mode)
			}
			ran++
		})
		if ran != 2 {
			t.Fatalf("expected both modes to run, ran %d", ran)
		}
		singleRan := 0
		RunSingleMode(t, "smoke-single", TestModeLocal, func(t *testing.T) { singleRan++ })
		if singleRan != 1 {
			t.Fatalf("expected single mode to run once, ran %d", singleRan)
		}
		tree := RenderInMode(TestModeRemote, ui.AppRootProps{})
		if tree == nil {
			t.Fatal("RenderInMode returned nil")
		}
	})
}
