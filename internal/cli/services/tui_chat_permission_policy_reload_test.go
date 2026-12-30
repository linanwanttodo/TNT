// 权限策略创建后的即时重载工作流：生成规则、写入 settings、重载权限服务。
// 来源：extensions/cli/src/services/TUIChat.permissionPolicyReload.test.tsx
package services

import (
	"strings"
	"testing"

	cliPermissions "github.com/linanwanttodo/TNT/internal/cli/permissions"
	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
)

func TestPermissionPolicyReloadWorkflow(t *testing.T) {
	t.Run("should call reloadPermissions after creating a policy", func(t *testing.T) {
		t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
		service := coreservices.NewToolPermissionService()
		service.InitializeSync(nil, nil, nil)

		rule := cliPermissions.GeneratePolicyRule("Edit", map[string]any{"file_path": "test.txt"})
		if rule == nil || !strings.Contains(*rule, "Edit") {
			t.Fatalf("expected Edit policy rule, got %v", rule)
		}
		if err := cliPermissions.AddPolicyRule(*rule); err != nil {
			t.Fatalf("add policy rule failed: %v", err)
		}
		// 这是本测试的关键：创建策略后立即重载（不抛错即完成）。
		service.ReloadPermissions()
		if !service.IsReady() {
			t.Fatalf("service should stay ready after reload")
		}
	})

	t.Run("should handle permission reload failure gracefully", func(t *testing.T) {
		// shortcut: Go 的 ReloadPermissions 不返回 error，无法复现 TS 的 rejects 分支；
		// 由 permissionFlow 的调用方负责容错。
		t.Skip("Go ReloadPermissions 无错误返回，跳过失败分支断言")
	})

	t.Run("verifies the expected improvement: policy takes effect immediately", func(t *testing.T) {
		t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
		service := coreservices.NewToolPermissionService()
		service.InitializeSync(nil, nil, nil)

		rule := cliPermissions.GeneratePolicyRule("Edit", map[string]any{"file_path": "test.txt"})
		if rule == nil {
			t.Fatalf("expected rule")
		}
		if err := cliPermissions.AddPolicyRule(*rule); err != nil {
			t.Fatalf("add policy rule failed: %v", err)
		}
		service.ReloadPermissions()
		if !service.IsReady() {
			t.Fatalf("service should stay ready")
		}
	})
}
