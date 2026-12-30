// runTerminalCommand 实现与定义测试：真实子进程输出、流式输出、后台运行、
// 远程环境、工作区/回退解析与路径安全策略。
// 来源：core/tools/implementations/runTerminalCommand.vitest.ts
package implementations_test

import (
	"context"
	"fmt"
	"os"
	"runtime"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/tools/definitions"
	"github.com/linanwanttodo/TNT/internal/core/tools/implementations"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

type terminalStubIDE struct {
	core.IDE
	ideInfo       core.IdeInfo
	workspaceDirs []string
	runCommands   []string
}

func (s *terminalStubIDE) GetIdeInfo(context.Context) (core.IdeInfo, error) {
	return s.ideInfo, nil
}

func (s *terminalStubIDE) GetWorkspaceDirs(context.Context) ([]string, error) {
	return s.workspaceDirs, nil
}

func (s *terminalStubIDE) RunCommand(_ context.Context, command string, _ *core.TerminalOptions) error {
	s.runCommands = append(s.runCommands, command)
	return nil
}

func newTerminalExtras(ide *terminalStubIDE, onPartial func(string, []core.ContextItem)) core.ToolExtras {
	if ide.ideInfo.RemoteName == "" {
		ide.ideInfo.RemoteName = "local"
	}
	return core.ToolExtras{
		IDE:             ide,
		OnPartialOutput: onPartial,
		ToolCallID:      "test-tool-call",
	}
}

func skipTerminalShellTestOnWindows(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("skipped on Windows: posix shell command syntax")
	}
}

func TestRunTerminalCommandImplExecutesSynchronouslyAndCapturesOutput(t *testing.T) {
	skipTerminalShellTestOnWindows(t)
	ide := &terminalStubIDE{workspaceDirs: []string{"file://" + t.TempDir()}}
	extras := newTerminalExtras(ide, nil)
	result, err := implementations.RunTerminalCommandImpl(context.Background(), map[string]any{
		"command":           "echo real test output",
		"waitForCompletion": true,
	}, extras)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result) != 1 {
		t.Fatalf("result length = %d, want 1", len(result))
	}
	if result[0].Name != "Terminal" || result[0].Description != "Terminal command output" {
		t.Errorf("item = %+v", result[0])
	}
	if !strings.Contains(result[0].Content, "real test output") {
		t.Errorf("content = %q, want real test output", result[0].Content)
	}
	if result[0].Status != "Command completed" {
		t.Errorf("status = %q, want Command completed", result[0].Status)
	}
}

func TestRunTerminalCommandImplStreamsOutputWhenOnPartialOutputProvided(t *testing.T) {
	skipTerminalShellTestOnWindows(t)
	ide := &terminalStubIDE{workspaceDirs: []string{"file://" + t.TempDir()}}
	partialStatuses := make([]string, 0)
	extras := newTerminalExtras(ide, func(_ string, items []core.ContextItem) {
		if len(items) > 0 {
			partialStatuses = append(partialStatuses, items[0].Status)
		}
	})
	command := `echo first output; sleep 0.05; echo second output; echo error output 1>&2`
	result, err := implementations.RunTerminalCommandImpl(context.Background(), map[string]any{
		"command":           command,
		"waitForCompletion": true,
	}, extras)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(partialStatuses) == 0 {
		t.Fatal("onPartialOutput was not called")
	}
	if len(partialStatuses) > 0 && partialStatuses[0] != "" {
		t.Errorf("first partial status = %q, want empty for foreground streaming", partialStatuses[0])
	}
	for _, want := range []string{"first output", "second output", "error output"} {
		if !strings.Contains(result[0].Content, want) {
			t.Errorf("content missing %q: %q", want, result[0].Content)
		}
	}
	if result[0].Status != "Command completed" {
		t.Errorf("status = %q, want Command completed", result[0].Status)
	}
}

func TestRunTerminalCommandImplRunsBackgroundCommand(t *testing.T) {
	skipTerminalShellTestOnWindows(t)
	ide := &terminalStubIDE{workspaceDirs: []string{"file://" + t.TempDir()}}
	partialStatuses := make([]string, 0)
	extras := newTerminalExtras(ide, func(_ string, items []core.ContextItem) {
		if len(items) > 0 {
			partialStatuses = append(partialStatuses, items[0].Status)
		}
	})
	result, err := implementations.RunTerminalCommandImpl(context.Background(), map[string]any{
		"command":           "echo starting background; sleep 0.1",
		"waitForCompletion": false,
	}, extras)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	combined := result[0].Content + result[0].Status
	if !strings.Contains(combined, "running in the background") {
		t.Errorf("result = %+v, want running in the background", result[0])
	}
	if result[0].Status != "Command is running in the background..." {
		t.Errorf("status = %q", result[0].Status)
	}
	if len(partialStatuses) == 0 || partialStatuses[0] != "Command is running in the background..." {
		t.Errorf("initial partial statuses = %v", partialStatuses)
	}
}

func TestRunTerminalCommandImplHandlesRemoteEnvironments(t *testing.T) {
	ide := &terminalStubIDE{ideInfo: core.IdeInfo{RemoteName: "ssh"}}
	extras := newTerminalExtras(ide, nil)
	result, err := implementations.RunTerminalCommandImpl(context.Background(), map[string]any{
		"command":           "echo 'test'",
		"waitForCompletion": true,
	}, extras)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(ide.runCommands) != 1 || ide.runCommands[0] != "echo 'test'" {
		t.Errorf("runCommands = %v, want [echo 'test']", ide.runCommands)
	}
	if !strings.Contains(result[0].Content, "Command executed in remote terminal") {
		t.Errorf("content = %q", result[0].Content)
	}
	if result[0].Status != "Command executed" {
		t.Errorf("status = %q, want Command executed", result[0].Status)
	}
}

func TestRunTerminalCommandImplHandlesInvalidCommand(t *testing.T) {
	skipTerminalShellTestOnWindows(t)
	ide := &terminalStubIDE{workspaceDirs: []string{"file://" + t.TempDir()}}
	extras := newTerminalExtras(ide, nil)
	result, err := implementations.RunTerminalCommandImpl(context.Background(), map[string]any{
		"command":           "non-existent-command-xyz",
		"waitForCompletion": true,
	}, extras)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result[0].Name != "Terminal" || result[0].Description != "Terminal command output" {
		t.Errorf("item = %+v", result[0])
	}
	content := result[0].Content
	if !strings.Contains(content, "Command failed") &&
		!strings.Contains(content, "not found") &&
		!strings.Contains(strings.ToLower(content), "error") {
		t.Errorf("content = %q, want error information", content)
	}
	if !strings.Contains(result[0].Status, "Command failed with:") {
		t.Errorf("status = %q, want Command failed with:", result[0].Status)
	}
}

func TestRunTerminalCommandImplHandlesStderrAndExitCode(t *testing.T) {
	skipTerminalShellTestOnWindows(t)
	ide := &terminalStubIDE{workspaceDirs: []string{"file://" + t.TempDir()}}
	extras := newTerminalExtras(ide, nil)
	result, err := implementations.RunTerminalCommandImpl(context.Background(), map[string]any{
		"command":           "echo 'This is an error message' 1>&2; exit 1",
		"waitForCompletion": true,
	}, extras)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result) != 1 || result[0].Name != "Terminal" {
		t.Errorf("result = %+v", result)
	}
	if !strings.Contains(result[0].Content, "This is an error message") {
		t.Errorf("content = %q, want stderr message", result[0].Content)
	}
	if !strings.Contains(result[0].Status, "Command failed") {
		t.Errorf("status = %q, want Command failed", result[0].Status)
	}
}

func TestRunTerminalCommandImplSetsSuccessStatus(t *testing.T) {
	skipTerminalShellTestOnWindows(t)
	ide := &terminalStubIDE{workspaceDirs: []string{"file://" + t.TempDir()}}
	extras := newTerminalExtras(ide, nil)
	result, err := implementations.RunTerminalCommandImpl(context.Background(), map[string]any{
		"command":           "echo success test",
		"waitForCompletion": true,
	}, extras)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(result[0].Content, "success test") {
		t.Errorf("content = %q, want success test", result[0].Content)
	}
	if result[0].Status != "Command completed" {
		t.Errorf("status = %q, want Command completed", result[0].Status)
	}
}

func TestRunTerminalCommandImplBackgroundNonStreamingStatus(t *testing.T) {
	skipTerminalShellTestOnWindows(t)
	ide := &terminalStubIDE{workspaceDirs: []string{"file://" + t.TempDir()}}
	extras := newTerminalExtras(ide, nil)
	result, err := implementations.RunTerminalCommandImpl(context.Background(), map[string]any{
		"command":           "echo done",
		"waitForCompletion": false,
	}, extras)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result[0].Content != "Command is running in the background..." {
		t.Errorf("content = %q", result[0].Content)
	}
	if result[0].Status != "Command is running in the background..." {
		t.Errorf("status = %q", result[0].Status)
	}
}

func TestRunTerminalCommandImplHandlesMissingWorkspaceDirectory(t *testing.T) {
	skipTerminalShellTestOnWindows(t)
	ide := &terminalStubIDE{workspaceDirs: []string{}}
	extras := newTerminalExtras(ide, nil)
	result, err := implementations.RunTerminalCommandImpl(context.Background(), map[string]any{
		"command":           "echo no workspace test",
		"waitForCompletion": true,
	}, extras)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(result[0].Content, "no workspace test") {
		t.Errorf("content = %q", result[0].Content)
	}
	if result[0].Status != "Command completed" {
		t.Errorf("status = %q, want Command completed", result[0].Status)
	}
}

func TestRunTerminalCommandImplUsesRemoteForAllRemoteNames(t *testing.T) {
	for _, remoteName := range []string{"some-unsupported-remote", "wsl", "dev-container"} {
		t.Run(remoteName, func(t *testing.T) {
			ide := &terminalStubIDE{ideInfo: core.IdeInfo{RemoteName: remoteName}}
			extras := newTerminalExtras(ide, nil)
			result, err := implementations.RunTerminalCommandImpl(context.Background(), map[string]any{"command": "echo test"}, extras)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(ide.runCommands) != 1 || ide.runCommands[0] != "echo test" {
				t.Errorf("runCommands = %v", ide.runCommands)
			}
			if !strings.Contains(result[0].Content, "Command executed in remote terminal") {
				t.Errorf("content = %q", result[0].Content)
			}
		})
	}
}

func TestRunTerminalCommandImplWorkspaceDirectoryHandling(t *testing.T) {
	skipTerminalShellTestOnWindows(t)
	cases := []struct {
		name string
		dirs []string
	}{
		{"file URI", []string{"file:///home/user/workspace"}},
		{"skips non-file URIs", []string{"vscode-vfs://github/user/repo", "untitled:/Untitled-1", "file:///home/user/workspace", "file:///home/user/other-workspace"}},
		{"only non-file URIs", []string{"vscode-vfs://github/user/repo", "untitled:/Untitled-1"}},
		{"empty", []string{}},
		{"plain remote URIs", []string{"vscode-remote://wsl+Ubuntu/home/user/project", "vscode-remote://ssh-remote+myserver/home/user/project", "vscode-remote://dev-container+abc123/workspace"}},
		{"encoded remote path", []string{"vscode-remote://wsl+Ubuntu/home/user/my%20project%20%28test%29"}},
		{"prefers file over remote", []string{"vscode-remote://wsl+Ubuntu/home/user/remote-project", "file:///home/user/local-project"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ide := &terminalStubIDE{workspaceDirs: tc.dirs}
			extras := newTerminalExtras(ide, nil)
			if _, err := implementations.RunTerminalCommandImpl(context.Background(), map[string]any{
				"command":           "echo test",
				"waitForCompletion": false,
			}, extras); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestRunTerminalCommandImplFileURLConversion(t *testing.T) {
	// 本地 file:// URI 直接转为路径。
	ide := &terminalStubIDE{workspaceDirs: []string{"file:///home/user/workspace"}}
	extras := newTerminalExtras(ide, nil)
	if _, err := implementations.RunTerminalCommandImpl(context.Background(), map[string]any{
		"command":           "echo test",
		"waitForCompletion": false,
	}, extras); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// TS 的 fileURLToPath 在非 file URI 上会抛错，因此这里特别区分 file URI。
	if runtime.GOOS != "windows" {
		if got := util.LocalPathOrUriToPath("file:///home/user/workspace"); got != "/home/user/workspace" {
			t.Errorf("LocalPathOrUriToPath = %q, want /home/user/workspace", got)
		}
	}
}

func TestRunTerminalCommandImplFallbackEnvironmentVariables(t *testing.T) {
	skipTerminalShellTestOnWindows(t)
	originalHome := os.Getenv("HOME")
	originalProfile := os.Getenv("USERPROFILE")
	t.Cleanup(func() {
		if originalHome == "" {
			_ = os.Unsetenv("HOME")
		} else {
			_ = os.Setenv("HOME", originalHome)
		}
		if originalProfile == "" {
			_ = os.Unsetenv("USERPROFILE")
		} else {
			_ = os.Setenv("USERPROFILE", originalProfile)
		}
	})

	ide := &terminalStubIDE{workspaceDirs: []string{"vscode-vfs://github/user/repo"}}
	extras := newTerminalExtras(ide, nil)
	_ = os.Setenv("HOME", "/home/testuser")
	if _, err := implementations.RunTerminalCommandImpl(context.Background(), map[string]any{
		"command":           "echo test",
		"waitForCompletion": false,
	}, extras); err != nil {
		t.Fatalf("HOME fallback error: %v", err)
	}

	_ = os.Unsetenv("HOME")
	_ = os.Setenv("USERPROFILE", `C:\Users\TestUser`)
	ide.workspaceDirs = []string{}
	if _, err := implementations.RunTerminalCommandImpl(context.Background(), map[string]any{
		"command":           "echo test",
		"waitForCompletion": false,
	}, extras); err != nil {
		t.Fatalf("USERPROFILE fallback error: %v", err)
	}
}

func TestRunTerminalCommandToolEvaluateToolCallPolicy(t *testing.T) {
	cases := []struct {
		name       string
		basePolicy string
		args       map[string]any
		want       string
	}{
		{"safe echo keeps base", "allowedWithoutPermission", map[string]any{"command": "echo hello world"}, "allowedWithoutPermission"},
		{"disabled wins for ls", "disabled", map[string]any{"command": "ls -la"}, "disabled"},
		{"disabled wins for echo", "disabled", map[string]any{"command": "echo test"}, "disabled"},
		{"non-echo keeps base", "allowedWithoutPermission", map[string]any{"command": "ls -la"}, "allowedWithoutPermission"},
		{"git status respects base", "allowedWithPermission", map[string]any{"command": "git status"}, "allowedWithPermission"},
		{"undefined command", "allowedWithoutPermission", map[string]any{"command": nil}, "allowedWithoutPermission"},
		{"null command", "allowedWithoutPermission", map[string]any{"command": nil}, "allowedWithoutPermission"},
		{"empty command", "allowedWithoutPermission", map[string]any{"command": ""}, "allowedWithoutPermission"},
		{"rm -rf / disabled", "allowedWithoutPermission", map[string]any{"command": "rm -rf /"}, "disabled"},
		{"curl requires permission", "allowedWithoutPermission", map[string]any{"command": "curl http://example.com"}, "allowedWithPermission"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			result := definitions.RunTerminalCommandTool.EvaluateToolCallPolicy(tc.basePolicy, tc.args, map[string]any{})
			if fmt.Sprint(result) != tc.want {
				t.Errorf("policy = %v, want %s", result, tc.want)
			}
		})
	}
}
