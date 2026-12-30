// 终端执行器注册点：安装/清空，以及客户端终端转后台作业时的结果文案。
// 来源：extensions/cli/src/tools/terminalRunner.test.ts
package tools_test

import (
	"context"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/terminal"
	"github.com/linanwanttodo/TNT/internal/core/tools"
)

type fakeTerminalRunner struct {
	result terminal.TerminalRunResult
}

func (r fakeTerminalRunner) Run(ctx context.Context, options terminal.TerminalRunOptions) (terminal.TerminalRunResult, error) {
	return r.result, nil
}

func TestTerminalRunnerRegistry(t *testing.T) {
	defer terminal.SetTerminalRunner(nil)

	t.Run("installs and clears the active runner", func(t *testing.T) {
		runner := fakeTerminalRunner{}
		if terminal.GetTerminalRunner() != nil {
			t.Fatal("runner should start nil")
		}
		terminal.SetTerminalRunner(runner)
		if terminal.GetTerminalRunner() == nil {
			t.Fatal("runner should be installed")
		}
		terminal.SetTerminalRunner(nil)
		if terminal.GetTerminalRunner() != nil {
			t.Fatal("runner should be cleared")
		}
	})

	t.Run("reports a client-terminal background job with its job id", func(t *testing.T) {
		terminal.SetTerminalRunner(fakeTerminalRunner{result: terminal.TerminalRunResult{
			Output:          "partial\n",
			TimedOut:        true,
			BackgroundJobId: "bg-1-1",
		}})
		bash := findBuiltInTool(t, "Bash")
		result, err := bash.Run(map[string]any{"command": "npm run dev"}, nil)
		if err != nil {
			t.Fatal(err)
		}
		output := tools.ToolResultContent(result)
		for _, want := range []string{"Command moved to background", "bg-1-1", "partial"} {
			if !strings.Contains(output, want) {
				t.Fatalf("missing %q in:\n%s", want, output)
			}
		}
		if strings.Contains(output, "timed out") {
			t.Fatalf("background job must not report timed out:\n%s", output)
		}
	})
}
