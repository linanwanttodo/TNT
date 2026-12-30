// Package terminal_security 评估终端命令的安全策略。
// 本文件定义工具策略类型。
//
// 来源：packages/terminal-security/src/types.ts
package terminal_security

// ToolPolicy 是工具执行策略：
// allowedWithPermission 需要用户确认，allowedWithoutPermission 可自动执行，disabled 禁用。
type ToolPolicy string

const (
	// ToolPolicyDisabled 工具被禁用。
	ToolPolicyDisabled ToolPolicy = "disabled"
	// ToolPolicyAllowedWithPermission 允许执行但需要用户确认。
	ToolPolicyAllowedWithPermission ToolPolicy = "allowedWithPermission"
	// ToolPolicyAllowedWithoutPermission 允许自动执行。
	ToolPolicyAllowedWithoutPermission ToolPolicy = "allowedWithoutPermission"
)
