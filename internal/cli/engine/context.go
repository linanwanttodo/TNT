// CLI 宿主侧的引擎服务作用域绑定：作用域本身在 core/engine/context.ts，
// 本模块把 CLI 的进程级服务注册为默认提供者，供没有显式作用域的调用方使用。
//
// 来源：extensions/cli/src/engine/context.ts
package engine

import (
	"context"
	"errors"

	"github.com/linanwanttodo/TNT/internal/cli/services"
	"github.com/linanwanttodo/TNT/internal/cli/stream"
	"github.com/linanwanttodo/TNT/internal/core"
	coreagent "github.com/linanwanttodo/TNT/internal/core/agent"
	"github.com/linanwanttodo/TNT/internal/core/cache"
	coreconfig "github.com/linanwanttodo/TNT/internal/core/config"
	coreengine "github.com/linanwanttodo/TNT/internal/core/engine"
	"github.com/linanwanttodo/TNT/internal/core/permissions"
	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
	"github.com/linanwanttodo/TNT/internal/core/session"
	corestream "github.com/linanwanttodo/TNT/internal/core/stream"
	"github.com/linanwanttodo/TNT/internal/core/tools"
	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/core/utils"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

// EngineServices 是核心引擎服务集合的别名（对应 TS 的 export * from core/engine/context）。
type EngineServices = coreengine.EngineServices

var defaultEngineServices *coreengine.EngineServices

func toUtilsModelConfig(model *coreconfig.ModelConfig) *utils.ModelConfig {
	if model == nil {
		return nil
	}
	out := &utils.ModelConfig{
		Name:     model.Name,
		Model:    model.Model,
		Provider: model.Provider,
	}
	if model.ContextLength != nil {
		v := float64(*model.ContextLength)
		out.ContextLength = &v
	}
	if model.MaxTokens != nil {
		v := float64(*model.MaxTokens)
		out.MaxTokens = &v
	}
	if model.DefaultCompletionOptions != nil {
		options := &utils.ModelCompletionOptions{}
		if model.DefaultCompletionOptions.ContextLength != nil {
			v := float64(*model.DefaultCompletionOptions.ContextLength)
			options.ContextLength = &v
		}
		if model.DefaultCompletionOptions.MaxTokens != nil {
			v := float64(*model.DefaultCompletionOptions.MaxTokens)
			options.MaxTokens = &v
		}
		out.DefaultCompletionOptions = options
	}
	return out
}

func convertModelState(state coreservices.ModelServiceState) coreengine.ModelState {
	// config.BaseLlmApi 是 any 占位；真正接线后一定是 apis.BaseLlmApi 实现。
	var llmAPI apis.BaseLlmApi
	if api, ok := state.LlmApi.(apis.BaseLlmApi); ok {
		llmAPI = api
	}
	return coreengine.ModelState{
		LlmAPI:    llmAPI,
		Model:     toUtilsModelConfig(state.Model),
		Assistant: state.Assistant,
	}
}

type modelPort struct{}

func (modelPort) GetState() coreengine.ModelState {
	if services.ServiceContainer != nil && services.ServiceContainer.Has(services.ServiceNames["MODEL"]) {
		result := services.ServiceContainer.GetSync(services.ServiceNames["MODEL"])
		switch state := result.Value.(type) {
		case coreservices.ModelServiceState:
			return convertModelState(state)
		case *coreservices.ModelServiceState:
			if state != nil {
				return convertModelState(*state)
			}
		}
	}
	return convertModelState(services.Services.Model.GetState())
}

type mcpPort struct{}

func (mcpPort) RunTool(ctx context.Context, name string, args map[string]any, serverName string) (any, error) {
	return services.Services.MCP.RunTool(name, args, serverName, ctx)
}

func (mcpPort) GetState() any {
	if services.ServiceContainer != nil && services.ServiceContainer.Has(services.ServiceNames["MCP"]) {
		result := services.ServiceContainer.GetSync(services.ServiceNames["MCP"])
		if result.Value != nil {
			return result.Value
		}
	}
	return services.Services.MCP.GetState()
}

// cliSessionID 依次取聊天历史保管的会话 id 与当前会话模块的 id，异常时返回空串。
func cliSessionID() (sessionID string) {
	defer func() {
		if recover() != nil {
			sessionID = ""
		}
	}()
	if history := services.Services.ChatHistory; history != nil {
		if id := history.GetSessionID(); id != "" {
			return id
		}
	}
	if id := session.GetCurrentSessionID(); id != "" {
		return id
	}
	return ""
}

// enqueueAndDrain 把消息排进 CLI 的队列并唤醒轮次运行器。
func enqueueAndDrain(message string) bool {
	queued := stream.MessageQueueInstance.EnqueueMessage(message, nil, nil)
	services.TurnRunnerInstance.StartDraining(context.Background(), nil)
	return queued
}

// chatHistoryPort 把 ChatHistoryService 适配到构建引擎时的端口签名（工具调用列表/上下文参数更宽）。
type chatHistoryPort struct {
	service *coreservices.ChatHistoryService
}

func (p chatHistoryPort) IsReady() bool { return p.service.IsInitialized() }
func (p chatHistoryPort) GetHistory() []core.ChatHistoryItem {
	return p.service.GetHistory()
}
func (p chatHistoryPort) GetHistoryForLLM(compactionIndex *int) []core.ChatHistoryItem {
	return p.service.GetHistoryForLLM(compactionIndex)
}
func (p chatHistoryPort) AddUserMessage(content core.MessageContent, contextItems ...any) core.ChatHistoryItem {
	converted := make([]core.ContextItemWithID, 0, len(contextItems))
	for _, item := range contextItems {
		switch typed := item.(type) {
		case core.ContextItemWithID:
			converted = append(converted, typed)
		case *core.ContextItemWithID:
			if typed != nil {
				converted = append(converted, *typed)
			}
		}
	}
	return p.service.AddUserMessage(content, converted)
}
func (p chatHistoryPort) AddAssistantMessage(content string, toolCalls any, usage any, reasoning string) core.ChatHistoryItem {
	var calls []any
	switch typed := toolCalls.(type) {
	case []any:
		calls = typed
	case []core.ToolCallDelta:
		for _, call := range typed {
			calls = append(calls, call)
		}
	case []core.ToolCall:
		for _, call := range typed {
			calls = append(calls, call)
		}
	}
	return p.service.AddAssistantMessage(content, calls, usage, reasoning)
}
func (p chatHistoryPort) AddToolResult(toolCallID string, result string, status string) {
	p.service.AddToolResult(toolCallID, result, status)
}
func (p chatHistoryPort) AddHistoryItem(item core.ChatHistoryItem) core.ChatHistoryItem {
	return p.service.AddHistoryItem(item)
}
func (p chatHistoryPort) SetHistory(history []core.ChatHistoryItem) { p.service.SetHistory(history) }
func (p chatHistoryPort) UpdateToolStatus(toolCallID string, status string) {
	p.service.UpdateToolStatus(toolCallID, status)
}
func (p chatHistoryPort) GetSessionID() string { return p.service.GetSessionID() }

// toolPermissionsPort 适配权限服务的返回形态。
type toolPermissionsPort struct {
	service *coreservices.ToolPermissionService
}

func (p toolPermissionsPort) IsHeadless() bool { return p.service.IsHeadless() }
func (p toolPermissionsPort) GetState() coreengine.ToolPermissionsState {
	state := p.service.GetState()
	return coreengine.ToolPermissionsState{
		Permissions: state.Permissions,
		CurrentMode: state.CurrentMode,
		IsHeadless:  state.IsHeadless,
	}
}
func (p toolPermissionsPort) GetCurrentMode() permissions.PermissionMode {
	return p.service.GetCurrentMode()
}
func (p toolPermissionsPort) RefreshFromEngine() { _ = p.service.RefreshFromEngine() }
func (p toolPermissionsPort) SwitchMode(mode permissions.PermissionMode) {
	_ = p.service.SwitchMode(mode)
}

// systemMessagePort 适配以字符串模式调用系统提示词服务的端口。
type systemMessagePort struct {
	service *coreservices.SystemMessageService
}

func (p systemMessagePort) GetSystemMessage(mode string) (string, error) {
	return p.service.GetSystemMessage(permissions.PermissionMode(mode)), nil
}
func (p systemMessagePort) GetSystemMessageSections(mode string) ([]coreengine.SystemMessageSection, error) {
	sections := p.service.GetSystemMessageSections(permissions.PermissionMode(mode))
	result := make([]coreengine.SystemMessageSection, 0, len(sections))
	for _, section := range sections {
		result = append(result, coreengine.SystemMessageSection{Name: section.Name, Text: section.Text})
	}
	return result, nil
}

// quizPort 把权限/问答服务适配成引擎的 QuizPort：把引擎问题形状转成问答服务的
// 问题/答案形状，并等待界面回答（AskQuestion 工具走这里）。
type quizPort struct{}

func (quizPort) AskQuestions(ctx context.Context, questions []coreengine.QuizQuestion, _ string, signal context.Context) (coreengine.QuizAnswer, error) {
	service := services.Services.Quiz
	if service == nil {
		return nil, errors.New("quiz service is not initialized")
	}
	converted := make([]coreservices.QuizQuestion, 0, len(questions))
	for _, question := range questions {
		converted = append(converted, coreservices.QuizQuestion{
			Question:      question.Question,
			Options:       question.Options,
			DefaultAnswer: question.DefaultOption,
			MultiSelect:   question.MultiSelect,
			FreeText:      question.AllowOther,
			Header:        question.Header,
		})
	}
	waitCtx := ctx
	if signal != nil {
		waitCtx = signal
	}
	answer, err := service.AskQuestions(converted, waitCtx)
	if err != nil {
		return nil, err
	}
	items := make([]any, 0, len(answer.Answers))
	for _, item := range answer.Answers {
		selected := make([]any, 0, len(item.Selected))
		for _, option := range item.Selected {
			selected = append(selected, option)
		}
		items = append(items, map[string]any{
			"question":       item.Question,
			"answer":         item.Answer,
			"isCustomAnswer": item.IsCustomAnswer,
			"selected":       selected,
		})
	}
	return coreengine.QuizAnswer{
		"requestId":      answer.RequestID,
		"answer":         answer.Answer,
		"isCustomAnswer": answer.IsCustomAnswer,
		"answers":        items,
	}, nil
}

func buildDefaultEngineServices() *coreengine.EngineServices {
	return &coreengine.EngineServices{
		ChatHistory:     chatHistoryPort{service: services.Services.ChatHistory},
		ToolPermissions: toolPermissionsPort{service: services.Services.ToolPermissions},
		SystemMessage:   systemMessagePort{service: services.Services.SystemMessage},
		Model:           modelPort{},
		MCP:             mcpPort{},
		Quiz:            quizPort{},
		SessionID:       cliSessionID,
		QueueMessage:    enqueueAndDrain,
	}
}

// activeModelIdentity 返回当前会话作答模型的身份；模型服务未就绪时返回 false，
// 环境块就省掉 Model 行。
func activeModelIdentity() (string, string, bool) {
	if services.ServiceContainer != nil && services.ServiceContainer.Has(services.ServiceNames["MODEL"]) {
		result := services.ServiceContainer.GetSync(services.ServiceNames["MODEL"])
		switch state := result.Value.(type) {
		case coreservices.ModelServiceState:
			if state.Model != nil {
				return state.Model.Model, state.Model.Provider, true
			}
		case *coreservices.ModelServiceState:
			if state != nil && state.Model != nil {
				return state.Model.Model, state.Model.Provider, true
			}
		}
	}
	if state := services.Services.Model.GetState(); state.Model != nil {
		return state.Model.Model, state.Model.Provider, true
	}
	return "", "", false
}

func init() {
	tools.SetSessionGoalHook = func(goal string) { session.SetSessionGoal(goal) }
	tools.GetSessionGoalHook = func() string { return session.GetSessionGoal() }
	coreutil.ModelPricingProvider = func(model string) *coreutil.TokenPrices {
		if services.Services.Model == nil {
			return nil
		}
		config := services.Services.Model.GetState().Model
		if config == nil || config.Pricing == nil {
			return nil
		}
		if model != config.Model && model != config.Name {
			return nil
		}
		return &coreutil.TokenPrices{
			Input:      config.Pricing.Input,
			Output:     config.Pricing.Output,
			CacheWrite: config.Pricing.CacheWrite,
			CacheRead:  config.Pricing.CacheRead,
		}
	}
	coreagent.SetSystemMessageHost(coreagent.SystemMessageHost{
		ActiveModelIdentity: activeModelIdentity,
		SessionFullMode:     session.GetSessionFullMode,
	})
	cache.CurrentSessionIDs = func() (string, string, bool) {
		id := cliSessionID()
		if id == "" {
			return "", "", false
		}
		return id, session.GetCurrentSession().ParentSessionID, true
	}
	coreconfig.SetCurrentPermissionStateProvider(func() (coreconfig.PermissionMode, bool) {
		state := services.Services.ToolPermissions.GetState()
		return coreconfig.PermissionMode(state.CurrentMode), state.IsHeadless
	})
	// 压缩缩减比例记入会话的分布桶（stream 不能反向依赖 session，由宿主接线）。
	corestream.TrackCompactionReductionHook = session.TrackCompactionReduction
	corestream.TrackSessionUsageHook = func(cost float64, usageValue core.Usage, requestKind string, unpriced bool, meta *corestream.SessionUsageMeta) {
		var sessionMeta *session.SessionUsageMeta
		if meta != nil {
			converted := session.SessionUsageMeta{SystemPromptRewritten: meta.SystemPromptRewritten}
			if meta.AgentType != nil {
				converted.AgentType = *meta.AgentType
			}
			if meta.SessionID != nil {
				converted.SessionID = *meta.SessionID
			}
			sessionMeta = &converted
		}
		session.TrackSessionUsage(cost, usageValue, requestKind, unpriced, sessionMeta)
	}
	corestream.NoteUnreportedRequestHook = session.NoteUnreportedRequest
	coreengine.RegisterDefaultEngineServices(func() *coreengine.EngineServices {
		if defaultEngineServices == nil {
			defaultEngineServices = buildDefaultEngineServices()
		}
		return defaultEngineServices
	})
}
