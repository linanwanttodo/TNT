// ToolDiffView 终端安全测试：变更行里的控制序列不能到达终端。
// 来源：extensions/cli/src/ui/components/ToolDiffView.escape.test.tsx
package ui

import (
	"strings"
	"testing"

	uiutils "github.com/linanwanttodo/TNT/internal/cli/ui/utils"
)

func TestToolDiffViewTerminalSafety(t *testing.T) {
	esc := string(rune(0x1b))
	bel := string(rune(0x07))
	diff := strings.Join([]string{
		"--- a/src/x.ts",
		"+++ b/src/x.ts",
		"@@ -1 +1 @@",
		`-const a = "1";`,
		`+const a = "2";`,
	}, "\n")
	show := func(content string) string {
		return strings.Join(RenderToolDiffView(ToolDiffViewProps{DiffContent: content, Expanded: true}), "\n")
	}

	t.Run("does not pass a control sequence from a changed line through", func(t *testing.T) {
		frame := show(strings.Replace(diff, `"2"`, `"2`+esc+`]0;pwned`+bel+`"`, 1))
		if strings.Contains(frame, esc+"]0;") {
			t.Fatalf("control sequence leaked:\n%s", frame)
		}
		if !strings.Contains(uiutils.StripUnsafeCharacters(frame), "const a") {
			t.Fatalf("row text missing:\n%s", frame)
		}
	})

	t.Run("still renders the ordinary rows", func(t *testing.T) {
		if !strings.Contains(uiutils.StripUnsafeCharacters(show(diff)), `const a = "1"`) {
			t.Fatalf("ordinary diff row missing")
		}
	})
}
