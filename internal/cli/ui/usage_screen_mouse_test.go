// 用量面板页签栏：鼠标点击与左右方向键按同一顺序切换页签。
package ui

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

func TestUsageScreenMouseClicksTabs(t *testing.T) {
	previous := i18n.GetLocale()
	i18n.SetLocale(i18n.LocaleEn)
	t.Cleanup(func() { i18n.SetLocale(previous) })

	screen := NewUsageScreen(UsageScreenOptions{Columns: func() int { return 100 }})
	screen.Lines()
	if len(screen.tabSpans) != len(usageTabs) {
		t.Fatalf("tab spans = %d, want %d", len(screen.tabSpans), len(usageTabs))
	}
	span := screen.tabSpans[2]
	if !screen.HandleMouse(screen.tabRow, screen.contentLeft+span.Start+1, "press") {
		t.Fatal("click on the Session tab was not handled")
	}
	if screen.activeTab() != UsageTabSession {
		t.Fatalf("active tab = %q, want %q", screen.activeTab(), UsageTabSession)
	}
	if screen.HandleMouse(screen.tabRow-1, screen.contentLeft+span.Start+1, "press") {
		t.Fatal("click above the tab row must not switch tabs")
	}
}
