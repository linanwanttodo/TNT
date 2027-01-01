// useLocale 测试：locale 变化时翻译文本随之变化。
//
// 来源：extensions/cli/src/ui/hooks/useLocale.test.tsx
package hooks

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

func TestUseLocaleRerendersTranslatedText(t *testing.T) {
	original := i18n.GetLocale()
	t.Cleanup(func() { i18n.SetLocale(original) })

	i18n.SetLocale(i18n.LocaleEn)
	if got := UseLocale(); got != i18n.LocaleEn {
		t.Fatalf("locale = %q, want en", got)
	}
	frame := i18n.T("status.think", nil) + " " + string(UseLocale())
	if !strings.Contains(frame, "effort") {
		t.Fatalf("frame = %q, want effort", frame)
	}

	// 订阅回调对应 TS 的 useSyncExternalStore 重渲染。
	notified := false
	unsub := i18n.SubscribeLocale(func() { notified = true })
	defer unsub()
	i18n.SetLocale(i18n.LocaleZhCN)
	if !notified {
		t.Fatal("locale subscribers were not notified")
	}
	frame = i18n.T("status.think", nil) + " " + string(UseLocale())
	if strings.Contains(frame, "effort") {
		t.Fatalf("frame = %q, should not contain effort", frame)
	}
	if !strings.Contains(frame, "zh-CN") {
		t.Fatalf("frame = %q, want zh-CN", frame)
	}
}
