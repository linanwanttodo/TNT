// 主题屏幕接线测试：渲染、上下选择、Enter 提交与 Esc 关闭。
package components

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/cli/ui"
	"github.com/linanwanttodo/TNT/internal/cli/ui/screens"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

func TestThemeNavScreen(t *testing.T) {
	previous := i18n.GetLocale()
	i18n.SetLocale(i18n.LocaleEn)
	t.Cleanup(func() { i18n.SetLocale(previous) })

	if screens.ScreenRenderers[screens.ScreenTheme] == nil {
		t.Fatalf("theme renderer is not registered")
	}

	var selected []string
	closed := 0
	props := screens.ScreenProps{CloseCurrentScreen: func() { closed++ }}
	nav := newThemeNavModelWith(props, func(name string) { selected = append(selected, name) })

	if frame := nav.Render(); !strings.Contains(frame, "Theme") {
		t.Fatalf("theme frame:\n%s", frame)
	}

	nav.HandleKey("", ui.KeyState{DownArrow: true})
	if nav.selector.SelectedIndex != 1 {
		t.Fatalf("selectedIndex = %d, want 1", nav.selector.SelectedIndex)
	}
	nav.HandleKey("", ui.KeyState{UpArrow: true})
	if nav.selector.SelectedIndex != 0 {
		t.Fatalf("selectedIndex = %d, want 0", nav.selector.SelectedIndex)
	}
	nav.HandleKey("", ui.KeyState{DownArrow: true})
	nav.HandleKey("", ui.KeyState{Return: true})
	if len(selected) != 1 || selected[0] != "dark" {
		t.Fatalf("selected = %v, want [dark]", selected)
	}
	if closed != 1 {
		t.Fatalf("closed = %d, want 1", closed)
	}

	nav.HandleKey("", ui.KeyState{Escape: true})
	if closed != 2 {
		t.Fatalf("closed = %d, want 2 after escape", closed)
	}
}
