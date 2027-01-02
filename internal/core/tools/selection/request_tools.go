// 每次请求应公开的工具列表：可用性 → 权限表 → 延后决策。
// “模型能看到什么”属于工具层问题，引擎只需索取答案。
// 来源：core/tools/selection/requestTools.ts
package selection

import (
	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/permissions"
	"github.com/linanwanttodo/TNT/internal/core/tools"
)

// EnginePermissionState 是引擎当前权限状态快照（07.3 engine/context 与 09.1
// toolPermissions 落盘后由接线注入）。未注入时用空策略表与 default 模式。
type EnginePermissionState struct {
	Permissions permissions.ToolPermissions
	Mode        permissions.PermissionMode
}

// EnginePermissionStateProvider 返回引擎的权限状态快照。
var EnginePermissionStateProvider func() EnginePermissionState

// EngineContextWindowProvider 返回当前模型上下文窗口；<= 0 表示未知，
// 与 TS 一样回落到默认窗口。
var EngineContextWindowProvider func() int

// SessionFullModeProvider 报告当前会话是否开启全量模式。
var SessionFullModeProvider func() bool

// SessionFullModeEnabled 读取当前会话的全量模式标志。
func SessionFullModeEnabled() bool {
	return SessionFullModeProvider != nil && SessionFullModeProvider()
}

// CheckToolPermissionFn 判断一个工具调用是否放行（09.1 toolPermissionChecker
// 落盘后注入）；nil 时保守按 allow 处理。
var CheckToolPermissionFn func(call permissions.ToolCallRequest, perms permissions.ToolPermissions) permissions.PermissionCheckResult

// GetRequestTools 计算一次请求应公开的工具（OpenAI ChatCompletionTool 形态）。
// permissions 为 nil 时用进程级策略；advertise 为 nil 时按本次运行的视图宣告。
func GetRequestTools(
	isHeadless bool,
	perm *permissions.ToolPermissions,
	canDelegate bool,
	advertise *permissions.AdvertiseBasis,
) []core.Tool {
	return GetRequestToolsForMode(isHeadless, perm, canDelegate, advertise, false, false)
}

// GetRequestToolsTiered 与 GetRequestTools 相同，但允许大任务调用方请求工程工具面。
func GetRequestToolsTiered(
	isHeadless bool,
	perm *permissions.ToolPermissions,
	canDelegate bool,
	advertise *permissions.AdvertiseBasis,
	largeTask bool,
) []core.Tool {
	return GetRequestToolsForMode(isHeadless, perm, canDelegate, advertise, largeTask, false)
}

// GetRequestToolsForMode 按任务档位选择工具面：常规核心集、大任务工程集或全量模式。
func GetRequestToolsForMode(
	isHeadless bool,
	perm *permissions.ToolPermissions,
	canDelegate bool,
	advertise *permissions.AdvertiseBasis,
	largeTask bool,
	fullMode bool,
) []core.Tool {
	state := EnginePermissionState{Permissions: permissions.ToolPermissions{}, Mode: permissions.PermissionModeDefault}
	if EnginePermissionStateProvider != nil {
		state = EnginePermissionStateProvider()
	}

	var wireBasis permissions.AdvertiseBasis
	if advertise != nil {
		wireBasis = *advertise
	} else {
		effective := state.Permissions
		if perm != nil {
			effective = *perm
		}
		wireBasis = permissions.AdvertiseBasis{
			Permissions: effective,
			IsHeadless:  isHeadless,
			Mode:        state.Mode,
		}
	}

	var available []tools.Tool
	if AvailableToolsProvider != nil {
		available = AvailableToolsProvider(wireBasis.IsHeadless, canDelegate)
	}
	availableTools := WithoutDelegationTools(available, canDelegate)

	allowedTools := make([]tools.Tool, 0, len(availableTools))
	// auto 模式下由分类器回答询问，headless 运行也必须看到这些工具，
	// 否则模型无工具可调。
	autoModeActive := wireBasis.Mode == permissions.PermissionModeAuto
	for _, tool := range availableTools {
		result := permissions.PermissionCheckResult{Permission: permissions.PermissionAllow}
		if CheckToolPermissionFn != nil {
			readonly := tool.Readonly
			info := &permissions.PermissionToolInfo{Readonly: &readonly}
			if tool.EvaluateToolCallPolicy != nil {
				policyFn := tool.EvaluateToolCallPolicy
				info.EvaluateToolCallPolicy = func(basePolicy permissions.ToolPolicyVerdict, args map[string]any) permissions.ToolPolicyVerdict {
					verdict, _ := policyFn(string(basePolicy), args).(string)
					return permissions.ToolPolicyVerdict(verdict)
				}
			}
			result = CheckToolPermissionFn(
				permissions.ToolCallRequest{Name: tool.Name, Arguments: map[string]any{}, Tool: info},
				wireBasis.Permissions,
			)
		}
		if result.Permission == permissions.PermissionAllow ||
			(result.Permission == permissions.PermissionAsk && (!wireBasis.IsHeadless || autoModeActive)) {
			allowedTools = append(allowedTools, tool)
		}
	}

	var contextWindow *int
	if EngineContextWindowProvider != nil {
		if limit := EngineContextWindowProvider(); limit > 0 {
			contextWindow = &limit
		}
	}

	deferralOptions := DeferralOptions{ContextWindow: contextWindow, LargeTask: largeTask, FullMode: fullMode}
	selected := SelectRequestTools(allowedTools, deferralOptions)
	deferred := DeferredForRequest(allowedTools, deferralOptions)
	catalog := ""
	if len(deferred) > 0 {
		catalog = BuildDeferredIndex(deferred)
	}

	converted := make([]core.Tool, 0, len(selected))
	for _, tool := range selected {
		if tool.Name == ToolSearchName && catalog != "" {
			tool.Description = tool.Description + "\n\nDeferred tools (schemas withheld; call ToolSearch with an empty query for signatures, or pass select:<name>): " + catalog
		}
		converted = append(converted, convertToolToChatCompletionTool(tool))
	}
	return converted
}

// shortcut: core/tools/executeToolCall.tsx（11.2）未落盘，这里按同构字段做最小转换；
// 11.2 落盘后改为调用其 convertToolToChatCompletionTool。
func convertToolToChatCompletionTool(tool tools.Tool) core.Tool {
	parameters := make(map[string]any)
	if tool.Parameters.Type != "" {
		parameters["type"] = tool.Parameters.Type
	}
	if len(tool.Parameters.Required) > 0 {
		parameters["required"] = tool.Parameters.Required
	}
	if len(tool.Parameters.Properties) > 0 {
		properties := make(map[string]any, len(tool.Parameters.Properties))
		for name, schema := range tool.Parameters.Properties {
			entry := map[string]any{"type": schema.Type}
			if schema.Description != "" {
				entry["description"] = schema.Description
			}
			if len(schema.Enum) > 0 {
				entry["enum"] = schema.Enum
			}
			if len(schema.Properties) > 0 {
				nested := make(map[string]any, len(schema.Properties))
				for nestedName, nestedSchema := range schema.Properties {
					nested[nestedName] = map[string]any{"type": nestedSchema.Type, "description": nestedSchema.Description}
				}
				entry["properties"] = nested
			}
			if schema.Items != nil {
				items := map[string]any{"type": schema.Items.Type}
				if len(schema.Items.Properties) > 0 {
					nested := make(map[string]any, len(schema.Items.Properties))
					for nestedName, nestedSchema := range schema.Items.Properties {
						nested[nestedName] = map[string]any{"type": nestedSchema.Type, "description": nestedSchema.Description}
					}
					items["properties"] = nested
				}
				if len(schema.Items.Required) > 0 {
					items["required"] = schema.Items.Required
				}
				entry["items"] = items
			}
			if schema.MaxItems != nil {
				entry["maxItems"] = *schema.MaxItems
			}
			properties[name] = entry
		}
		parameters["properties"] = properties
	}
	return core.Tool{
		Type: "function",
		Function: core.ToolFunction{
			Name:        tool.Name,
			Description: tool.Description,
			Parameters:  parameters,
		},
		DisplayTitle: tool.DisplayName,
		Readonly:     tool.Readonly,
		Group:        tools.BuiltInGroupName,
	}
}
