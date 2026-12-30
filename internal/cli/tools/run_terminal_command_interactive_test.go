// Bash 交互提示：input 参数直接喂给命令 stdin，不经过交互界面。
// 来源：extensions/cli/src/tools/runTerminalCommand.interactive.test.ts
package tools_test

import (
	"runtime"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/tools"
)

func TestRunTerminalCommandInteractivePrompts(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell tests")
	}
	t.Setenv("TNT_PERSISTENT_SHELL", "")
	t.Cleanup(tools.ResetShellSessionsForTests)

	t.Run("feeds the input parameter to the command without prompting", func(t *testing.T) {
		out, err := runBashText(t, map[string]any{
			"command": `read answer; printf "got:%s" "$answer"`,
			"input":   "y",
		}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out, "got:y") {
			t.Fatalf("output = %q", out)
		}
	})

	t.Run("feeds the input parameter in the one-shot shell too", func(t *testing.T) {
		out, err := runBashText(t, map[string]any{
			"fresh":   true,
			"command": `read answer; printf "got:%s" "$answer"`,
			"input":   "y",
		}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out, "got:y") {
			t.Fatalf("output = %q", out)
		}
	})

	// TS 的交互界面用例通过 commandInputService 的事件总线（attachSurface）。
	// Go 的 shellInputOutcome/shellCommandInputHook 使用未导出类型，外部包无法构造响应，
	// 也无法驱动 no-surface/cancel 分支；该差异记录在报告。
	t.Skip("interactive surface answers use the unexported shellInputOutcome type in Go")
}
