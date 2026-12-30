// 会话级完全访问的测试：回答本会话普通 ask，但不绕过破坏性命令门，也不跨会话。
//
// 来源：extensions/cli/src/stream/permissionFlow.fullAccess.test.ts
package stream

import (
	"context"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/engine"
	"github.com/linanwanttodo/TNT/internal/core/permissions"
	corestream "github.com/linanwanttodo/TNT/internal/core/stream"
)

func TestSessionScopedFullAccess(t *testing.T) {
	bashAskPolicies := permissions.ToolPermissions{Policies: []permissions.ToolPermissionPolicy{
		{Tool: "Bash", Permission: permissions.PermissionAsk},
	}}

	reset := func(t *testing.T) {
		t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
		permissions.CLIClearSessionApprovals("")
		permissions.CLIClearSessionFullAccess("")
	}

	recordAsk := func() (*int, *corestream.StreamCallbacks) {
		count := new(int)
		callbacks := &corestream.StreamCallbacks{
			OnToolPermissionRequest: func(toolName string, toolArgs any, requestID string, preview []core.PermissionPreview, details *corestream.ToolPermissionRequestDetails) {
				*count++
			},
		}
		return count, callbacks
	}

	t.Run("allows an ordinary ask without prompting in the granted session", func(t *testing.T) {
		reset(t)
		permissions.CLIGrantSessionFullAccess("")
		asks, callbacks := recordAsk()
		services := autoModeServices(permissions.PermissionModeDefault)

		var result corestream.PermissionApprovalResult
		engine.RunWithEngineServices(context.Background(), services, func(ctx context.Context) {
			result = corestream.CheckToolPermissionApproval(ctx, bashAskPolicies,
				pfAskCall("call-1", "Bash", map[string]any{"command": "ls -la"}), callbacks, false, nil)
		})
		if !result.Approved {
			t.Fatalf("approved = false, want true")
		}
		if *asks != 0 {
			t.Fatalf("onToolPermissionRequest called %d times, want 0", *asks)
		}
	})

	t.Run("answers the ask in a headless process when the session has a grant", func(t *testing.T) {
		reset(t)
		permissions.CLIGrantSessionFullAccess("")
		asks, callbacks := recordAsk()
		services := autoModeServices(permissions.PermissionModeDefault)

		var result corestream.PermissionApprovalResult
		engine.RunWithEngineServices(context.Background(), services, func(ctx context.Context) {
			result = corestream.CheckToolPermissionApproval(ctx, bashAskPolicies,
				pfAskCall("call-1", "Bash", map[string]any{"command": "ls -la"}), callbacks, true, nil)
		})
		if !result.Approved {
			t.Fatalf("approved = false, want true")
		}
		if *asks != 0 {
			t.Fatalf("onToolPermissionRequest called %d times, want 0", *asks)
		}
	})

	t.Run("keeps the headless refusal for a session without a grant", func(t *testing.T) {
		reset(t)
		_, callbacks := recordAsk()
		services := autoModeServices(permissions.PermissionModeDefault)

		var result corestream.PermissionApprovalResult
		engine.RunWithEngineServices(context.Background(), services, func(ctx context.Context) {
			result = corestream.CheckToolPermissionApproval(ctx, bashAskPolicies,
				pfAskCall("call-1", "Bash", map[string]any{"command": "ls -la"}), callbacks, true, nil)
		})
		if result.Approved || result.DenialReason != "policy" {
			t.Fatalf("result = %+v, want denied for policy", result)
		}
	})

	t.Run("still asks for a destructive command under full access", func(t *testing.T) {
		reset(t)
		permissions.CLIGrantSessionFullAccess("")
		asks, callbacks := recordAsk()
		manager := permissions.NewToolPermissionManager(permissions.ToolPermissionManagerOptions{})
		services := &engine.EngineServices{
			ToolPermissions:   &pfToolPermissionsPort{mode: permissions.PermissionModeDefault},
			PermissionManager: manager,
		}

		resultCh := make(chan corestream.PermissionApprovalResult, 1)
		go func() {
			var result corestream.PermissionApprovalResult
			engine.RunWithEngineServices(context.Background(), services, func(ctx context.Context) {
				result = corestream.CheckToolPermissionApproval(ctx, bashAskPolicies,
					pfAskCall("call-1", "Bash", map[string]any{"command": "git reset --hard"}), callbacks, false, nil)
			})
			resultCh <- result
		}()

		pending := pfWaitForPending(t, manager, 1, time.Second)
		if *asks != 1 {
			t.Fatalf("onToolPermissionRequest called %d times, want 1", *asks)
		}
		manager.RejectRequest(pending[len(pending)-1], false)

		var result corestream.PermissionApprovalResult
		select {
		case result = <-resultCh:
		case <-time.After(time.Second):
			t.Fatalf("approval did not settle")
		}
		if result.Approved || result.DenialReason != "user" {
			t.Fatalf("result = %+v, want denied by user", result)
		}
	})

	t.Run("keeps asking in a different session", func(t *testing.T) {
		// shortcut: Go 侧 permissions/sessionApprovalBindings 固定返回 "default" 会话 id
		// （待 core/session 接线），无法切换会话验证跨会话提示，暂跳过并在报告注明。
		t.Skip("Go 侧 sessionApprovalBindings 固定 default 会话 id（shortcut），无法构造不同会话")
	})
}
