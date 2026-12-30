// 会话批准测试：同文件/同命令行复用批准，不同参数继续询问，hook 仍可否决。
//
// 来源：extensions/cli/src/stream/streamChatResponse.sessionApproval.test.ts
package stream_test

import (
	"context"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/engine"
	"github.com/linanwanttodo/TNT/internal/core/permissions"
	stream "github.com/linanwanttodo/TNT/internal/core/stream"
	"github.com/linanwanttodo/TNT/internal/core/tools"
)

func TestSessionApprovalAsksWhenNothingApprovedYet(t *testing.T) {
	permissions.ClearSessionApprovals("")
	t.Cleanup(func() { permissions.ClearSessionApprovals("") })

	prompts := 0
	result := runApprovalWithPrompt(t, "Write", map[string]any{"filepath": "src/a.ts", "content": "x"}, func() {
		prompts++
	})
	if !result.Approved || prompts != 1 {
		t.Fatalf("result = %#v, prompts = %d", result, prompts)
	}
}

func TestSessionApprovalDoesNotAskAgainForApprovedFile(t *testing.T) {
	permissions.ClearSessionApprovals("")
	t.Cleanup(func() { permissions.ClearSessionApprovals("") })
	key := permissions.CLIRememberSessionApproval("Write", map[string]any{"filepath": "src/a.ts", "content": "x"})
	if !strings.Contains(key, "Write(") {
		t.Fatalf("key = %q", key)
	}
	prompts := 0
	result := stream.CheckToolPermissionApproval(context.Background(), askAllPermissions(), writeTestCall("src/a.ts"), &stream.StreamCallbacks{
		OnToolPermissionRequest: func(string, any, string, []core.PermissionPreview, *stream.ToolPermissionRequestDetails) { prompts++ },
	}, false, nil)
	if !result.Approved {
		t.Fatalf("result = %#v", result)
	}
	if prompts != 0 {
		t.Fatalf("prompts = %d, want 0", prompts)
	}
}

func TestSessionApprovalStillAsksForNextFile(t *testing.T) {
	permissions.ClearSessionApprovals("")
	t.Cleanup(func() { permissions.ClearSessionApprovals("") })
	permissions.CLIRememberSessionApproval("Write", map[string]any{"filepath": "src/a.ts", "content": "x"})
	prompts := 0
	runApprovalWithPrompt(t, "Write", map[string]any{"filepath": "src/b.ts", "content": "x"}, func() { prompts++ })
	if prompts != 1 {
		t.Fatalf("prompts = %d, want 1", prompts)
	}
}

func TestSessionApprovalHoldsShellApprovalOnlyForApprovedLine(t *testing.T) {
	permissions.ClearSessionApprovals("")
	t.Cleanup(func() { permissions.ClearSessionApprovals("") })
	permissions.CLIRememberSessionApproval("Bash", map[string]any{"command": "npm run build"})

	prompts := 0
	callbacks := &stream.StreamCallbacks{
		OnToolPermissionRequest: func(string, any, string, []core.PermissionPreview, *stream.ToolPermissionRequestDetails) { prompts++ },
	}
	result := stream.CheckToolPermissionApproval(context.Background(), askAllPermissions(), makeCall("Bash", map[string]any{"command": "npm run build"}), callbacks, false, nil)
	if !result.Approved || prompts != 0 {
		t.Fatalf("result = %#v, prompts = %d", result, prompts)
	}
	runApprovalWithPrompt(t, "Bash", map[string]any{"command": "npm run build && rm -rf dist"}, func() { prompts++ })
	if prompts != 1 {
		t.Fatalf("prompts = %d, want 1", prompts)
	}
}

func TestSessionApprovalNeverHoldsMCPApproval(t *testing.T) {
	permissions.ClearSessionApprovals("")
	t.Cleanup(func() { permissions.ClearSessionApprovals("") })
	key := permissions.CLIRememberSessionApproval("mcp__github__create_issue", map[string]any{"title": "x"})
	if key != "" {
		t.Fatalf("key = %q, want empty", key)
	}
	prompts := 0
	runApprovalWithPrompt(t, "mcp__github__create_issue", map[string]any{"title": "x"}, func() { prompts++ })
	if prompts != 1 {
		t.Fatalf("prompts = %d, want 1", prompts)
	}
}

func TestSessionApprovalLetsSecurityHookVeto(t *testing.T) {
	permissions.ClearSessionApprovals("")
	t.Cleanup(func() { permissions.ClearSessionApprovals("") })
	permissions.CLIRememberSessionApproval("Write", map[string]any{"filepath": "src/a.ts", "content": "x"})
	prev := stream.FirePermissionRequestHook
	stream.FirePermissionRequestHook = func(context.Context, string, map[string]any) engine.HookEventResult {
		return engine.HookEventResult{Blocked: true}
	}
	t.Cleanup(func() { stream.FirePermissionRequestHook = prev })

	result := stream.CheckToolPermissionApproval(context.Background(), askAllPermissions(), writeTestCall("src/a.ts"), &stream.StreamCallbacks{
		OnToolPermissionRequest: func(string, any, string, []core.PermissionPreview, *stream.ToolPermissionRequestDetails) {},
	}, false, nil)
	if result.Approved || result.DenialReason != "policy" {
		t.Fatalf("result = %#v", result)
	}
}

func makeCall(name string, args map[string]any) tools.PreprocessedToolCall {
	return tools.PreprocessedToolCall{
		ToolCall: tools.ToolCall{
			ID:           "call_1",
			Name:         name,
			Arguments:    args,
			ArgumentsStr: `{}`,
		},
		Tool: tools.Tool{Name: name},
	}
}

func writeTestCall(filepath string) tools.PreprocessedToolCall {
	return makeCall("Write", map[string]any{"filepath": filepath, "content": "x"})
}

func runApprovalWithPrompt(t *testing.T, name string, args map[string]any, onPrompt func()) stream.PermissionApprovalResult {
	t.Helper()
	manager := permissions.NewToolPermissionManager(permissions.ToolPermissionManagerOptions{})
	callbacks := &stream.StreamCallbacks{
		OnToolPermissionRequest: func(_ string, _ any, requestID string, _ []core.PermissionPreview, _ *stream.ToolPermissionRequestDetails) {
			onPrompt()
			manager.ApproveRequest(requestID, false)
		},
	}
	services := &engine.EngineServices{
		PermissionManager: manager,
		ToolPermissions:   &testToolPermissions{state: engine.ToolPermissionsState{CurrentMode: permissions.PermissionModeDefault}},
	}
	ctx := engine.WithEngineServices(context.Background(), services)
	return stream.CheckToolPermissionApproval(ctx, askAllPermissions(), makeCall(name, args), callbacks, false, nil)
}
