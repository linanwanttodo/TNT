// hook additionalContext 测试：Pre/PostToolUse 提示随工具结果回到模型。
//
// 来源：extensions/cli/src/stream/streamChatResponse.hookContext.test.ts
package stream_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/permissions"
	stream "github.com/linanwanttodo/TNT/internal/core/stream"
	"github.com/linanwanttodo/TNT/internal/core/tools"
)

func allowAllPermissions() permissions.ToolPermissions {
	return permissions.ToolPermissions{Policies: []permissions.ToolPermissionPolicy{
		{Tool: "*", Permission: permissions.PermissionAllow},
	}}
}

func hookContextCall() tools.PreprocessedToolCall {
	return tools.PreprocessedToolCall{
		ToolCall: tools.ToolCall{
			ID:           "call_1",
			Name:         "Read",
			Arguments:    map[string]any{"filepath": "/x.txt"},
			ArgumentsStr: `{"filepath":"/x.txt"}`,
		},
		Tool: tools.Tool{Name: "Read"},
	}
}

func hookContextTool(runErr error) tools.Tool {
	return tools.Tool{
		Name: "Read",
		Run: func(map[string]any, *tools.ToolRunContext) (tools.ToolRunResult, error) {
			if runErr != nil {
				return nil, runErr
			}
			return "file body", nil
		},
	}
}

func TestHookAdditionalContextCarriesBothHooksIntoResult(t *testing.T) {
	prevPre := stream.FirePreToolUseHook
	prevPost := stream.FirePostToolUseHook
	prevFail := stream.FirePostToolUseFailureHook
	t.Cleanup(func() {
		stream.FirePreToolUseHook = prevPre
		stream.FirePostToolUseHook = prevPost
		stream.FirePostToolUseFailureHook = prevFail
	})
	stream.FirePreToolUseHook = func(_ context.Context, _ string, args any, _ string, _ context.Context) stream.PreToolUseHookResult {
		return stream.PreToolUseHookResult{UpdatedInput: args.(map[string]any), AdditionalContext: "prefer the vendored copy"}
	}
	stream.FirePostToolUseHook = func(context.Context, string, any, string, string, context.Context) stream.PostToolUseHookResult {
		return stream.PostToolUseHookResult{AdditionalContext: "2 diagnostics after this edit"}
	}
	stream.FirePostToolUseFailureHook = func(context.Context, string, any, string, string, bool) stream.PostToolUseFailureHookResult {
		return stream.PostToolUseFailureHookResult{}
	}

	call := hookContextCall()
	call.Tool = hookContextTool(nil)
	result := stream.ExecuteStreamedToolCalls(context.Background(), []tools.PreprocessedToolCall{call}, nil, true, nil, &stream.ToolExecutionOptions{
		Permissions: ptrPermissions(allowAllPermissions()),
	})
	if len(result.ChatHistoryEntries) != 1 {
		t.Fatalf("entries = %#v", result.ChatHistoryEntries)
	}
	content, _ := result.ChatHistoryEntries[0].Content.(string)
	for _, want := range []string{
		"file body",
		"<system-reminder>PreToolUse:Read hook additional context: prefer the vendored copy</system-reminder>",
		"<system-reminder>PostToolUse:Read hook additional context: 2 diagnostics after this edit</system-reminder>",
	} {
		if !strings.Contains(content, want) {
			t.Fatalf("content = %q, missing %q", content, want)
		}
	}
}

func TestHookAdditionalContextCarriesIntoErroredResult(t *testing.T) {
	prevPre := stream.FirePreToolUseHook
	prevFail := stream.FirePostToolUseFailureHook
	t.Cleanup(func() {
		stream.FirePreToolUseHook = prevPre
		stream.FirePostToolUseFailureHook = prevFail
	})
	stream.FirePreToolUseHook = func(_ context.Context, _ string, args any, _ string, _ context.Context) stream.PreToolUseHookResult {
		return stream.PreToolUseHookResult{UpdatedInput: args.(map[string]any)}
	}
	stream.FirePostToolUseFailureHook = func(context.Context, string, any, string, string, bool) stream.PostToolUseFailureHookResult {
		return stream.PostToolUseFailureHookResult{AdditionalContext: "retry after the volume is expanded"}
	}

	call := hookContextCall()
	call.Tool = hookContextTool(errors.New("disk full"))
	result := stream.ExecuteStreamedToolCalls(context.Background(), []tools.PreprocessedToolCall{call}, nil, true, nil, &stream.ToolExecutionOptions{
		Permissions: ptrPermissions(allowAllPermissions()),
	})
	if len(result.ChatHistoryEntries) != 1 {
		t.Fatalf("entries = %#v", result.ChatHistoryEntries)
	}
	entry := result.ChatHistoryEntries[0]
	if entry.Status != "errored" {
		t.Fatalf("status = %q", entry.Status)
	}
	content, _ := entry.Content.(string)
	if !strings.Contains(content, "disk full") ||
		!strings.Contains(content, "<system-reminder>PostToolUseFailure:Read hook additional context: retry after the volume is expanded</system-reminder>") {
		t.Fatalf("content = %q", content)
	}
}

func TestHookAdditionalContextLeavesResultAloneWhenNoHookAddsContext(t *testing.T) {
	prevPre := stream.FirePreToolUseHook
	prevPost := stream.FirePostToolUseHook
	prevFail := stream.FirePostToolUseFailureHook
	t.Cleanup(func() {
		stream.FirePreToolUseHook = prevPre
		stream.FirePostToolUseHook = prevPost
		stream.FirePostToolUseFailureHook = prevFail
	})
	stream.FirePreToolUseHook = func(_ context.Context, _ string, args any, _ string, _ context.Context) stream.PreToolUseHookResult {
		return stream.PreToolUseHookResult{UpdatedInput: args.(map[string]any)}
	}
	stream.FirePostToolUseHook = func(context.Context, string, any, string, string, context.Context) stream.PostToolUseHookResult {
		return stream.PostToolUseHookResult{}
	}
	stream.FirePostToolUseFailureHook = func(context.Context, string, any, string, string, bool) stream.PostToolUseFailureHookResult {
		return stream.PostToolUseFailureHookResult{}
	}

	call := hookContextCall()
	call.Tool = hookContextTool(nil)
	result := stream.ExecuteStreamedToolCalls(context.Background(), []tools.PreprocessedToolCall{call}, nil, true, nil, &stream.ToolExecutionOptions{
		Permissions: ptrPermissions(allowAllPermissions()),
	})
	content, _ := result.ChatHistoryEntries[0].Content.(string)
	if content != "file body" {
		t.Fatalf("content = %q", content)
	}
	if strings.Contains(content, "system-reminder") {
		t.Fatalf("content = %q has unexpected reminder", content)
	}
}

func ptrPermissions(perms permissions.ToolPermissions) *permissions.ToolPermissions {
	return &perms
}
