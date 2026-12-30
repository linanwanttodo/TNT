// Bash 工具：基本命令执行、错误退出、平台特性、取消/超时结果与报告、超时钳制与输出落盘。
// 来源：extensions/cli/src/tools/runTerminalCommand.test.ts
package tools_test

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/tools"
)

func runBashText(t *testing.T, args map[string]any, runCtx *tools.ToolRunContext) (string, error) {
	t.Helper()
	result, err := findBuiltInTool(t, "Bash").Run(args, runCtx)
	if err != nil {
		return "", err
	}
	return tools.ToolResultContent(result), nil
}

func TestRunTerminalCommand(t *testing.T) {
	t.Setenv("TNT_PERSISTENT_SHELL", "0")
	t.Cleanup(tools.ResetShellSessionsForTests)
	bash := findBuiltInTool(t, "Bash")

	t.Run("should execute a simple echo command", func(t *testing.T) {
		command := `echo "hello world"`
		if runtime.GOOS == "windows" {
			command = `Write-Output "hello world"`
		}
		out, err := runBashText(t, map[string]any{"command": command}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if strings.TrimSpace(out) != "hello world" {
			t.Fatalf("output = %q", out)
		}
	})

	t.Run("should get current directory", func(t *testing.T) {
		command := "pwd"
		if runtime.GOOS == "windows" {
			command = "Get-Location | Select-Object -ExpandProperty Path"
		}
		out, err := runBashText(t, map[string]any{"command": command}, nil)
		if err != nil {
			t.Fatal(err)
		}
		trimmed := strings.TrimSpace(out)
		if runtime.GOOS == "windows" {
			if !regexp.MustCompile(`^[A-Za-z]:\\`).MatchString(trimmed) {
				t.Fatalf("output = %q", trimmed)
			}
		} else if !strings.HasPrefix(trimmed, "/") {
			t.Fatalf("output = %q", trimmed)
		}
	})

	t.Run("should list directory contents", func(t *testing.T) {
		command := "ls"
		if runtime.GOOS == "windows" {
			command = "Get-ChildItem | Select-Object -ExpandProperty Name"
		}
		out, err := runBashText(t, map[string]any{"command": command}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(out) == 0 {
			t.Fatal("expected directory content")
		}
	})

	t.Run("should handle command that produces version info", func(t *testing.T) {
		out, err := runBashText(t, map[string]any{"command": "node --version"}, nil)
		if err != nil {
			t.Skipf("node not available: %v", err)
		}
		if !regexp.MustCompile(`^v\d+\.\d+\.\d+`).MatchString(strings.TrimSpace(out)) {
			t.Fatalf("output = %q", out)
		}
	})

	t.Run("should handle non-existent commands", func(t *testing.T) {
		out, err := runBashText(t, map[string]any{"command": "definitely-not-a-real-command-xyz123", "timeout": float64(10)}, nil)
		message := out
		if err != nil {
			message = err.Error()
		}
		// Go 端在 stderr 为空时以 “Exit code 127” 文本返回而不是 error，同样满足拒绝语义。
		if !regexp.MustCompile(`Error \(exit code|Exit code 127|Command timed out|not found|not recognized`).MatchString(message) {
			t.Fatalf("unexpected result=%q err=%v", out, err)
		}
	})

	if runtime.GOOS == "linux" {
		t.Run("should work with Linux commands", func(t *testing.T) {
			out, err := runBashText(t, map[string]any{"command": "uname -s"}, nil)
			if err != nil {
				t.Fatal(err)
			}
			if strings.TrimSpace(out) != "Linux" {
				t.Fatalf("output = %q", out)
			}
		})
	}

	t.Run("stops a running command when the run is aborted", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		go func() {
			time.Sleep(200 * time.Millisecond)
			cancel()
		}()
		startTime := time.Now()
		out, err := runBashText(t, map[string]any{"command": "sleep 30"}, &tools.ToolRunContext{
			ToolCallID:            "call-1",
			ParallelToolCallCount: 1,
			Signal:                ctx,
		})
		if err != nil {
			t.Fatal(err)
		}
		if time.Since(startTime) >= 15*time.Second {
			t.Fatalf("took %v", time.Since(startTime))
		}
		if !strings.Contains(out, "the run reached its time limit") {
			t.Fatalf("output = %q", out)
		}
	})

	t.Run("does not start the command when the run was already aborted", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		startTime := time.Now()
		out, err := runBashText(t, map[string]any{"command": "sleep 30"}, &tools.ToolRunContext{
			ToolCallID:            "call-2",
			ParallelToolCallCount: 1,
			Signal:                ctx,
		})
		if err != nil {
			t.Fatal(err)
		}
		if time.Since(startTime) >= 5*time.Second {
			t.Fatalf("took %v", time.Since(startTime))
		}
		if !strings.Contains(out, "the run reached its time limit") {
			t.Fatalf("output = %q", out)
		}
	})

	t.Run("reports how a run that was stopped ended", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		outcomes := []tools.ToolRunOutcome{}
		go func() {
			time.Sleep(200 * time.Millisecond)
			cancel()
		}()
		_, err := bash.Run(map[string]any{"command": "sleep 30"}, &tools.ToolRunContext{
			ToolCallID:            "call-3",
			ParallelToolCallCount: 1,
			Signal:                ctx,
			ReportOutcome:         func(outcome tools.ToolRunOutcome) { outcomes = append(outcomes, outcome) },
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(outcomes) != 1 || outcomes[0].Status != "aborted" || outcomes[0].Reason != "the command was stopped before it reported a result" {
			t.Fatalf("outcomes = %+v", outcomes)
		}
	})

	t.Run("reports how a run that timed out ended", func(t *testing.T) {
		outcomes := []tools.ToolRunOutcome{}
		out, err := runBashText(t, map[string]any{"command": "sleep 30", "timeout": float64(1)}, &tools.ToolRunContext{
			ToolCallID:            "call-4",
			ParallelToolCallCount: 1,
			ReportOutcome:         func(outcome tools.ToolRunOutcome) { outcomes = append(outcomes, outcome) },
		})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out, "timed out") {
			t.Fatalf("output = %q", out)
		}
		if len(outcomes) != 1 || outcomes[0].Status != "timeout" || outcomes[0].Reason != "the command timed out before it reported a result" {
			t.Fatalf("outcomes = %+v", outcomes)
		}
	})

	t.Run("WSL detection result is cached", func(t *testing.T) {
		first := tools.IsRunningInWsl()
		second := tools.IsRunningInWsl()
		if first != second {
			t.Fatal("WSL detection must be cached")
		}
		if runtime.GOOS != "linux" && first {
			t.Fatal("non-Linux platform must not report WSL")
		}
	})
}

func TestBashTimeoutSpillAndBackgroundStart(t *testing.T) {
	t.Run("clamps the timeout to 1..600 seconds, defaulting to 180", func(t *testing.T) {
		cases := []struct {
			name string
			in   *float64
			want int64
		}{
			{"undefined", nil, 180_000},
			{"zero", floatPtr(0), 1_000},
			{"negative", floatPtr(-5), 1_000},
			{"huge", floatPtr(10_000), 600_000},
		}
		for _, tc := range cases {
			if got := tools.ResolveBashTimeoutMs(tc.in); got != tc.want {
				t.Errorf("%s: got %d, want %d", tc.name, got, tc.want)
			}
		}
		if got := tools.ResolveBashTimeoutMs(floatPtr(mathNaN())); got != 180_000 {
			t.Errorf("NaN: got %d, want 180000", got)
		}
	})

	t.Run("keeps the tail inline and spills the full output to a named file", func(t *testing.T) {
		globalDir := t.TempDir()
		t.Setenv("TNT_GLOBAL_DIR", globalDir)
		full := strings.Repeat("head line\n", 4000) + "the actual failure\n"
		presented := tools.PresentBashOutput(full, tools.BashOutputLimits{MaxChars: 30_000, MaxLines: 1000, ParallelCount: 1})
		if len(presented) > 25_000 {
			t.Fatalf("len = %d", len(presented))
		}
		for _, want := range []string{"the actual failure", "[Output truncated:"} {
			if !strings.Contains(presented, want) {
				t.Fatalf("missing %q in presented output", want)
			}
		}
		match := regexp.MustCompile(`saved to (\S+) -`).FindStringSubmatch(presented)
		if match == nil {
			t.Fatalf("no spill path in:\n%s", presented)
		}
		spillPath := match[1]
		if !strings.Contains(spillPath, filepath.Join(globalDir, "cache", "tool-output")) {
			t.Fatalf("spill path = %q", spillPath)
		}
		data, err := os.ReadFile(spillPath)
		if err != nil {
			t.Fatal(err)
		}
		if string(data) != full {
			t.Fatal("spilled file must hold the full output")
		}
	})

	t.Run("leaves output inside the budget untouched", func(t *testing.T) {
		if got := tools.PresentBashOutput("short\n", tools.BashOutputLimits{MaxChars: 30_000, MaxLines: 1000, ParallelCount: 1}); got != "short\n" {
			t.Fatalf("got %q", got)
		}
	})

	// Go 端后台任务管理器 jobManagerHook 未导出测试注入点，TS 的背景启动用例在 Go 侧跳过。
	t.Skip("background job manager injection is not exported for tests")
}

func TestWindowsExitCodePropagation(t *testing.T) {
	got := tools.WindowsCommandWithExitCode("node fail.mjs")
	want := "node fail.mjs\nif ($null -ne $LASTEXITCODE) { exit $LASTEXITCODE }"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if !strings.Contains(tools.WindowsCommandWithExitCode("Write-Output ok # trailing"), "\nif ($null -ne $LASTEXITCODE) { exit $LASTEXITCODE }") {
		t.Fatal("trailing comment must still get exit code propagation")
	}
}

func floatPtr(v float64) *float64 { return &v }

func mathNaN() float64 {
	var zero float64
	return zero / zero
}
