// Shell 模式测试：! 开头进入 Bash 工具调用、错误路径、普通消息与空命令直通、
// PreToolUse hook 拦截、权限策略拒绝、前导空白。
//
// 来源：extensions/cli/src/ui/hooks/useChat.shellMode.test.ts
package hooks

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/cli/services"
	clistream "github.com/linanwanttodo/TNT/internal/cli/stream"
	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/hooks"
	"github.com/linanwanttodo/TNT/internal/core/permissions"
	coreSession "github.com/linanwanttodo/TNT/internal/core/session"
	"github.com/linanwanttodo/TNT/internal/core/stream"
)

func resetShellTestHistory(t *testing.T) {
	t.Helper()
	session := coreSession.CreateSession([]core.ChatHistoryItem{}, "", coreSession.CreateSessionOptions{})
	services.Services.ChatHistory.Initialize(&session, false)
	clistream.MessageQueueInstance.ClearMessages()
}

type shellRunCall struct {
	args       map[string]any
	toolCallID string
}

func stubShellEnvironment(t *testing.T) (*[]shellRunCall, *[]hooks.HookEventResult) {
	t.Helper()
	originalRun := runTerminalCommandForShell
	originalPre := firePreToolUseForShell
	originalPerms := shellToolPermissions
	t.Cleanup(func() {
		runTerminalCommandForShell = originalRun
		firePreToolUseForShell = originalPre
		shellToolPermissions = originalPerms
	})
	calls := []shellRunCall{}
	var mu sync.Mutex
	preResults := []hooks.HookEventResult{{}}
	runTerminalCommandForShell = func(_ context.Context, args map[string]any, toolCallID string) (string, error) {
		mu.Lock()
		calls = append(calls, shellRunCall{args: args, toolCallID: toolCallID})
		mu.Unlock()
		return "total 5\ndrwxr-xr-x 2 user user 4096 Jan 1 12:00 .", nil
	}
	firePreToolUseForShell = func(_ context.Context, _ string, _ any, _ string) hooks.HookEventResult {
		mu.Lock()
		defer mu.Unlock()
		if len(preResults) == 0 {
			return hooks.HookEventResult{}
		}
		return preResults[0]
	}
	shellToolPermissions = func(_ context.Context) (stream.ToolPermissions, bool) {
		return stream.ToolPermissions{Policies: []permissions.ToolPermissionPolicy{
			{Tool: "Bash", Permission: permissions.PermissionAllow},
		}}, false
	}
	return &calls, &preResults
}

func waitForToolStatus(t *testing.T, toolCallID string, status string) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		for _, item := range services.Services.ChatHistory.GetHistory() {
			for _, state := range item.ToolCallStates {
				if state.ToolCallID == toolCallID && state.Status == status {
					return
				}
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for tool %s status %s", toolCallID, status)
}

func historyToolStates() []core.ToolCallState {
	states := []core.ToolCallState{}
	for _, item := range services.Services.ChatHistory.GetHistory() {
		states = append(states, item.ToolCallStates...)
	}
	return states
}

func TestShellModeDetectsBashMode(t *testing.T) {
	resetShellTestHistory(t)
	calls, _ := stubShellEnvironment(t)

	result := HandleBashModeProcessing("!ls -la", nil)
	if result != nil {
		t.Fatalf("expected processed (nil), got %q", *result)
	}
	states := historyToolStates()
	if len(states) == 0 {
		t.Fatalf("expected assistant tool call message")
	}
	waitForToolStatus(t, states[0].ToolCallID, "done")
	if len(*calls) != 1 {
		t.Fatalf("expected one run, got %d", len(*calls))
	}
	if (*calls)[0].args["command"] != "ls -la" {
		t.Fatalf("unexpected command: %+v", (*calls)[0].args)
	}
}

func TestShellModeHandlesBashCommandErrors(t *testing.T) {
	resetShellTestHistory(t)
	stubShellEnvironment(t)
	runTerminalCommandForShell = func(_ context.Context, _ map[string]any, _ string) (string, error) {
		return "", errors.New("Command not found")
	}

	result := HandleBashModeProcessing("!invalidcommand", nil)
	if result != nil {
		t.Fatalf("expected processed, got %q", *result)
	}
	states := historyToolStates()
	if len(states) == 0 {
		t.Fatalf("expected tool call")
	}
	waitForToolStatus(t, states[0].ToolCallID, "errored")
	history := services.Services.ChatHistory.GetHistory()
	found := false
	for _, item := range history {
		for _, state := range item.ToolCallStates {
			for _, output := range state.Output {
				if output.Content == "Bash command failed: Command not found" {
					found = true
				}
			}
		}
	}
	if !found {
		t.Fatalf("expected error output in history: %+v", history)
	}
}

func TestShellModeIgnoresRegularMessages(t *testing.T) {
	resetShellTestHistory(t)
	calls, _ := stubShellEnvironment(t)

	result := HandleBashModeProcessing("Hello! How are you?", nil)
	if result == nil || *result != "Hello! How are you?" {
		t.Fatalf("expected pass-through, got %v", result)
	}
	if len(*calls) != 0 {
		t.Fatalf("expected no run")
	}
}

func TestShellModeIgnoresEmptyCommand(t *testing.T) {
	resetShellTestHistory(t)
	calls, _ := stubShellEnvironment(t)

	result := HandleBashModeProcessing("!", nil)
	if result == nil || *result != "!" {
		t.Fatalf("expected pass-through, got %v", result)
	}
	if len(*calls) != 0 {
		t.Fatalf("expected no run")
	}
}

func TestShellModeBlocksCommandRefusedByPreToolUseHook(t *testing.T) {
	resetShellTestHistory(t)
	calls, preResults := stubShellEnvironment(t)
	*preResults = []hooks.HookEventResult{{Blocked: true, BlockReason: "blocked by hook"}}

	result := HandleBashModeProcessing("!rm -rf x", nil)
	if result != nil {
		t.Fatalf("expected processed, got %q", *result)
	}
	if len(*calls) != 0 {
		t.Fatalf("expected no run")
	}
	states := historyToolStates()
	if len(states) == 0 {
		t.Fatalf("expected tool call")
	}
	waitForToolStatus(t, states[0].ToolCallID, "canceled")
	history := services.Services.ChatHistory.GetHistory()
	found := false
	for _, item := range history {
		for _, state := range item.ToolCallStates {
			for _, output := range state.Output {
				if output.Content == "blocked by hook" {
					found = true
				}
			}
		}
	}
	if !found {
		t.Fatalf("expected block reason output")
	}
}

func TestShellModeRefusesCommandExcludedByPolicy(t *testing.T) {
	resetShellTestHistory(t)
	calls, _ := stubShellEnvironment(t)
	shellToolPermissions = func(_ context.Context) (stream.ToolPermissions, bool) {
		return stream.ToolPermissions{Policies: []permissions.ToolPermissionPolicy{
			{Tool: "Bash", Permission: permissions.PermissionExclude},
		}}, false
	}

	result := HandleBashModeProcessing("!ls -la", nil)
	if result != nil {
		t.Fatalf("expected processed, got %q", *result)
	}
	if len(*calls) != 0 {
		t.Fatalf("expected no run")
	}
	states := historyToolStates()
	if len(states) == 0 {
		t.Fatalf("expected tool call")
	}
	waitForToolStatus(t, states[0].ToolCallID, "canceled")
	history := services.Services.ChatHistory.GetHistory()
	found := false
	for _, item := range history {
		for _, state := range item.ToolCallStates {
			for _, output := range state.Output {
				if strings.Contains(strings.ToLower(output.Content), "blocked by security policy") {
					found = true
				}
			}
		}
	}
	if !found {
		t.Fatalf("expected policy denial message, got %+v", history)
	}
}

func TestShellModeHandlesLeadingWhitespace(t *testing.T) {
	resetShellTestHistory(t)
	calls, _ := stubShellEnvironment(t)

	result := HandleBashModeProcessing("   !echo hello", nil)
	if result != nil {
		t.Fatalf("expected processed, got %q", *result)
	}
	states := historyToolStates()
	if len(states) == 0 {
		t.Fatalf("expected tool call")
	}
	waitForToolStatus(t, states[0].ToolCallID, "done")
	if len(*calls) != 1 || (*calls)[0].args["command"] != "echo hello" {
		t.Fatalf("unexpected calls: %+v", *calls)
	}
}
