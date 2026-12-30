// 文件用途：Debug 工具端到端测试（通过 fakeAdapter.mjs 走完整个调试会话）与权限策略测试。
//
// 来源：core/tools/debug.vitest.ts
package tools

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/dap"
)

func debugTestWorkspace(t *testing.T) string {
	t.Helper()
	nodePath, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node 不可用，跳过需要 fakeAdapter.mjs 的 Debug 工具测试")
	}
	fixture, err := filepath.Abs(filepath.Join("..", "dap", "testdata", "fakeAdapter.mjs"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(fixture); err != nil {
		t.Skipf("fakeAdapter.mjs 不可用: %v", err)
	}
	dir := t.TempDir()
	tntDir := filepath.Join(dir, ".tnt")
	if err := os.MkdirAll(tntDir, 0o755); err != nil {
		t.Fatal(err)
	}
	config := map[string]any{
		"adapters": map[string]any{
			"fake": map[string]any{
				"command":   nodePath,
				"args":      []string{fixture},
				"fileTypes": []string{".py"},
			},
		},
	}
	data, err := json.Marshal(config)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tntDir, "dap.json"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "prog.py"), []byte("def main():\n    x = 1\n    y = x + 1\n    return y\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	t.Cleanup(func() {
		dap.ResetDebugSessionsForTests()
	})
	return dir
}

func debugTestRun(t *testing.T, args map[string]any) (string, error) {
	t.Helper()
	result, err := DebugTool.Run(args, &ToolRunContext{ToolCallID: "test", ParallelToolCallCount: 1})
	if err != nil {
		return "", err
	}
	text, _ := result.(string)
	return text, nil
}

func TestDebugToolSurface(t *testing.T) {
	t.Run("walks a whole session through tool calls", func(t *testing.T) {
		debugTestWorkspace(t)
		launched, err := debugTestRun(t, map[string]any{"action": "launch", "program": "prog.py", "adapter": "fake"})
		if err != nil || !strings.Contains(launched, "session debug-1: running") {
			t.Fatalf("launch = %q, %v", launched, err)
		}
		placed, err := debugTestRun(t, map[string]any{"action": "set_breakpoints", "file": "prog.py", "lines": []any{3}})
		if err != nil || !strings.Contains(placed, "line 3: verified") {
			t.Fatalf("set_breakpoints = %q, %v", placed, err)
		}
		hit, err := debugTestRun(t, map[string]any{"action": "continue"})
		if err != nil || !strings.Contains(hit, "Resumed: stopped (breakpoint)") || !strings.Contains(hit, "prog.py:3") {
			t.Fatalf("continue = %q, %v", hit, err)
		}
		stack, err := debugTestRun(t, map[string]any{"action": "stack_trace"})
		if err != nil || !strings.Contains(stack, "main @") || !strings.Contains(stack, "prog.py:3:3") {
			t.Fatalf("stack_trace = %q, %v", stack, err)
		}
		scopes, err := debugTestRun(t, map[string]any{"action": "scopes"})
		if err != nil || !strings.Contains(scopes, "Locals: ref=2000") {
			t.Fatalf("scopes = %q, %v", scopes, err)
		}
		variables, err := debugTestRun(t, map[string]any{"action": "variables", "variable_ref": 2000})
		if err != nil || !strings.Contains(variables, "x = 42 (int)") || !strings.Contains(variables, "items = list (list) [ref=2001]") {
			t.Fatalf("variables = %q, %v", variables, err)
		}
		evaluated, err := debugTestRun(t, map[string]any{"action": "evaluate", "expression": "x"})
		if err != nil || evaluated != "Result: 42 (str)" {
			t.Fatalf("evaluate = %q, %v", evaluated, err)
		}
		stepped, err := debugTestRun(t, map[string]any{"action": "step_over"})
		if err != nil || !strings.Contains(stepped, "Step over: stopped (step)") || !strings.Contains(stepped, "prog.py:4") {
			t.Fatalf("step_over = %q, %v", stepped, err)
		}
		finished, err := debugTestRun(t, map[string]any{"action": "continue"})
		if err != nil || !strings.Contains(finished, "program exited with code 0") {
			t.Fatalf("continue finish = %q, %v", finished, err)
		}
		disconnected, err := debugTestRun(t, map[string]any{"action": "disconnect"})
		if err != nil || !strings.Contains(disconnected, "Debug session terminated.") {
			t.Fatalf("disconnect = %q, %v", disconnected, err)
		}
		sessions, err := debugTestRun(t, map[string]any{"action": "sessions"})
		if err != nil || sessions != "No debug session." {
			t.Fatalf("sessions = %q, %v", sessions, err)
		}
	})

	t.Run("rejects paths outside the workspace and missing required fields", func(t *testing.T) {
		debugTestWorkspace(t)
		_, err := debugTestRun(t, map[string]any{"action": "launch", "program": "/etc/passwd", "adapter": "fake"})
		if err == nil || !strings.Contains(err.Error(), "must be inside the workspace") {
			t.Fatalf("err = %v", err)
		}
		_, err = debugTestRun(t, map[string]any{"action": "variables"})
		if err == nil || !strings.Contains(err.Error(), "requires variable_ref") {
			t.Fatalf("err = %v", err)
		}
		_, err = debugTestRun(t, map[string]any{"action": "evaluate"})
		if err == nil || !strings.Contains(err.Error(), "requires expression") {
			t.Fatalf("err = %v", err)
		}
		_, err = debugTestRun(t, map[string]any{"action": "stack_trace"})
		if err == nil || !strings.Contains(err.Error(), "No active debug session") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("reports a failed evaluation as an error, not a result", func(t *testing.T) {
		debugTestWorkspace(t)
		if _, err := debugTestRun(t, map[string]any{"action": "launch", "program": "prog.py", "adapter": "fake"}); err != nil {
			t.Fatalf("launch: %v", err)
		}
		if _, err := debugTestRun(t, map[string]any{"action": "set_breakpoints", "file": "prog.py", "lines": []any{3}}); err != nil {
			t.Fatalf("breakpoints: %v", err)
		}
		if _, err := debugTestRun(t, map[string]any{"action": "continue"}); err != nil {
			t.Fatalf("continue: %v", err)
		}
		_, err := debugTestRun(t, map[string]any{"action": "evaluate", "expression": "boom"})
		if err == nil || !strings.Contains(err.Error(), "NameError") {
			t.Fatalf("err = %v", err)
		}
		if _, err := debugTestRun(t, map[string]any{"action": "disconnect"}); err != nil {
			t.Fatalf("disconnect: %v", err)
		}
	})
}

func TestDebugToolPermissions(t *testing.T) {
	policy := DebugToolPolicy
	t.Run("always asks before launching, attaching or evaluating", func(t *testing.T) {
		for _, action := range []string{"launch", "attach", "evaluate"} {
			if got := policy("allowedWithoutPermission", map[string]any{"action": action}); got != "allowedWithPermission" {
				t.Fatalf("%s policy = %v", action, got)
			}
		}
	})
	t.Run("leaves inspection and breakpoint actions on the configured policy", func(t *testing.T) {
		for _, action := range []string{"stack_trace", "variables", "set_breakpoints"} {
			if got := policy("allowedWithoutPermission", map[string]any{"action": action}); got != "allowedWithoutPermission" {
				t.Fatalf("%s policy = %v", action, got)
			}
		}
	})
	t.Run("never upgrades a disabled tool", func(t *testing.T) {
		if got := policy("disabled", map[string]any{"action": "launch"}); got != "disabled" {
			t.Fatalf("policy = %v", got)
		}
	})
	t.Run("is not a read-only tool, so plan mode refuses it", func(t *testing.T) {
		if DebugTool.Readonly {
			t.Fatalf("DebugTool.Readonly = true")
		}
	})
}
