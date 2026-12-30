// runTerminalCommand 超时测试：2 分钟超时、后台不设超时、超时杀进程、
// 正常退出清理定时器、SIGTERM 与 SIGKILL 之间退出不再补杀。
// 来源：core/tools/implementations/runTerminalCommand.timeout.vitest.ts
package implementations

import (
	"context"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
)

func withShortTimeouts(t *testing.T, timeoutMs, graceMs int) {
	t.Helper()
	originalTimeout := toolTimeoutMs
	originalGrace := sigkillGracePeriodMs
	toolTimeoutMs = timeoutMs
	sigkillGracePeriodMs = graceMs
	t.Cleanup(func() {
		toolTimeoutMs = originalTimeout
		sigkillGracePeriodMs = originalGrace
	})
}

func terminalExtras(t *testing.T, ide *stubIDE, onPartial func(string, []core.ContextItem)) core.ToolExtras {
	t.Helper()
	ide.workspaceDirs = []string{"file://" + t.TempDir()}
	ide.ideInfo = core.IdeInfo{RemoteName: "local"}
	return core.ToolExtras{
		IDE:             ide,
		OnPartialOutput: onPartial,
		ToolCallID:      "test-tool-call-id",
	}
}

// tsSkipWindows 在 Windows 上跳过依赖 Unix shell 行为的用例并注明原因。
func tsSkipWindows(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("skipped on Windows: uses Unix shell utilities (sleep/trap/echo)")
	}
}

func TestRunTerminalCommandSetsUpTimeoutWhenWaitingForCompletion(t *testing.T) {
	tsSkipWindows(t)
	withShortTimeouts(t, 5000, 5000)
	extras := terminalExtras(t, &stubIDE{}, nil)
	start := time.Now()
	result, err := RunTerminalCommandImpl(context.Background(), map[string]any{
		"command":           "echo test",
		"waitForCompletion": true,
	}, extras)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result) != 1 || result[0].Status != "Command completed" {
		t.Fatalf("result = %+v, want Command completed", result)
	}
	if elapsed := time.Since(start); elapsed > 4*time.Second {
		t.Errorf("completion took too long: %v", elapsed)
	}
}

func TestRunTerminalCommandDoesNotWaitWhenBackgrounding(t *testing.T) {
	withShortTimeouts(t, 100, 100)
	extras := terminalExtras(t, &stubIDE{}, nil)
	start := time.Now()
	result, err := RunTerminalCommandImpl(context.Background(), map[string]any{
		"command":           "sleep 0.2",
		"waitForCompletion": false,
	}, extras)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(result[0].Status, "background") {
		t.Errorf("status = %q, want contain background", result[0].Status)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Errorf("background command blocked for %v", elapsed)
	}
	time.Sleep(400 * time.Millisecond)
}

func TestRunTerminalCommandKillsProcessWhenTimeoutFiresStreaming(t *testing.T) {
	tsSkipWindows(t)
	withShortTimeouts(t, 100, 200)
	partialCalls := make([]string, 0)
	extras := terminalExtras(t, &stubIDE{}, func(_ string, items []core.ContextItem) {
		if len(items) > 0 {
			partialCalls = append(partialCalls, items[0].Status)
		}
	})
	start := time.Now()
	result, err := RunTerminalCommandImpl(context.Background(), map[string]any{
		"command":           "sleep 5",
		"waitForCompletion": true,
	}, extras)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(result[0].Content, "[Timeout: process killed after 2 minutes]") {
		t.Errorf("content = %q, want timeout marker", result[0].Content)
	}
	if elapsed := time.Since(start); elapsed > 4*time.Second {
		t.Errorf("timeout path took %v", elapsed)
	}
	foundTimedOut := false
	for _, status := range partialCalls {
		if status == "Command timed out" {
			foundTimedOut = true
		}
	}
	if !foundTimedOut {
		t.Errorf("expected a partial output update with status Command timed out, got %v", partialCalls)
	}
}

func TestRunTerminalCommandKillsProcessWhenTimeoutFiresNonStreaming(t *testing.T) {
	tsSkipWindows(t)
	withShortTimeouts(t, 100, 200)
	extras := terminalExtras(t, &stubIDE{}, nil)
	result, err := RunTerminalCommandImpl(context.Background(), map[string]any{
		"command":           "sleep 5",
		"waitForCompletion": true,
	}, extras)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(result[0].Content, "[Timeout: process killed after 2 minutes]") {
		t.Errorf("content = %q, want timeout marker", result[0].Content)
	}
	if !strings.Contains(result[0].Status, "Command failed with:") {
		t.Errorf("status = %q, want Command failed with:", result[0].Status)
	}
}

func TestRunTerminalCommandClearsTimeoutOnNormalExit(t *testing.T) {
	tsSkipWindows(t)
	withShortTimeouts(t, 5000, 5000)
	extras := terminalExtras(t, &stubIDE{}, func(string, []core.ContextItem) {})
	start := time.Now()
	result, err := RunTerminalCommandImpl(context.Background(), map[string]any{
		"command":           "echo quick",
		"waitForCompletion": true,
	}, extras)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result[0].Status != "Command completed" {
		t.Errorf("status = %q, want Command completed", result[0].Status)
	}
	if !strings.Contains(result[0].Content, "quick") {
		t.Errorf("content = %q, want quick", result[0].Content)
	}
	if elapsed := time.Since(start); elapsed > 4*time.Second {
		t.Errorf("normal exit took %v", elapsed)
	}
}

func TestRunTerminalCommandClearsSigkillTimeoutWhenExitingBetweenSignals(t *testing.T) {
	tsSkipWindows(t)
	// SIGTERM 后立刻以 143 退出，SIGKILL 宽限期有 3 秒，不应被等到。
	withShortTimeouts(t, 100, 3000)
	extras := terminalExtras(t, &stubIDE{}, nil)
	start := time.Now()
	result, err := RunTerminalCommandImpl(context.Background(), map[string]any{
		"command":           "trap 'exit 143' TERM; sleep 5 & wait",
		"waitForCompletion": true,
	}, extras)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(result[0].Content, "[Timeout: process killed after 2 minutes]") {
		t.Errorf("content = %q, want timeout marker", result[0].Content)
	}
	if !strings.Contains(result[0].Status, "Command failed with exit code 143") {
		t.Errorf("status = %q, want exit code 143", result[0].Status)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Errorf("command lingered until SIGKILL grace period: %v", elapsed)
	}
}
