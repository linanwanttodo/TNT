// 权限提示通知测试：提示框打开时触发 permission_prompt，hook 已决定时不触发。
//
// 来源：extensions/cli/src/stream/streamChatResponse.notification.test.ts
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

func askAllPermissions() permissions.ToolPermissions {
	return permissions.ToolPermissions{Policies: []permissions.ToolPermissionPolicy{
		{Tool: "*", Permission: permissions.PermissionAsk},
	}}
}

func bashTestCall() tools.PreprocessedToolCall {
	return tools.PreprocessedToolCall{
		ToolCall: tools.ToolCall{
			ID:           "call_1",
			Name:         "Bash",
			Arguments:    map[string]any{"command": "ls"},
			ArgumentsStr: `{"command":"ls"}`,
		},
		Tool: tools.Tool{Name: "Bash"},
	}
}

func TestPermissionPromptNotificationFiresWhenPromptOpens(t *testing.T) {
	prevNotify := stream.FireNotificationHook
	prevRequest := stream.FirePermissionRequestHook
	t.Cleanup(func() {
		stream.FireNotificationHook = prevNotify
		stream.FirePermissionRequestHook = prevRequest
	})
	var notifications []string
	stream.FireNotificationHook = func(_ context.Context, message, notificationType, toolName string) {
		notifications = append(notifications, message+"|"+notificationType+"|"+toolName)
	}
	stream.FirePermissionRequestHook = func(context.Context, string, map[string]any) engine.HookEventResult {
		return engine.HookEventResult{}
	}

	result := stream.CheckToolPermissionApproval(context.Background(), askAllPermissions(), bashTestCall(), &stream.StreamCallbacks{
		OnToolPermissionRequest: func(string, any, string, []core.PermissionPreview, *stream.ToolPermissionRequestDetails) {},
	}, false, nil)
	if result.Approved {
		t.Fatal("expected denial without an answering UI")
	}
	if len(notifications) != 1 {
		t.Fatalf("notifications = %#v", notifications)
	}
	if !strings.Contains(notifications[0], "Bash") || !strings.Contains(notifications[0], "permission_prompt") {
		t.Fatalf("notification = %q", notifications[0])
	}
}

func TestPermissionPromptNotificationNotFiredWhenHookDecided(t *testing.T) {
	prevNotify := stream.FireNotificationHook
	prevRequest := stream.FirePermissionRequestHook
	t.Cleanup(func() {
		stream.FireNotificationHook = prevNotify
		stream.FirePermissionRequestHook = prevRequest
	})
	notified := 0
	stream.FireNotificationHook = func(context.Context, string, string, string) { notified++ }
	stream.FirePermissionRequestHook = func(context.Context, string, map[string]any) engine.HookEventResult {
		return engine.HookEventResult{
			PermissionRequestDecision: &engine.HookPermissionDecision{Behavior: "allow"},
		}
	}

	result := stream.CheckToolPermissionApproval(context.Background(), askAllPermissions(), bashTestCall(), &stream.StreamCallbacks{
		OnToolPermissionRequest: func(string, any, string, []core.PermissionPreview, *stream.ToolPermissionRequestDetails) {},
	}, false, nil)
	if !result.Approved {
		t.Fatal("expected hook decision to approve")
	}
	if notified != 0 {
		t.Fatalf("notifications = %d, want 0", notified)
	}
}
