// 委派运行的上下文：一次子 agent 运行与进程级服务不同的全部信息。
// 旧实现通过改写全局容器再恢复共享状态，两个并发委派会互相覆盖系统提示词与权限；
// 这里把差异显式传下来：子上下文构建时固定、整个运行期间只读。
//
// 来源：core/subagent/runContext.ts
package subagent

import (
	"context"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/permissions"
)

// SubagentRestriction 是团队限制类型；定义在 team/restrictions.ts，这里重导出。
type SubagentRestriction string

const (
	RestrictionReadonly SubagentRestriction = "readonly"
	RestrictionNoWrites SubagentRestriction = "no-writes"
)

// RealmID 是运行隔离 realm 标识（TS 的 realmTree.RealmId）。
type RealmID string

// RootRealm 是根 realm。
const RootRealm RealmID = "root"

// AgentRunContext 是委派 agent 运行所需的上下文。
type AgentRunContext struct {
	ID              string
	ParentContext   *AgentRunContext
	DelegationDepth int
	// SystemMessage 是本次运行的系统提示词，解析一次而不是每次都读全局。
	SystemMessage string
	// Advertise 是家族请求宣告的权限视图与 headless 状态：每个委派运行原样继承，
	// 让工具字节与创建它的运行保持一致，供应商命中同一缓存前缀。
	Advertise permissions.AdvertiseBasis
	// Permissions 是本次运行的权限：始终是父级的子集，所有 ask 降级为子级可自行决定。
	Permissions permissions.ToolPermissions
	Mode        permissions.PermissionMode
	AbortSignal context.Context
	// RealmID 是运行时隔离 realm；嵌套委派从该值分叉。
	RealmID *RealmID
	// WorkspaceRoot 是委派运行的隔离文件系统根。
	WorkspaceRoot *string
}

const READONLY_SUBAGENT_NOTICE = "This agent was started with a restricted tool set. It cannot write files or run commands, and the approval policy is fixed: it cannot be widened from inside this session."

const NO_WRITE_SUBAGENT_NOTICE = "This agent was started with a restricted tool set. It cannot create or modify files, but running commands and reading the workspace are available, and the approval policy is fixed: it cannot be widened from inside this session."

// WRITE_TOOL_NAMES 是能修改文件或会话状态的工具。
// 工作流宿主也用同一份列表收窄借来的名册成员，避免两处手抄列表漂移。
var WRITE_TOOL_NAMES = []string{
	"Edit",
	"Write",
	"MultiEdit",
	"ApplyPatch",
	"Delete",
	"NotebookEdit",
	"Create",
	// 结束会话：受限制的子 agent 不能终止它被委派自的运行。
	"Exit",
	"Checklist",
	"UploadArtifact",
	// 它不写工作区，但能在用户打开的任何界面上点击输入，承诺 no-writes 的子级不能持有它。
	"Computer",
}

// execToolNames 是在进程外运行东西的工具。
var execToolNames = []string{"Bash"}

func namesExcludedBy(restriction *SubagentRestriction) map[string]bool {
	excluded := map[string]bool{}
	if restriction == nil {
		return excluded
	}
	switch *restriction {
	case RestrictionReadonly:
		for _, name := range WRITE_TOOL_NAMES {
			excluded[name] = true
		}
		for _, name := range execToolNames {
			excluded[name] = true
		}
	case RestrictionNoWrites:
		for _, name := range WRITE_TOOL_NAMES {
			excluded[name] = true
		}
	}
	return excluded
}

func policiesForMode(mode permissions.PermissionMode) permissions.ToolPermissions {
	switch mode {
	case permissions.PermissionModePlan:
		return permissions.ToolPermissions{Policies: permissions.PlanModePolicies}
	case permissions.PermissionModeBypassPermissions:
		return permissions.ToolPermissions{Policies: permissions.BypassPermissionsPolicies}
	case permissions.PermissionModeDontAsk:
		return permissions.ToolPermissions{Policies: permissions.DontAskModePolicies}
	default:
		return permissions.ToolPermissions{Policies: permissions.GetDefaultToolPolicies()}
	}
}

func toolPatternMatches(toolName, pattern string) bool {
	return permissions.MatchesToolPattern(toolName, pattern, nil, permissions.PermissionAllow)
}

func applyToolAllowlist(perms permissions.ToolPermissions, allowedTools []string) permissions.ToolPermissions {
	if allowedTools == nil {
		return perms
	}
	allowedSet := map[string]bool{}
	allowedList := make([]string, 0, len(allowedTools)+1)
	for _, name := range allowedTools {
		if !allowedSet[name] {
			allowedSet[name] = true
			allowedList = append(allowedList, name)
		}
	}
	if !allowedSet["SendMessage"] {
		allowedSet["SendMessage"] = true
		allowedList = append(allowedList, "SendMessage")
	}
	policies := make([]permissions.ToolPermissionPolicy, 0, len(perms.Policies))
	for _, policy := range perms.Policies {
		if policy.Tool == "*" {
			continue
		}
		matched := allowedSet[policy.Tool]
		if !matched {
			for _, pattern := range allowedList {
				if toolPatternMatches(policy.Tool, pattern) {
					matched = true
					break
				}
			}
		}
		if matched {
			policies = append(policies, policy)
		}
	}
	for _, pattern := range allowedList {
		exists := false
		for _, policy := range policies {
			if policy.Tool == pattern {
				exists = true
				break
			}
		}
		if exists {
			continue
		}
		var inherited *permissions.ToolPermissionPolicy
		for i := range perms.Policies {
			if toolPatternMatches(pattern, perms.Policies[i].Tool) {
				policy := perms.Policies[i]
				inherited = &policy
				break
			}
		}
		if inherited != nil {
			next := *inherited
			next.Tool = pattern
			policies = append(policies, next)
		} else {
			policies = append(policies, permissions.ToolPermissionPolicy{Tool: pattern, Permission: permissions.PermissionExclude})
		}
	}
	policies = append(policies, permissions.ToolPermissionPolicy{Tool: "*", Permission: permissions.PermissionExclude})
	return permissions.ToolPermissions{Policies: policies}
}

// NarrowPermissionsOptions 是收窄权限的选项。
type NarrowPermissionsOptions struct {
	Restriction  *SubagentRestriction
	DeniedTools  []string
	AllowedTools []string
}

// NarrowPermissions 把父级权限收窄为子级可保留的部分；结果只可能更窄。
func NarrowPermissions(parent permissions.ToolPermissions, options NarrowPermissionsOptions) permissions.ToolPermissions {
	excluded := namesExcludedBy(options.Restriction)
	for _, name := range options.DeniedTools {
		excluded[name] = true
	}
	if len(excluded) == 0 {
		nextPolicies := make([]permissions.ToolPermissionPolicy, 0, len(parent.Policies))
		for _, policy := range parent.Policies {
			if policy.Permission == permissions.PermissionAsk {
				policy.Permission = permissions.PermissionExclude
			}
			nextPolicies = append(nextPolicies, policy)
		}
		return applyToolAllowlist(permissions.ToolPermissions{Policies: nextPolicies}, options.AllowedTools)
	}

	policies := make([]permissions.ToolPermissionPolicy, 0, len(parent.Policies)+len(excluded)+1)
	for _, policy := range parent.Policies {
		if policy.Tool == "*" {
			// 排除项必须在通配符之前：检查器取第一条匹配策略，
			// 先写通配符会遮蔽后面的所有排除项，子级仍会保留写工具。
			for name := range excluded {
				policies = append(policies, permissions.ToolPermissionPolicy{Tool: name, Permission: permissions.PermissionExclude})
			}
			permission := permissions.PermissionAllow
			if policy.Permission == permissions.PermissionExclude {
				permission = permissions.PermissionExclude
			}
			policies = append(policies, permissions.ToolPermissionPolicy{Tool: "*", Permission: permission})
			continue
		}
		isExcluded := false
		for pattern := range excluded {
			if toolPatternMatches(policy.Tool, pattern) {
				isExcluded = true
				break
			}
		}
		if isExcluded {
			policies = append(policies, permissions.ToolPermissionPolicy{Tool: policy.Tool, Permission: permissions.PermissionExclude})
			continue
		}
		if policy.Permission == permissions.PermissionAsk {
			policy.Permission = permissions.PermissionExclude
		}
		policies = append(policies, policy)
	}
	return applyToolAllowlist(permissions.ToolPermissions{Policies: policies}, options.AllowedTools)
}

// ChildContextOverrides 是创建子上下文的覆盖项。
type ChildContextOverrides struct {
	ID              string
	DelegationDepth int
	SystemMessage   string
	AbortSignal     context.Context
	Restriction     *SubagentRestriction
	DeniedTools     []string
	AllowedTools    []string
	PermissionMode  *permissions.PermissionMode
	RealmID         *RealmID
	WorkspaceRoot   *string
}

// CreateChildContext 从父上下文派生一个子运行上下文。
func CreateChildContext(parent *AgentRunContext, overrides ChildContextOverrides) *AgentRunContext {
	restriction := overrides.Restriction
	mode := parent.Mode
	if overrides.PermissionMode != nil {
		mode = *overrides.PermissionMode
	}
	basePermissions := parent.Permissions
	if mode != parent.Mode {
		basePermissions = policiesForMode(mode)
	}
	restrictionNotice := ""
	if restriction != nil {
		switch *restriction {
		case RestrictionReadonly:
			restrictionNotice = READONLY_SUBAGENT_NOTICE
		case RestrictionNoWrites:
			restrictionNotice = NO_WRITE_SUBAGENT_NOTICE
		}
	}
	deniedNotice := ""
	if len(overrides.DeniedTools) > 0 {
		deniedNotice = "These tools are not available to you: " + strings.Join(overrides.DeniedTools, ", ") + "."
	}
	parts := make([]string, 0, 2)
	if restrictionNotice != "" {
		parts = append(parts, restrictionNotice)
	}
	if deniedNotice != "" {
		parts = append(parts, deniedNotice)
	}
	notice := strings.Join(parts, "\n\n")
	systemMessage := overrides.SystemMessage
	if notice != "" {
		systemMessage = overrides.SystemMessage + "\n\n" + notice
	}
	abortSignal := overrides.AbortSignal
	if abortSignal == nil {
		abortSignal = parent.AbortSignal
	}
	realmID := overrides.RealmID
	if realmID == nil {
		realmID = parent.RealmID
	}
	workspaceRoot := overrides.WorkspaceRoot
	if workspaceRoot == nil {
		workspaceRoot = parent.WorkspaceRoot
	}
	return &AgentRunContext{
		ID:              overrides.ID,
		ParentContext:   parent,
		DelegationDepth: overrides.DelegationDepth,
		SystemMessage:   systemMessage,
		Permissions: NarrowPermissions(basePermissions, NarrowPermissionsOptions{
			Restriction:  restriction,
			DeniedTools:  overrides.DeniedTools,
			AllowedTools: overrides.AllowedTools,
		}),
		Mode:          mode,
		AbortSignal:   abortSignal,
		Advertise:     parent.Advertise,
		RealmID:       realmID,
		WorkspaceRoot: workspaceRoot,
	}
}

// 运行期 Realm 作用域：Go 用 context 代替 TS 的 AsyncLocalStorage。
type realmScopeKey struct{}

// RunInRealmScope 在 ctx 上标记当前 realm 执行 task。
func RunInRealmScope(ctx context.Context, realmID RealmID, task func(context.Context)) {
	if ctx == nil {
		ctx = context.Background()
	}
	task(context.WithValue(ctx, realmScopeKey{}, realmID))
}

// CurrentRealm 返回 ctx 上记录的 realm，没有则返回 RootRealm。
func CurrentRealm(ctx context.Context) RealmID {
	if ctx != nil {
		if value, ok := ctx.Value(realmScopeKey{}).(RealmID); ok && value != "" {
			return value
		}
	}
	return RootRealm
}
