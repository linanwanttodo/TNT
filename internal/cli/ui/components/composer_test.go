// Composer 测试：跳转提示行点击回到最新消息，跟随尾部时空白行点击无动作。
//
// 来源：extensions/cli/src/ui/components/Composer.test.tsx
package components

import (
	"strings"
	"testing"
)

func TestComposerJumpHint(t *testing.T) {
	t191SetLocaleEn(t)

	t.Run("jumps to the latest message when the hint row is clicked", func(t *testing.T) {
		jumps := 0
		composer := NewComposer(ComposerProps{
			Following:      false,
			CurrentScreen:  "chat",
			Columns:        80,
			OnJumpToLatest: func() { jumps++ },
		})
		if !strings.Contains(composer.Render(), "Jump to latest message") {
			t.Fatalf("frame missing jump hint: %q", composer.Render())
		}
		if !composer.HandleClick(1, 40) {
			t.Fatal("click on hint row should be handled")
		}
		if jumps != 1 {
			t.Fatalf("jump count = %d, want 1", jumps)
		}
	})

	t.Run("leaves a click on the blank reserved row alone at the tail", func(t *testing.T) {
		jumps := 0
		composer := NewComposer(ComposerProps{
			Following:      true,
			CurrentScreen:  "chat",
			Columns:        80,
			OnJumpToLatest: func() { jumps++ },
		})
		if strings.Contains(composer.Render(), "Jump to latest message") {
			t.Fatalf("frame should not show the jump hint at the tail: %q", composer.Render())
		}
		composer.HandleClick(1, 40)
		if jumps != 0 {
			t.Fatalf("jump count = %d, want 0", jumps)
		}
	})
}
