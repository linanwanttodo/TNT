// 权限拒绝稳定码测试：策略排除、只读约束、hook 拒绝与无头无人应答。
package stream

import (
	"context"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/permissions"
	corestream "github.com/linanwanttodo/TNT/internal/core/stream"
)

func TestPermissionRefusalCodes(t *testing.T) {
	ctx := context.Background()

	t.Run("headless ask refusal is unattended", func(t *testing.T) {
		result := corestream.HeadlessAskRefusal(true, false, false, corestream.PermissionCheckResult{})
		if result == nil || result.Approved || result.Code != permissions.RefusalUnattended {
			t.Fatalf("headless refusal = %+v", result)
		}
	})

	t.Run("prompt decline is declined", func(t *testing.T) {
		result := corestream.PromptVerdict(permissions.PermissionRequestResult{Approved: false})
		if result.Approved || result.Code != permissions.RefusalDeclined {
			t.Fatalf("prompt verdict = %+v", result)
		}
	})

	t.Run("exclude rule is deny_rule", func(t *testing.T) {
		policies := permissions.ToolPermissions{Policies: []permissions.ToolPermissionPolicy{
			{Tool: "Bash", Permission: permissions.PermissionExclude},
		}}
		result := corestream.CheckToolPermissionApproval(ctx, policies,
			pfAskCall("call-1", "Bash", map[string]any{"command": "rm -rf tmp"}), nil, false, nil)
		if result.Approved || result.Code != permissions.RefusalDenyRule {
			t.Fatalf("exclude result = %+v", result)
		}
	})

	t.Run("read-only constraint is read_only", func(t *testing.T) {
		policies := permissions.ToolPermissions{Policies: []permissions.ToolPermissionPolicy{
			{Tool: "Bash", Permission: permissions.PermissionExclude, ReadOnlyOnly: true},
		}}
		result := corestream.CheckToolPermissionApproval(ctx, policies,
			pfAskCall("call-1", "Bash", map[string]any{"command": "rm -rf tmp"}), nil, false, nil)
		if result.Approved || result.Code != permissions.RefusalReadOnly {
			t.Fatalf("read-only result = %+v", result)
		}
	})
}
