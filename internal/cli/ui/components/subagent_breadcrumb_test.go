// SubagentBreadcrumb 测试：代理类型、父会话 id 与 /back 提示，跟随 locale。
// 来源：extensions/cli/src/ui/components/SubagentBreadcrumb.test.tsx
package components

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

func TestSubagentBreadcrumb(t *testing.T) {
	original := i18n.GetLocale()
	i18n.SetLocale(i18n.LocaleEn)
	t.Cleanup(func() { i18n.SetLocale(original) })

	frame := strings.Join(RenderSubagentBreadcrumb("Explore", "parent-session"), "\n")
	for _, want := range []string{"subagent: Explore", "parent-session", "/back"} {
		if !strings.Contains(frame, want) {
			t.Fatalf("frame missing %q:\n%s", want, frame)
		}
	}

	i18n.SetLocale(i18n.LocaleZhCN)
	zh := strings.Join(RenderSubagentBreadcrumb("Explore", "p"), "\n")
	if !strings.Contains(zh, "子代理：Explore") {
		t.Fatalf("zh frame missing label:\n%s", zh)
	}
}
