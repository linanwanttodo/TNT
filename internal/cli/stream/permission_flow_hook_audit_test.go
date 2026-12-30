// PermissionRequest hook 拒绝写入审计（source=hook）的测试。
//
// 来源：extensions/cli/src/stream/permissionFlow.hookAudit.test.ts
package stream

import (
	"context"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/engine"
	"github.com/linanwanttodo/TNT/internal/core/permissions"
	corestream "github.com/linanwanttodo/TNT/internal/core/stream"
)

func TestHookDenialsInPermissionAuditTrail(t *testing.T) {
	writeAskPolicies := permissions.ToolPermissions{Policies: []permissions.ToolPermissionPolicy{
		{Tool: "Write", Permission: permissions.PermissionAsk},
	}}

	withHookResult := func(t *testing.T, hookResult engine.HookEventResult) {
		t.Helper()
		previousPermission := corestream.FirePermissionRequestHook
		previousNotification := corestream.FireNotificationHook
		corestream.FirePermissionRequestHook = func(ctx context.Context, toolName string, args map[string]any) engine.HookEventResult {
			return hookResult
		}
		corestream.FireNotificationHook = func(ctx context.Context, message string, notificationType string, toolName string) {}
		t.Cleanup(func() {
			corestream.FirePermissionRequestHook = previousPermission
			corestream.FireNotificationHook = previousNotification
		})
	}

	runApproval := func(t *testing.T) corestream.PermissionApprovalResult {
		t.Helper()
		services := autoModeServices(permissions.PermissionModeDefault)
		var result corestream.PermissionApprovalResult
		engine.RunWithEngineServices(context.Background(), services, func(ctx context.Context) {
			result = corestream.CheckToolPermissionApproval(ctx, writeAskPolicies,
				pfAskCall("call-1", "Write", autoWriteCall("notes.txt")), nil, false, nil)
		})
		return result
	}

	t.Run("records a PermissionRequest deny with source hook", func(t *testing.T) {
		t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
		permissions.ResetAutoDenialState()
		withHookResult(t, engine.HookEventResult{
			Blocked:     true,
			BlockReason: "no writes",
			PermissionRequestDecision: &engine.HookPermissionDecision{
				Behavior: "deny",
				Message:  "no writes",
			},
		})

		result := runApproval(t)
		if result.Approved || result.DenialReason != "policy" || result.Message == nil || *result.Message != "no writes" {
			t.Fatalf("result = %+v, want denied policy with no writes", result)
		}
		entries := permissions.ReadPermissionAudit(permissions.PermissionAuditQuery{})
		if len(entries) != 1 {
			t.Fatalf("audit entries = %d, want 1", len(entries))
		}
		entry := entries[0]
		if entry.ToolName != "Write" || entry.Decision != permissions.AuditDenied ||
			entry.Source != permissions.AuditSourceHook || entry.Mode != "default" || entry.Reason != "no writes" {
			t.Fatalf("entry = %+v", entry)
		}
		if !strings.Contains(entry.Arguments, "notes.txt") {
			t.Fatalf("arguments = %q, want notes.txt", entry.Arguments)
		}
	})

	t.Run("records a blocked hook without a decision", func(t *testing.T) {
		t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
		permissions.ResetAutoDenialState()
		withHookResult(t, engine.HookEventResult{
			Blocked:     true,
			BlockReason: "blocked by policy hook",
		})

		result := runApproval(t)
		if result.Approved || result.DenialReason != "policy" || result.Message == nil || *result.Message != "blocked by policy hook" {
			t.Fatalf("result = %+v, want denied policy with blocked by policy hook", result)
		}
		entries := permissions.ReadPermissionAudit(permissions.PermissionAuditQuery{})
		if len(entries) != 1 {
			t.Fatalf("audit entries = %d, want 1", len(entries))
		}
		entry := entries[0]
		if entry.Source != permissions.AuditSourceHook || entry.Decision != permissions.AuditDenied ||
			entry.Reason != "blocked by policy hook" {
			t.Fatalf("entry = %+v", entry)
		}
	})
}
