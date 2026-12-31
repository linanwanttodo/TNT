// 调试会话管理测试（翻译自 core/dap/session.vitest.ts）。
//
// 来源：core/dap/session.vitest.ts
package dap

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

type fakeWorkspace struct {
	dir     string
	program string
}

func makeWorkspace(t *testing.T, adapterArgs ...string) fakeWorkspace {
	t.Helper()
	nodePath, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node 不可用，跳过需要 fakeAdapter.mjs 的 DAP 测试")
	}
	fixture := fakeAdapterFixture(t)
	dir := t.TempDir()
	tntDir := filepath.Join(dir, ".tnt")
	if err := os.MkdirAll(tntDir, 0o755); err != nil {
		t.Fatal(err)
	}
	args := append([]string{fixture}, adapterArgs...)
	config := map[string]any{
		"adapters": map[string]any{
			"fake": map[string]any{
				"command":   nodePath,
				"args":      args,
				"fileTypes": []string{".py"},
				"languages": []string{"python"},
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
	program := filepath.Join(dir, "prog.py")
	if err := os.WriteFile(program, []byte("def main():\n    x = 1\n    y = x + 1\n    return y\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return fakeWorkspace{dir: dir, program: program}
}

func newTestManager(t *testing.T) *DebugSessionManager {
	t.Helper()
	manager := NewDebugSessionManager()
	t.Cleanup(func() {
		_ = manager.DisposeAll(context.Background())
		manager.ResetForTests()
	})
	return manager
}

func TestDebugSessionManagerFullFlow(t *testing.T) {
	ws := makeWorkspace(t)
	manager := newTestManager(t)

	launched, err := manager.Launch(context.Background(), LaunchOptions{
		Program: ws.program, Cwd: ws.dir, Adapter: "fake", TimeoutMs: 5_000,
	})
	if err != nil {
		t.Fatal(err)
	}
	if launched.Status != "running" || launched.Adapter != "fake" {
		t.Fatalf("launched = %#v", launched)
	}

	breakpoints, err := manager.SetBreakpoints("prog.py", []int{3}, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(breakpoints) != 1 || !breakpoints[0].Verified {
		t.Fatalf("breakpoints = %#v", breakpoints)
	}

	hit, err := manager.Continue(context.Background(), &StepRequestOptions{TimeoutMs: 5_000})
	if err != nil {
		t.Fatal(err)
	}
	if hit.State != "stopped" || hit.Summary.StopReason != "breakpoint" || hit.Summary.Location == nil || *hit.Summary.Location.Line != 3 {
		t.Fatalf("hit = %#v", hit)
	}

	frames, err := manager.StackTrace(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) == 0 || frames[0].Name != "main" || frames[0].Line != 3 {
		t.Fatalf("frames = %#v", frames)
	}

	scopes, err := manager.Scopes(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(scopes) != 2 || scopes[0].Name != "Locals" || scopes[1].Name != "Globals" {
		t.Fatalf("scopes = %#v", scopes)
	}
	locals, err := manager.Variables(context.Background(), scopes[0].VariablesReference, 2)
	if err != nil {
		t.Fatal(err)
	}
	foundX := false
	var items *DebugVariableNode
	for i := range locals {
		if locals[i].Name == "x" && locals[i].Value == "42" {
			foundX = true
		}
		if locals[i].Name == "items" {
			items = &locals[i]
		}
	}
	if !foundX {
		t.Fatalf("locals = %#v", locals)
	}
	if items == nil || len(items.Children) != 2 || items.Children[0].Value != `"a"` || items.Children[1].Value != `"b"` {
		t.Fatalf("items = %#v", items)
	}

	evaluation, err := manager.Evaluate(context.Background(), "x", nil)
	if err != nil {
		t.Fatal(err)
	}
	if evaluation.Result != "42" {
		t.Fatalf("evaluation = %#v", evaluation)
	}
	if _, err := manager.Evaluate(context.Background(), "boom", nil); err == nil || !strings.Contains(err.Error(), "NameError") {
		t.Fatalf("boom err = %v", err)
	}

	stepped, err := manager.Step(context.Background(), "step_over", &StepRequestOptions{TimeoutMs: 5_000})
	if err != nil {
		t.Fatal(err)
	}
	if stepped.State != "stopped" || stepped.Summary.Location == nil || *stepped.Summary.Location.Line != 4 {
		t.Fatalf("stepped = %#v", stepped)
	}

	finished, err := manager.Continue(context.Background(), &StepRequestOptions{TimeoutMs: 5_000})
	if err != nil {
		t.Fatal(err)
	}
	if finished.State != "exited" || finished.Summary.ExitCode == nil || *finished.Summary.ExitCode != 0 {
		t.Fatalf("finished = %#v", finished)
	}

	if _, err := manager.Terminate(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(manager.ListSessions()) != 0 {
		t.Fatalf("sessions = %#v", manager.ListSessions())
	}
}

func TestDebugSessionManagerPreLaunchBreakpointsAndStopOnEntry(t *testing.T) {
	ws := makeWorkspace(t)
	manager := newTestManager(t)

	pending, err := manager.SetBreakpoints(filepath.Join(ws.dir, "prog.py"), []int{3}, "")
	if err != nil {
		t.Fatal(err)
	}
	if pending[0].Verified {
		t.Fatalf("pending = %#v", pending)
	}

	started, err := manager.Launch(context.Background(), LaunchOptions{
		Program: ws.program, Cwd: ws.dir, Adapter: "fake", StopOnEntry: true, TimeoutMs: 5_000,
	})
	if err != nil {
		t.Fatal(err)
	}
	if started.Status != "stopped" || started.StopReason != "entry" {
		t.Fatalf("started = %#v", started)
	}
	if len(started.Breakpoints) != 1 || !started.Breakpoints[0].Verified {
		t.Fatalf("breakpoints = %#v", started.Breakpoints)
	}

	hit, err := manager.Continue(context.Background(), &StepRequestOptions{TimeoutMs: 5_000})
	if err != nil {
		t.Fatal(err)
	}
	if hit.State != "stopped" || hit.Summary.Location == nil || *hit.Summary.Location.Line != 3 {
		t.Fatalf("hit = %#v", hit)
	}
}

func TestDebugSessionManagerContinueTimeoutReportsRunning(t *testing.T) {
	ws := makeWorkspace(t)
	manager := newTestManager(t)
	if _, err := manager.Launch(context.Background(), LaunchOptions{
		Program: ws.program, Cwd: ws.dir, Adapter: "fake", Args: []string{"--no-stop"},
	}); err != nil {
		t.Fatal(err)
	}
	outcome, err := manager.Continue(context.Background(), &StepRequestOptions{TimeoutMs: 200})
	if err != nil {
		t.Fatal(err)
	}
	if !outcome.TimedOut || outcome.State != "running" {
		t.Fatalf("outcome = %#v", outcome)
	}
}

func TestDebugSessionManagerCrashedAdapterReportsTerminated(t *testing.T) {
	ws := makeWorkspace(t)
	manager := newTestManager(t)
	if _, err := manager.Launch(context.Background(), LaunchOptions{
		Program: ws.program, Cwd: ws.dir, Adapter: "fake", Args: []string{"--crash"},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.SetBreakpoints("prog.py", []int{3}, ""); err != nil {
		t.Fatal(err)
	}
	outcome, err := manager.Continue(context.Background(), &StepRequestOptions{TimeoutMs: 5_000})
	if err != nil {
		t.Fatal(err)
	}
	if outcome.State != "terminated" {
		t.Fatalf("outcome = %#v", outcome)
	}
	if manager.Current() != nil {
		t.Fatal("current should be nil")
	}
	if _, err := manager.StackTrace(context.Background()); err == nil {
		t.Fatal("stackTrace should reject")
	}
}

func TestDebugSessionManagerPendingBreakpointsStayVisible(t *testing.T) {
	ws := makeWorkspace(t)
	manager := newTestManager(t)
	if _, err := manager.Launch(context.Background(), LaunchOptions{
		Program: ws.program, Cwd: ws.dir, Adapter: "fake", Args: []string{"--pending"},
	}); err != nil {
		t.Fatal(err)
	}
	placed, err := manager.SetBreakpoints("prog.py", []int{3, 999}, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(placed) != 2 || placed[0].Verified || placed[1].Verified {
		t.Fatalf("placed = %#v", placed)
	}
	outcome, err := manager.Continue(context.Background(), &StepRequestOptions{TimeoutMs: 500})
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range outcome.Summary.Breakpoints {
		if entry.Verified {
			t.Fatalf("breakpoint should stay pending: %#v", entry)
		}
	}
}

func TestDebugSessionManagerRefusesSecondSessionAndAttachWithoutTarget(t *testing.T) {
	ws := makeWorkspace(t)
	manager := newTestManager(t)
	if _, err := manager.Launch(context.Background(), LaunchOptions{
		Program: ws.program, Cwd: ws.dir, Adapter: "fake",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.Launch(context.Background(), LaunchOptions{
		Program: ws.program, Cwd: ws.dir, Adapter: "fake",
	}); err == nil || !strings.Contains(err.Error(), "is still active") {
		t.Fatalf("err = %v", err)
	}
	if _, err := manager.Terminate(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.Attach(context.Background(), AttachOptions{Cwd: ws.dir, Adapter: "fake"}); err == nil || !strings.Contains(err.Error(), "requires pid or port") {
		t.Fatalf("attach err = %v", err)
	}
}

func TestDebugSessionManagerNamesMissingAdapter(t *testing.T) {
	ws := makeWorkspace(t)
	manager := newTestManager(t)
	program := filepath.Join(ws.dir, "notes.txt")
	if err := os.WriteFile(program, []byte("plain text\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := manager.Launch(context.Background(), LaunchOptions{
		Program: program, Cwd: ws.dir, Adapter: "nope",
	})
	if err == nil || !strings.Contains(err.Error(), "No debug adapter is configured") {
		t.Fatalf("err = %v", err)
	}
}
