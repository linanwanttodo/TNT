// 鼠标捕获开关契约测试。
// 来源：extensions/cli/src/ui/utils/mouseToggle.test.ts
package utils

import (
	"strings"
	"testing"
)

func TestMouseCaptureToggleContract(t *testing.T) {
	t.Run("MOUSE_ENABLE requests SGR mouse reporting and MOUSE_DISABLE revokes it", func(t *testing.T) {
		if !strings.Contains(MouseEnable, "\x1b[?1000h") {
			t.Fatal("MOUSE_ENABLE should contain 1000h")
		}
		if !strings.Contains(MouseEnable, "\x1b[?1006h") {
			t.Fatal("MOUSE_ENABLE should contain 1006h")
		}
		if !strings.Contains(MouseDisable, "\x1b[?1000l") {
			t.Fatal("MOUSE_DISABLE should contain 1000l")
		}
	})

	t.Run("mouse sequences are never read as key presses", func(t *testing.T) {
		if !IsTerminalMouseSequence("\x1b[<0;12;34M") {
			t.Fatal("press sequence should match")
		}
		if !IsTerminalMouseSequence("\x1b[<0;12;34m") {
			t.Fatal("release sequence should match")
		}
		if IsTerminalMouseSequence("hello") {
			t.Fatal("hello should not match")
		}
	})
}
