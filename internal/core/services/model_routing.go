// 模型角色路由：摘要、标题、分类与委派任务可指向不同模型；未配置或
// 解析到同一模型时保持调用方原有模型，不重建客户端。
//
// 来源：core/services/modelRouting.ts
package services

import "github.com/linanwanttodo/TNT/internal/core/config"

// RoutableRole 是可独立路由的模型角色。
type RoutableRole = string

// RoleModel 是一个角色解析后的模型与 API。
type RoleModel struct {
	Model  config.ModelConfig
	LlmApi config.BaseLlmApi
}

// ResolveRoleModel 解析某角色的模型；无匹配、创建失败或与当前模型相同返回 fallback。
func ResolveRoleModel(role RoutableRole, fallback RoleModel, getModelState func() *ModelServiceState) RoleModel {
	var state *ModelServiceState
	if getModelState != nil {
		state = getModelState()
	}
	if state == nil {
		return fallback
	}
	var match *ModelServiceState
	func() {
		defer func() { _ = recover() }()
		match = FindModelByRole(state, role)
	}()
	if match == nil || match.Model == nil || match.LlmApi == nil {
		return fallback
	}
	marked := match.Model.Name
	if marked == "" {
		marked = match.Model.Model
	}
	current := fallback.Model.Name
	if current == "" {
		current = fallback.Model.Model
	}
	if marked == current {
		return fallback
	}
	return RoleModel{Model: *match.Model, LlmApi: match.LlmApi}
}
