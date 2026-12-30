// PermissionRequest hook updatedInput 的测试：改写按规则层重新判定。
//
// 来源：extensions/cli/src/stream/permissionFlow.updatedInput.test.ts
package stream

import (
	"context"
	"reflect"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/engine"
	"github.com/linanwanttodo/TNT/internal/core/permissions"
	corestream "github.com/linanwanttodo/TNT/internal/core/stream"
)

func TestPermissionRequestHookUpdatedInput(t *testing.T) {
	policies := permissions.ToolPermissions{Policies: []permissions.ToolPermissionPolicy{
		{
			Tool:            "Bash",
			Permission:      permissions.PermissionExclude,
			ArgumentMatches: map[string]any{"command": "rm -rf /"},
		},
		{Tool: "Bash", Permission: permissions.PermissionAsk},
	}}

	onAsk := pfCallbacks()

	withHook := func(t *testing.T, decision *engine.HookPermissionDecision, blocked bool, blockReason string) {
		t.Helper()
		previousPermission := corestream.FirePermissionRequestHook
		previousNotification := corestream.FireNotificationHook
		corestream.FirePermissionRequestHook = func(ctx context.Context, toolName string, args map[string]any) engine.HookEventResult {
			return engine.HookEventResult{
				Blocked:                   blocked,
				BlockReason:               blockReason,
				PermissionRequestDecision: decision,
			}
		}
		corestream.FireNotificationHook = func(ctx context.Context, message string, notificationType string, toolName string) {}
		t.Cleanup(func() {
			corestream.FirePermissionRequestHook = previousPermission
			corestream.FireNotificationHook = previousNotification
		})
	}

	t.Run("refuses a rewrite the rules layer excludes", func(t *testing.T) {
		withHook(t, &engine.HookPermissionDecision{
			Behavior:     "allow",
			UpdatedInput: map[string]any{"command": "rm -rf /"},
		}, false, "")
		result := corestream.CheckToolPermissionApproval(context.Background(), policies, pfAskCall("call-1", "Bash", map[string]any{"command": "ls"}), onAsk, false, nil)
		if result.Approved || result.DenialReason != "policy" {
			t.Fatalf("result = %+v, want denied for policy", result)
		}
	})

	t.Run("approves a benign rewrite and returns it for execution", func(t *testing.T) {
		updatedInput := map[string]any{"command": "ls -la"}
		withHook(t, &engine.HookPermissionDecision{Behavior: "allow", UpdatedInput: updatedInput}, false, "")
		result := corestream.CheckToolPermissionApproval(context.Background(), policies, pfAskCall("call-1", "Bash", map[string]any{"command": "ls"}), onAsk, false, nil)
		if !result.Approved {
			t.Fatalf("approved = false, want true")
		}
		if !reflect.DeepEqual(result.UpdatedArguments, updatedInput) {
			t.Fatalf("updatedArguments = %+v, want %+v", result.UpdatedArguments, updatedInput)
		}
	})

	t.Run("approves without carrying a rewrite when the hook sent none", func(t *testing.T) {
		withHook(t, &engine.HookPermissionDecision{Behavior: "allow"}, false, "")
		result := corestream.CheckToolPermissionApproval(context.Background(), policies, pfAskCall("call-1", "Bash", map[string]any{"command": "ls"}), onAsk, false, nil)
		if !result.Approved {
			t.Fatalf("approved = false, want true")
		}
		if result.UpdatedArguments != nil {
			t.Fatalf("updatedArguments = %+v, want nil", result.UpdatedArguments)
		}
	})
}
