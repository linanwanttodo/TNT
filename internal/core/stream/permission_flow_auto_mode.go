// 自动模式判定：基础策略会询问的调用，先走确定性快路径（工作区边界、安全工具、
// 工作区编辑表），剩余的交给分类模型；失败绝不当作同意。
//
// 来源：core/stream/permissionFlow.autoMode.ts
package stream

import (
	"context"
	"strings"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/engine"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/permissions"
	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
)

var outsideWorkspaceToolNames = map[string]bool{
	"Read": true, "List": true, "Glob": true, "Search": true, "AstSearch": true,
	"Edit": true, "MultiEdit": true, "Write": true, "ApplyPatch": true,
	"Delete": true, "NotebookEdit": true,
}

// IsOutsideWorkspaceCall 判断调用是否越出工作区。
func IsOutsideWorkspaceCall(toolCall PreprocessedToolCall, boundary *permissions.WorkspaceBoundary) bool {
	if boundary == nil {
		boundary = permissions.DefaultWorkspaceBoundary
	}
	if !outsideWorkspaceToolNames[toolCall.Name] {
		return false
	}
	args, ok := toolCall.Arguments.(map[string]any)
	if !ok || args == nil {
		return false
	}
	for _, key := range []string{"filepath", "file_path", "dirpath", "path"} {
		value, ok := args[key].(string)
		if !ok || strings.TrimSpace(value) == "" {
			continue
		}
		if !boundary.IsWithin(value, "") {
			return true
		}
	}
	return false
}

// AutoClassifierLlmAdapter 把 deltas 适配器的 BaseLlmApi 接到权限包的分类器 LLM 端口。
type AutoClassifierLlmAdapter struct {
	LlmAPI any
}

// ChatCompletionNonStream 调用非流式对话补全并把响应拆成分类器要的形状。
func (a AutoClassifierLlmAdapter) ChatCompletionNonStream(ctx context.Context, request permissions.AutoClassifierChatRequest) (any, error) {
	return nil, errClassifierUnavailable
}

type classifierUnavailableError struct{}

func (classifierUnavailableError) Error() string { return "auto mode classifier is unavailable" }

var errClassifierUnavailable = classifierUnavailableError{}

// AutoClassifierContext 是自动模式分类器的运行上下文。
type AutoClassifierContext struct {
	LlmAPI  any
	Model   any
	History []core.ChatHistoryItem
}

// ResolveRoleModelHook 按 roles: ["classify"] 路由分类模型（services/modelRouting.ts）。
// shortcut: core/services/modelRouting（batch 06/09）未落盘，默认沿用会话模型。
var ResolveRoleModelHook = func(role string, current any, state func() any) any {
	return current
}

// ClassifyAutoActionFn 是分类器入口（core/permissions/autoModeBindings.ts 的 classifyAutoAction）。
// shortcut: apis.BaseLlmApi → permissions.AutoClassifierLlmPort 的适配待 modelRouting 落盘后接线；
// 未接线时分类器返回 unavailable，自动模式转询问用户（fail closed）。
var ClassifyAutoActionFn = func(ctx permissions.AutoClassifierContext) permissions.AutoClassifierVerdict {
	return permissions.AutoClassifierVerdict{
		Outcome: "unavailable",
		Reason:  "The auto mode classifier is unavailable.",
	}
}

type autoDecision struct {
	kind   string // "allow" | "deny" | "prompt"
	reason string
}

func historyForClassifier(history []core.ChatHistoryItem) []permissions.AutoClassifierHistoryItem {
	items := make([]permissions.AutoClassifierHistoryItem, 0, len(history))
	for _, item := range history {
		role := item.Message.Role
		text := ""
		if content, ok := item.Message.Content.(string); ok {
			text = content
		} else if content, ok := item.Message.Content.([]core.MessagePart); ok {
			var b strings.Builder
			for _, part := range content {
				if part.Type == "text" {
					b.WriteString(part.Text)
				}
			}
			text = b.String()
		}
		message := map[string]any{"role": role, "content": text}
		if len(item.Message.ToolCalls) > 0 {
			calls := make([]any, 0, len(item.Message.ToolCalls))
			for _, call := range item.Message.ToolCalls {
				name := ""
				arguments := ""
				if call.Function != nil {
					name = call.Function.Name
					arguments = call.Function.Arguments
				}
				calls = append(calls, map[string]any{
					"function": map[string]any{"name": name, "arguments": arguments},
				})
			}
			message["toolCalls"] = calls
		}
		items = append(items, permissions.AutoClassifierHistoryItem{Message: message})
	}
	return items
}

// resolveAutoModeDecision 按参考实现顺序判定：工作区边界 → 安全工具 → 编辑表 → 熔断 → 分类模型。
func resolveAutoModeDecision(
	ctx context.Context,
	toolCall PreprocessedToolCall,
	autoContext *AutoContext,
	permEngine PermissionEngine,
	signal context.Context,
) autoDecision {
	var boundary *permissions.WorkspaceBoundary
	if permEngine != nil {
		boundary = permEngine.Boundary()
	}
	if IsOutsideWorkspaceCall(toolCall, boundary) {
		return autoDecision{
			kind:   "prompt",
			reason: "This call reaches outside the workspace, so auto mode needs an explicit decision from you.",
		}
	}

	if _, ok := permissions.AutoSafeTools[toolCall.Name]; ok {
		return autoDecision{kind: "allow"}
	}

	arguments := toolCallArguments(toolCall)
	// 工作区编辑表已允许的动作无需任何分类器调用。
	workspaceEditCheck := permissions.CheckToolPermissionCLI(permissions.ToolCallRequest{
		Name:      toolCall.Name,
		Arguments: arguments,
	}, permissions.ToolPermissions{Policies: permissions.AcceptEditsModePolicies})
	if workspaceEditCheck.Permission == permissions.PermissionAllow {
		return autoDecision{kind: "allow"}
	}

	if permEngine != nil {
		if permEngine.DenialTracker() != nil && permEngine.DenialTracker().ShouldPrompt() {
			return autoDecision{kind: "prompt", reason: i18n.T("auto.fallback", nil)}
		}
	} else if permissions.AutoModeShouldPrompt() {
		return autoDecision{kind: "prompt", reason: i18n.T("auto.fallback", nil)}
	}

	var llmAPI, model any
	var history []core.ChatHistoryItem
	if autoContext != nil {
		llmAPI = autoContext.LlmAPI
		model = autoContext.Model
		history = autoContext.History
	}
	if llmAPI == nil || model == nil {
		if services, ok := engine.TryEngineServices(ctx); ok && services.Model != nil {
			state := services.Model.GetState()
			if llmAPI == nil {
				llmAPI = state.LlmAPI
			}
			if model == nil {
				model = state.Model
			}
		}
	}
	if llmAPI == nil || model == nil {
		return autoDecision{kind: "prompt", reason: i18n.T("auto.unavailable", nil)}
	}
	if history == nil {
		if services, ok := engine.TryEngineServices(ctx); ok && services.ChatHistory != nil {
			history = services.ChatHistory.GetHistory()
		} else {
			history = []core.ChatHistoryItem{}
		}
	}

	routed := ResolveRoleModelHook("classify", map[string]any{"model": model, "llmApi": llmAPI}, func() any {
		if services, ok := engine.TryEngineServices(ctx); ok && services.Model != nil {
			return services.Model.GetState()
		}
		return nil
	})
	routedModel := model
	routedLLM := llmAPI
	if routedMap, ok := routed.(map[string]any); ok {
		if v, ok := routedMap["model"]; ok {
			routedModel = v
		}
		if v, ok := routedMap["llmApi"]; ok {
			routedLLM = v
		}
	}

	classifyCtx := signal
	if classifyCtx == nil {
		classifyCtx = ctx
	}
	classifyCtx, cancel := context.WithTimeout(classifyCtx, 30*time.Second)
	defer cancel()

	modelName := ""
	switch m := routedModel.(type) {
	case string:
		modelName = m
	default:
		_ = m
	}

	verdict := ClassifyAutoActionFn(permissions.AutoClassifierContext{
		AutoClassifierPromptInput: permissions.AutoClassifierPromptInput{
			ToolName:    toolCall.Name,
			ToolArgs:    toolCall.Arguments,
			History:     historyForClassifier(history),
			ActionIndex: len(history),
		},
		LlmApi: AutoClassifierLlmAdapter{LlmAPI: routedLLM},
		Model:  permissions.AutoClassifierModel{Model: modelName},
		Signal: classifyCtx,
	})

	coreutil.SessionLog.Info("Auto mode decision", map[string]any{
		"tool":    toolCall.Name,
		"outcome": verdict.Outcome,
		"reason":  verdict.Reason,
	})

	switch verdict.Outcome {
	case "allow":
		return autoDecision{kind: "allow"}
	case "block":
		return autoDecision{kind: "deny", reason: verdict.Reason}
	default:
		return autoDecision{kind: "prompt", reason: i18n.T("auto.unavailable", nil)}
	}
}

func noteAutoSuccessFor(permEngine PermissionEngine) {
	if permEngine != nil && permEngine.DenialTracker() != nil {
		permEngine.DenialTracker().NoteSuccess()
		return
	}
	permissions.NoteAutoSuccess()
}

func noteAutoDenialFor(permEngine PermissionEngine) {
	if permEngine != nil && permEngine.DenialTracker() != nil {
		permEngine.DenialTracker().NoteDenial()
		return
	}
	permissions.NoteAutoDenial()
}

// AutoModeVerdict 返回自动模式对一次 ask 判定的结论；nil 表示交回询问用户。
func AutoModeVerdict(
	ctx context.Context,
	toolCall PreprocessedToolCall,
	autoContext *AutoContext,
	permEngine PermissionEngine,
	isHeadless bool,
	signal context.Context,
) *PermissionApprovalResult {
	autoDecision := resolveAutoModeDecision(ctx, toolCall, autoContext, permEngine, signal)
	if autoDecision.kind == "allow" {
		noteAutoSuccessFor(permEngine)
		return &PermissionApprovalResult{Approved: true}
	}
	if autoDecision.kind == "deny" {
		noteAutoDenialFor(permEngine)
		message := i18n.T("auto.denied", map[string]any{"reason": autoDecision.reason})
		return &PermissionApprovalResult{
			Approved:     false,
			DenialReason: "policy",
			Message:      &message,
			Code:         permissions.RefusalUnattended,
		}
	}
	// "prompt"：熔断触发或分类器不可用。headless 无人可问，fail closed。
	if isHeadless {
		noteAutoDenialFor(permEngine)
		message := i18n.T("auto.denied", map[string]any{"reason": autoDecision.reason})
		return &PermissionApprovalResult{
			Approved:     false,
			DenialReason: "policy",
			Message:      &message,
			Code:         permissions.RefusalUnattended,
		}
	}
	return nil
}
