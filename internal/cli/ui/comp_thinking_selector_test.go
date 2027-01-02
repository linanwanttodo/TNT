// 思考深度选择器测试：渲染档位、上下选择、Enter 生效并写回设置、Esc 返回，
// 以及点击状态栏 effort 区域打开选择器。
package ui

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/session"
)

func TestThinkingSelector(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	originalWrite := thinkingWriteSettingsValue
	thinkingWriteSettingsValue = func(filePath, key string, value any) error { return nil }
	t.Cleanup(func() {
		thinkingWriteSettingsValue = originalWrite
		session.SetReasoningOverride(nil)
	})

	var picked []session.ReasoningDepth
	cancelled := 0
	selector := NewThinkingSelector(ThinkingSelectorProps{
		Current: session.ReasoningOff,
		Columns: 80,
		OnSelect: func(depth session.ReasoningDepth) {
			picked = append(picked, depth)
		},
		OnCancel: func() { cancelled++ },
	})

	frame := selector.Render()
	for _, want := range []string{"Off", "Low", "Medium", "High", "Extra high", "Max", "default"} {
		if !strings.Contains(frame, want) {
			t.Fatalf("frame missing %q:\n%s", want, frame)
		}
	}

	selector.HandleKey("", KeyState{DownArrow: true})
	if selector.SelectedIndex != 1 {
		t.Fatalf("selectedIndex = %d, want 1", selector.SelectedIndex)
	}
	selector.HandleKey("", KeyState{UpArrow: true})
	if selector.SelectedIndex != 0 {
		t.Fatalf("selectedIndex = %d, want 0", selector.SelectedIndex)
	}
	selector.HandleKey("", KeyState{DownArrow: true})
	selector.HandleKey("", KeyState{Return: true})
	if len(picked) != 1 || picked[0] != session.ReasoningLow {
		t.Fatalf("picked = %v, want [low]", picked)
	}
	if override := session.GetReasoningOverride(); override == nil || *override != session.ReasoningLow {
		t.Fatalf("override = %v, want low", override)
	}
	selector.HandleKey("", KeyState{Escape: true})
	if cancelled != 1 {
		t.Fatalf("cancelled = %d, want 1", cancelled)
	}
}

func TestStatusBarThinkingRegionOpensSelector(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	originalWrite := thinkingWriteSettingsValue
	thinkingWriteSettingsValue = func(filePath, key string, value any) error { return nil }
	t.Cleanup(func() {
		thinkingWriteSettingsValue = originalWrite
		session.SetReasoningOverride(nil)
	})

	chat := t18Chat("")
	chat.Props.ModelName = "gpt-4.1"
	chat.Props.Columns = 120
	chat.View()
	if chat.footerThinkStart < 0 || chat.footerThinkEnd < chat.footerThinkStart {
		t.Fatalf("thinking region not recorded: %d..%d", chat.footerThinkStart, chat.footerThinkEnd)
	}
	if !strings.Contains(stripANSIForWidth(chat.View()), "gpt-4.1:default") {
		t.Fatalf("status bar missing effort label:\n%s", chat.View())
	}
	if !chat.HandleComposerMouse(chat.footerRow, chat.footerThinkStart+1, "press") {
		t.Fatalf("click on thinking region was not handled")
	}
	if chat.NavScreen != "thinking" {
		t.Fatalf("nav screen = %q, want thinking", chat.NavScreen)
	}
	if !strings.Contains(chat.View(), "Set or show the reasoning depth") {
		t.Fatalf("thinking selector frame:\n%s", chat.View())
	}
	chat.HandleKey("", lo18Key{Escape: true})
	if chat.ActiveScreen() {
		t.Fatalf("escape should close the selector")
	}
}
