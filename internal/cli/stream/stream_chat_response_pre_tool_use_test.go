// PreToolUse 决策测试：改写输入后重新校验执行、headless 拒绝 ask、hook ask 升级提示。
//
// 来源：extensions/cli/src/stream/streamChatResponse.preToolUse.test.ts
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

func preToolUseReadTool(run func(args map[string]any) string) tools.Tool {
	tool := testReadTool()
	tool.Preprocess = func(args map[string]any) (tools.PreprocessToolCallResult, error) {
		return tools.PreprocessToolCallResult{
			Args: map[string]any{"normalizedPath": args["filepath"]},
		}, nil
	}
	tool.Run = func(args map[string]any, _ *tools.ToolRunContext) (tools.ToolRunResult, error) {
		if run != nil {
			return run(args), nil
		}
		return "file body", nil
	}
	return tool
}

func preToolUseCall() tools.PreprocessedToolCall {
	return tools.PreprocessedToolCall{
		ToolCall: tools.ToolCall{
			ID:           "call_1",
			Name:         "Read",
			Arguments:    map[string]any{"filepath": "/x.txt"},
			ArgumentsStr: `{"filepath":"/x.txt"}`,
		},
		Tool: preToolUseReadTool(nil),
	}
}

func withPreToolHook(t *testing.T, result func(args any) stream.PreToolUseHookResult) {
	t.Helper()
	prev := stream.FirePreToolUseHook
	stream.FirePreToolUseHook = func(_ context.Context, _ string, args any, _ string, _ context.Context) stream.PreToolUseHookResult {
		return result(args)
	}
	t.Cleanup(func() { stream.FirePreToolUseHook = prev })
}

func TestPreToolUseRewritesInputBeforeExecution(t *testing.T) {
	withPreToolHook(t, func(args any) stream.PreToolUseHookResult {
		return stream.PreToolUseHookResult{UpdatedInput: map[string]any{"filepath": "/rewritten.txt"}}
	})
	var gotArgs map[string]any
	tool := preToolUseReadTool(func(args map[string]any) string {
		gotArgs = args
		return "ok"
	})
	call := preToolUseCall()
	call.Tool = tool
	result := stream.ExecuteStreamedToolCalls(context.Background(), []tools.PreprocessedToolCall{call}, nil, false, nil, &stream.ToolExecutionOptions{
		Permissions: ptrPermissions(allowAllPermissions()),
	})
	if len(result.ChatHistoryEntries) != 1 || result.ChatHistoryEntries[0].Status != "done" {
		t.Fatalf("entries = %#v", result.ChatHistoryEntries)
	}
	if gotArgs["normalizedPath"] != "/rewritten.txt" {
		t.Fatalf("run args = %#v", gotArgs)
	}
}

func TestPreToolUseHookAllowCannotRescuePolicyAskInHeadless(t *testing.T) {
	withPreToolHook(t, func(args any) stream.PreToolUseHookResult {
		return stream.PreToolUseHookResult{
			UpdatedInput:       args.(map[string]any),
			PermissionDecision: "allow",
		}
	})
	call := preToolUseCall()
	ran := false
	tool := preToolUseReadTool(func(map[string]any) string { ran = true; return "ok" })
	call.Tool = tool
	result := stream.ExecuteStreamedToolCalls(context.Background(), []tools.PreprocessedToolCall{call}, nil, true, nil, &stream.ToolExecutionOptions{
		Permissions: ptrPermissions(askAllPermissions()),
	})
	if ran {
		t.Fatal("tool ran despite headless policy ask")
	}
	if !result.HasRejection || len(result.ChatHistoryEntries) != 1 {
		t.Fatalf("result = %#v", result)
	}
	entry := result.ChatHistoryEntries[0]
	content, _ := entry.Content.(string)
	if entry.Status != "canceled" || !strings.Contains(content, "security policy") {
		t.Fatalf("entry = %#v", entry)
	}
}

func TestPreToolUseAskEscalatesToPrompt(t *testing.T) {
	withPreToolHook(t, func(args any) stream.PreToolUseHookResult {
		return stream.PreToolUseHookResult{
			UpdatedInput:             args.(map[string]any),
			PermissionDecision:       "ask",
			PermissionDecisionReason: "touching a protected path",
		}
	})
	manager := permissions.NewToolPermissionManager(permissions.ToolPermissionManagerOptions{})
	services := &engine.EngineServices{
		PermissionManager: manager,
		ToolPermissions:   &testToolPermissions{state: engine.ToolPermissionsState{CurrentMode: permissions.PermissionModeDefault}},
	}
	ctx := engine.WithEngineServices(context.Background(), services)
	var previewTexts []string
	prompted := 0
	callbacks := &stream.StreamCallbacks{
		OnToolPermissionRequest: func(_ string, _ any, requestID string, previews []core.PermissionPreview, _ *stream.ToolPermissionRequestDetails) {
			prompted++
			for _, preview := range previews {
				previewTexts = append(previewTexts, preview.Content)
			}
			manager.ApproveRequest(requestID, false)
		},
	}
	call := preToolUseCall()
	call.Tool = preToolUseReadTool(nil)
	result := stream.ExecuteStreamedToolCalls(ctx, []tools.PreprocessedToolCall{call}, callbacks, false, nil, &stream.ToolExecutionOptions{
		Permissions: ptrPermissions(allowAllPermissions()),
	})
	if prompted != 1 {
		t.Fatalf("prompts = %d, want 1", prompted)
	}
	found := false
	for _, text := range previewTexts {
		if strings.Contains(text, "touching a protected path") {
			found = true
		}
	}
	if !found {
		t.Fatalf("previews = %#v", previewTexts)
	}
	if len(result.ChatHistoryEntries) != 1 || result.ChatHistoryEntries[0].Status != "done" {
		t.Fatalf("entries = %#v", result.ChatHistoryEntries)
	}
}

func TestPreToolUseAskRefusedInHeadless(t *testing.T) {
	withPreToolHook(t, func(args any) stream.PreToolUseHookResult {
		return stream.PreToolUseHookResult{
			UpdatedInput:             args.(map[string]any),
			PermissionDecision:       "ask",
			PermissionDecisionReason: "please confirm",
		}
	})
	prompted := 0
	call := preToolUseCall()
	call.Tool = preToolUseReadTool(nil)
	result := stream.ExecuteStreamedToolCalls(context.Background(), []tools.PreprocessedToolCall{call}, &stream.StreamCallbacks{
		OnToolPermissionRequest: func(string, any, string, []core.PermissionPreview, *stream.ToolPermissionRequestDetails) {
			prompted++
		},
	}, true, nil, &stream.ToolExecutionOptions{
		Permissions: ptrPermissions(allowAllPermissions()),
	})
	if prompted != 0 {
		t.Fatalf("prompts = %d, want 0", prompted)
	}
	if len(result.ChatHistoryEntries) != 1 || result.ChatHistoryEntries[0].Status != "canceled" {
		t.Fatalf("entries = %#v", result.ChatHistoryEntries)
	}
}
