// CLI 权限层拼装：命令行标志 > agent 策略 > settings 规则 > 默认策略。
// 分层顺序与 core 的 ResolvePermissionPrecedence 一致，settings 层经共享规则仓库加载。
// 来源：extensions/cli/src/permissions/precedenceResolver.ts
package permissions

import coreperm "github.com/linanwanttodo/TNT/internal/core/permissions"

// PermissionSources 是 CLI 可注入的权限来源；nil 表示未提供。
type PermissionSources struct {
	CommandLineFlags *coreperm.PermissionRuleLists
	PersonalSettings *bool
	UseDefaults      *bool
	AgentPolicies    []coreperm.ToolPermissionPolicy
}

// ResolvePermissionPrecedence 按优先级拼装策略列表。
func ResolvePermissionPrecedence(sources PermissionSources) []coreperm.ToolPermissionPolicy {
	coreSources := coreperm.PermissionSources{
		CommandLineFlags: sources.CommandLineFlags,
		AgentPolicies:    sources.AgentPolicies,
		UseDefaults:      sources.UseDefaults,
	}
	// personalSettings 默认 true；显式 false 时不读 settings 层。
	if sources.PersonalSettings == nil || *sources.PersonalSettings {
		if policies := newSettingsRuleRepository().LoadPolicies(); len(policies) > 0 {
			coreSources.SettingsPolicies = policies
		}
	}
	return coreperm.ResolvePermissionPrecedence(coreSources)
}
