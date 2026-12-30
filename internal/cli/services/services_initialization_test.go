// 服务初始化后 TOOL_PERMISSIONS 就绪（包括早期读取场景）。
// 来源：extensions/cli/src/services/index.initialization.test.ts
package services

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/permissions"
	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
)

func TestServiceInitialization(t *testing.T) {
	t.Run("should have TOOL_PERMISSIONS service ready after initialization", func(t *testing.T) {
		writeMinimalConfig(t)
		swapServiceContainer(t)

		beforeInit := GetServiceSync(coreservices.ServiceNameToolPermissions)
		if beforeInit.State != coreservices.ServiceStateError {
			t.Fatalf("expected error before registration, got %s", beforeInit.State)
		}

		opts := coreservices.ServiceInitOptions{Headless: true}
		opts.ToolPermissionOverrides.Mode = permissions.PermissionModeDefault
		if err := InitializeServices(opts); err != nil {
			t.Fatalf("initialize services failed: %v", err)
		}

		afterInit := GetServiceSync(coreservices.ServiceNameToolPermissions)
		if afterInit.State != coreservices.ServiceStateReady {
			t.Fatalf("expected ready, got %s", afterInit.State)
		}
		state, ok := afterInit.Value.(coreservices.ToolPermissionServiceState)
		if !ok {
			t.Fatalf("unexpected value type %T", afterInit.Value)
		}
		if state.CurrentMode != permissions.PermissionModeDefault {
			t.Fatalf("expected default mode, got %s", state.CurrentMode)
		}
		if !state.IsHeadless {
			t.Fatalf("expected headless true")
		}
	})

	t.Run("should have TOOL_PERMISSIONS service ready immediately when accessed early", func(t *testing.T) {
		writeMinimalConfig(t)
		swapServiceContainer(t)

		if err := InitializeServices(coreservices.ServiceInitOptions{Headless: true}); err != nil {
			t.Fatalf("initialize services failed: %v", err)
		}

		serviceResult := GetServiceSync(coreservices.ServiceNameToolPermissions)
		if serviceResult.State != coreservices.ServiceStateReady {
			t.Fatalf("expected ready, got %s", serviceResult.State)
		}
		if serviceResult.Value == nil {
			t.Fatalf("expected value defined")
		}
	})
}
