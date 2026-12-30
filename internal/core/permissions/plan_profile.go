// Plan 配置与权限模式孪生：进入/离开 plan 时同步切换会话提示配置与权限模式。
//
// 来源：core/permissions/planProfile.ts
package permissions

// PlanEngineServices 是宿主注入的引擎服务端口。
type PlanEngineServices struct {
	ToolPermissions interface {
		SwitchMode(PermissionMode)
	}
}

// 宿主包（engine/context、session）尚未落盘，先用钩子保持行为与解耦。
var (
	// HasEngineServices 报告是否存在托管回合的引擎服务。
	HasEngineServices = func() bool { return false }
	// EngineServices 返回引擎服务。
	EngineServices = func() PlanEngineServices { return PlanEngineServices{} }
	// SetSessionPromptProfile 设置进程级会话提示配置；空串表示 undefined。
	SetSessionPromptProfile = func(profile string) {}
)

// EnterPlanProfile 进入 plan：切换模式并设置提示配置。
func EnterPlanProfile() bool {
	if HasEngineServices() {
		switchMode := EngineServices().ToolPermissions.SwitchMode
		if switchMode == nil {
			return false
		}
		switchMode(PermissionModePlan)
		return true
	}
	SetSessionPromptProfile("plan")
	func() {
		defer func() { _ = recover() }()
		if switchMode := EngineServices().ToolPermissions.SwitchMode; switchMode != nil {
			switchMode(PermissionModePlan)
		}
	}()
	return true
}

// ExitPlanProfile 离开 plan：恢复默认模式与提示配置。
func ExitPlanProfile() bool {
	if HasEngineServices() {
		switchMode := EngineServices().ToolPermissions.SwitchMode
		if switchMode == nil {
			return false
		}
		switchMode(PermissionModeDefault)
		return true
	}
	func() {
		defer func() { _ = recover() }()
		if switchMode := EngineServices().ToolPermissions.SwitchMode; switchMode != nil {
			switchMode(PermissionModeDefault)
		}
	}()
	SetSessionPromptProfile("")
	return true
}
