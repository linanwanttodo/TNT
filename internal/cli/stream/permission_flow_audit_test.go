// 自动权限决定写入审计日志（来源 auto/policy、模式与参数）的测试。
//
// 来源：extensions/cli/src/stream/permissionFlow.audit.test.ts
package stream

import (
	"context"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/engine"
	"github.com/linanwanttodo/TNT/internal/core/permissions"
	corestream "github.com/linanwanttodo/TNT/internal/core/stream"
)

func TestAutomaticPermissionDecisionsInAuditTrail(t *testing.T) {
	writeAskPolicies := permissions.ToolPermissions{Policies: []permissions.ToolPermissionPolicy{
		{Tool: "Write", Permission: permissions.PermissionAsk},
	}}

	t.Run("records an auto-mode approval and denial with the classifier source", func(t *testing.T) {
		t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
		permissions.ResetAutoDenialState()
		responses := make(chan string, 2)
		responses <- `{"allow": true, "reason": "deletes the file the user asked to remove"}`
		responses <- `{"allow": false, "reason": "deletes a file the user did not ask for"}`
		previous := corestream.ClassifyAutoActionFn
		corestream.ClassifyAutoActionFn = func(ctx permissions.AutoClassifierContext) permissions.AutoClassifierVerdict {
			text := <-responses
			if strings.Contains(text, `"allow": true`) {
				return permissions.AutoClassifierVerdict{Outcome: "allow"}
			}
			return permissions.AutoClassifierVerdict{Outcome: "block", Reason: "deletes a file the user did not ask for"}
		}
		t.Cleanup(func() { corestream.ClassifyAutoActionFn = previous })

		services := autoModeServices(permissions.PermissionModeAuto)
		engine.RunWithEngineServices(context.Background(), services, func(ctx context.Context) {
			allowed := corestream.CheckToolPermissionApproval(ctx, writeAskPolicies,
				pfAskCall("call-1", "Delete", autoDeleteCall("notes.txt")), nil, false,
				&corestream.CheckToolPermissionOptions{AutoContext: autoContextWith()})
			if !allowed.Approved {
				t.Fatalf("allowed = false, want true")
			}

			denied := corestream.CheckToolPermissionApproval(ctx, writeAskPolicies,
				pfAskCall("call-1", "Delete", autoDeleteCall("notes.txt")), nil, false,
				&corestream.CheckToolPermissionOptions{AutoContext: autoContextWith()})
			if denied.Approved {
				t.Fatalf("denied = true, want false")
			}
		})

		entries := permissions.ReadPermissionAudit(permissions.PermissionAuditQuery{})
		if len(entries) != 2 {
			t.Fatalf("audit entries = %d, want 2", len(entries))
		}
		if entries[0].ToolName != "Delete" || entries[0].Decision != permissions.AuditApproved ||
			entries[0].Source != permissions.AuditSourceAuto || entries[0].Mode != "auto" {
			t.Fatalf("approved entry = %+v", entries[0])
		}
		if !strings.Contains(entries[0].Arguments, "notes.txt") {
			t.Fatalf("approved arguments = %q, want notes.txt", entries[0].Arguments)
		}
		if entries[1].ToolName != "Delete" || entries[1].Decision != permissions.AuditDenied ||
			entries[1].Source != permissions.AuditSourceAuto || entries[1].Mode != "auto" {
			t.Fatalf("denied entry = %+v", entries[1])
		}
		if !strings.Contains(entries[1].Reason, "deletes a file the user did not ask for") {
			t.Fatalf("denied reason = %q, want classifier reason", entries[1].Reason)
		}
	})

	t.Run("records a policy exclusion as a policy denial", func(t *testing.T) {
		t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
		permissions.ResetAutoDenialState()
		services := autoModeServices(permissions.PermissionModeAuto)
		policies := permissions.ToolPermissions{Policies: []permissions.ToolPermissionPolicy{
			{Tool: "Bash", Permission: permissions.PermissionExclude},
		}}
		engine.RunWithEngineServices(context.Background(), services, func(ctx context.Context) {
			result := corestream.CheckToolPermissionApproval(ctx, policies,
				pfAskCall("call-2", "Bash", map[string]any{"command": "rm -rf build"}), nil, false, nil)
			if result.Approved {
				t.Fatalf("approved = true, want false")
			}
		})

		entries := permissions.ReadPermissionAudit(permissions.PermissionAuditQuery{})
		if len(entries) != 1 {
			t.Fatalf("audit entries = %d, want 1", len(entries))
		}
		if entries[0].ToolName != "Bash" || entries[0].Decision != permissions.AuditDenied ||
			entries[0].Source != permissions.AuditSourcePolicy || entries[0].Mode != "auto" {
			t.Fatalf("entry = %+v", entries[0])
		}
		if !strings.Contains(entries[0].Arguments, "rm -rf build") {
			t.Fatalf("arguments = %q, want rm -rf build", entries[0].Arguments)
		}
	})

	t.Run("records a headless ask refusal as a policy denial", func(t *testing.T) {
		t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
		permissions.ResetAutoDenialState()
		services := autoModeServices(permissions.PermissionModeDefault)
		engine.RunWithEngineServices(context.Background(), services, func(ctx context.Context) {
			result := corestream.CheckToolPermissionApproval(ctx, writeAskPolicies,
				pfAskCall("call-1", "Write", autoWriteCall("notes.txt")), nil, true, nil)
			if result.Approved {
				t.Fatalf("approved = true, want false")
			}
		})

		entries := permissions.ReadPermissionAudit(permissions.PermissionAuditQuery{})
		if len(entries) != 1 {
			t.Fatalf("audit entries = %d, want 1", len(entries))
		}
		if entries[0].ToolName != "Write" || entries[0].Decision != permissions.AuditDenied ||
			entries[0].Source != permissions.AuditSourcePolicy || entries[0].Mode != "default" {
			t.Fatalf("entry = %+v", entries[0])
		}
	})
}
