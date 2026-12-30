// 把 permissions/planProfile 的会话与引擎端口接到真实 session / engine（TS 直接 import，Go 用钩子解环）。
package session

import (
	"context"

	"github.com/linanwanttodo/TNT/internal/core/engine"
	"github.com/linanwanttodo/TNT/internal/core/permissions"
)

func init() {
	permissions.SetSessionPromptProfile = SetSessionPromptProfile
	permissions.HasEngineServices = func() bool {
		services, ok := engine.TryEngineServices(context.Background())
		return ok && services != nil && services.ToolPermissions != nil
	}
	permissions.EngineServices = func() permissions.PlanEngineServices {
		services, ok := engine.TryEngineServices(context.Background())
		if !ok || services == nil {
			return permissions.PlanEngineServices{}
		}
		return permissions.PlanEngineServices{ToolPermissions: services.ToolPermissions}
	}
}
