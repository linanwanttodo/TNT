// 文件用途：Advisor 工具：让复审模型通读当前会话并指出问题；
// 包含复审模型选择（session/model/agent 模式）与回退说明文案。
//
// 来源：core/tools/advisor.ts
package tools

import (
	"context"
	"fmt"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/advisor"
	"github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/engine"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

// AdvisorReviewerFallback 说明请求的复审模型为何未被采用。
type AdvisorReviewerFallback = string

const advisorReviewerFallbackUnavailable AdvisorReviewerFallback = "reviewer-unavailable"

// AdvisorReviewer 是选定的复审模型。
type AdvisorReviewer struct {
	LlmAPI     apis.BaseLlmApi
	Model      config.ModelConfig
	Separate   bool
	Configured bool
	Source     string
	Fallback   AdvisorReviewerFallback
	Requested  string
	Mode       string
	Available  []string
}

// AdvisorModelState 是解析复审模型所需的会话模型状态。
type AdvisorModelState struct {
	LlmAPI    apis.BaseLlmApi
	Model     *config.ModelConfig
	Assistant *config.AssistantUnrolled
}

// AdvisorReviewerOptions 是复审模型选择的选项。
type AdvisorReviewerOptions struct {
	Settings   *advisor.AdvisorSettings
	AgentModel string
}

// ResolveAdvisorReviewer 根据 advisor 设置挑选本会话的复审模型。
func ResolveAdvisorReviewer(state *AdvisorModelState, options AdvisorReviewerOptions) *AdvisorReviewer {
	if state == nil {
		return nil
	}
	var configuredModels []*config.ModelConfig
	if state.Assistant != nil {
		for i := range state.Assistant.Models {
			configuredModels = append(configuredModels, &state.Assistant.Models[i])
		}
	}
	selection := advisor.SelectAdvisorModel(advisor.AdvisorSelectionInput{
		SessionModel:     state.Model,
		ConfiguredModels: configuredModels,
		Settings:         options.Settings,
		AgentModel:       options.AgentModel,
	})
	if selection == nil {
		return nil
	}
	failedToBuild := selection.Separate
	fallback := selection.Fallback
	if failedToBuild {
		fallback = advisorReviewerFallbackUnavailable
	}
	requested := selection.Requested
	if failedToBuild && selection.Model != nil {
		requested = selection.Model.Name
		if requested == "" {
			requested = selection.Model.Model
		}
	}
	var available []string
	if fallback != "" {
		available = advisor.ConfiguredReviewerNames(configuredModels)
	}
	mode := ""
	if options.Settings != nil {
		mode = options.Settings.Mode
	}

	if selection.Separate && selection.Model != nil {
		llmApis, _ := config.CreateLlmApi(*selection.Model).(apis.BaseLlmApi)
		if llmApis != nil {
			reviewer := &AdvisorReviewer{
				LlmAPI:     llmApis,
				Model:      *selection.Model,
				Separate:   true,
				Configured: selection.Source != "session",
				Source:     selection.Source,
				Mode:       mode,
			}
			if selection.Fallback != "" {
				reviewer.Fallback = selection.Fallback
			}
			if selection.Requested != "" {
				reviewer.Requested = selection.Requested
			}
			return reviewer
		}
	}

	if state.LlmAPI != nil && state.Model != nil {
		reviewer := &AdvisorReviewer{
			LlmAPI:     state.LlmAPI,
			Model:      *state.Model,
			Separate:   false,
			Configured: !failedToBuild && selection.Source != "session" && fallback == "",
			Mode:       mode,
		}
		if fallback != "" {
			reviewer.Source = "session"
			reviewer.Fallback = fallback
		} else {
			reviewer.Source = selection.Source
		}
		if requested != "" {
			reviewer.Requested = requested
		}
		if len(available) > 0 {
			reviewer.Available = available
		}
		return reviewer
	}
	return nil
}

const (
	advisorNoReviewer    = "The advisor did not run: no reviewer model is available in this session."
	advisorNoUsableReply = "The advisor did not return a usable review. Carry on without it."
)

func advisorFallbackNotice(reviewer *AdvisorReviewer) string {
	names := reviewer.Available
	list := " No models are configured."
	if len(names) > 0 {
		list = fmt.Sprintf(" Configured models: %s.", strings.Join(names, ", "))
	}
	switch reviewer.Fallback {
	case "agent-model-missing":
		if reviewer.Requested != "" {
			return fmt.Sprintf("The model the advisor call named (%s) is not configured, so the session model reviewed this work instead.%s", reviewer.Requested, list)
		}
		return fmt.Sprintf("The advisor call named no configured model, so the session model reviewed this work instead.%s", list)
	case "model-missing":
		if reviewer.Requested != "" {
			return fmt.Sprintf("The reviewer model set in settings (%s) is not configured, so the session model reviewed this work instead.%s", reviewer.Requested, list)
		}
		return fmt.Sprintf("No reviewer model is named in settings, so the session model reviewed this work instead.%s", list)
	case "reviewer-unavailable":
		if reviewer.Requested != "" {
			return fmt.Sprintf("The configured reviewer model (%s) could not be initialized, so the session model reviewed this work instead.%s", reviewer.Requested, list)
		}
		return fmt.Sprintf("The configured reviewer model could not be initialized, so the session model reviewed this work instead.%s", list)
	}
	return ""
}

func advisorSelfReviewNotice(reviewer *AdvisorReviewer) string {
	if fallback := advisorFallbackNotice(reviewer); fallback != "" {
		return "\n\n(" + fallback + ")"
	}
	if reviewer.Separate {
		return ""
	}
	if reviewer.Mode == "session" {
		return "\n\n(The advisor is set to follow the session model, so this review came from the session model itself.)"
	}
	if reviewer.Mode == "model" || reviewer.Mode == "agent" {
		return "\n\n(The chosen reviewer is the session model, so this review came from the session model itself.)"
	}
	return "\n\n(No second model was configured for the advisor role, so this review came from the session model itself.)"
}

func advisorNothingToSay(reviewer *AdvisorReviewer) string {
	if reviewer.Separate {
		return "The reviewer found nothing worth flagging."
	}
	if fallback := advisorFallbackNotice(reviewer); fallback != "" {
		return fallback + " It found nothing worth flagging."
	}
	if reviewer.Mode == "session" {
		return "The advisor is set to follow the session model, so the session model reviewed its own work and found nothing worth flagging."
	}
	if reviewer.Mode == "model" || reviewer.Mode == "agent" {
		return "The chosen reviewer is the session model, so the session model reviewed its own work and found nothing worth flagging."
	}
	if reviewer.Configured {
		return "The advisor role points at the session's own model, so the session model reviewed its own work and found nothing worth flagging. Configure a different model with roles: [advisor] for a second opinion."
	}
	return "No advisor model is configured, so the session model reviewed its own work and found nothing worth flagging. Configure a model with roles: [advisor] for a second opinion."
}

// advisorBaseLlmAdapter 把 apis.BaseLlmApi 适配为 advisor.AdvisorLlmPort。
type advisorBaseLlmAdapter struct {
	api apis.BaseLlmApi
}

func (a advisorBaseLlmAdapter) ChatCompletionNonStream(ctx context.Context, request advisor.AdvisorChatRequest) (any, error) {
	messages := make([]apis.ChatCompletionMessageParam, 0, len(request.Messages))
	for _, message := range request.Messages {
		messages = append(messages, apis.ChatCompletionMessageParam{
			Role:    message.Role,
			Content: message.Content,
		})
	}
	maxTokens := request.MaxTokens
	return a.api.ChatCompletionNonStream(ctx, apis.ChatCompletionCreateParams{
		Model:     request.Model,
		Messages:  messages,
		MaxTokens: &maxTokens,
		Stream:    request.Stream,
	})
}

func advisorSettingsFromValue(value any) *advisor.AdvisorSettings {
	switch v := value.(type) {
	case *advisor.AdvisorSettings:
		return v
	case advisor.AdvisorSettings:
		copied := v
		return &copied
	case map[string]any:
		settings := &advisor.AdvisorSettings{}
		if mode, ok := v["mode"].(string); ok {
			settings.Mode = mode
		}
		if model, ok := v["model"].(string); ok {
			settings.Model = model
		}
		return settings
	}
	return nil
}

// advisorStateFromEngine 把引擎模型服务状态转为 advisor 的模型状态。
func advisorStateFromEngine(state engine.ModelState) *AdvisorModelState {
	result := &AdvisorModelState{LlmAPI: state.LlmAPI}
	if state.Model != nil {
		result.Model = &config.ModelConfig{
			Name:     state.Model.Name,
			Model:    state.Model.Model,
			Provider: state.Model.Provider,
		}
	}
	if assistant, ok := state.Assistant.(*config.AssistantUnrolled); ok {
		result.Assistant = assistant
	}
	return result
}

func advisorEngineSessionID(services *engine.EngineServices) string {
	if services == nil {
		return ""
	}
	if services.Session != nil {
		if id := services.Session.SessionID(); id != "" {
			return id
		}
	}
	if services.SessionID != nil {
		if id := services.SessionID(); id != "" {
			return id
		}
	}
	if services.ChatHistory != nil {
		return services.ChatHistory.GetSessionID()
	}
	return ""
}

// AdvisorTool 是 Advisor 工具定义。
var AdvisorTool = &Tool{
	Name:        "Advisor",
	DisplayName: "Advisor",
	Description: "Ask a reviewer model to read the conversation so far and tell you what it sees: a wrong code path, a missing constraint, a check that was claimed but never run, or an approach worth changing before it is finished. Use it before you call the work done, and before you commit to a direction you have not verified. The reviewer cannot change anything; its answer is advice to weigh, not orders. An empty answer means the reviewer found nothing worth saying, not that it failed.",
	Parameters: ToolParametersSchema{
		Type: "object",
		Properties: map[string]ParameterSchema{
			"focus": {
				Type:        "string",
				Description: "What to look at, in your own words. Optional: without it the reviewer reads the whole conversation and picks what matters.",
			},
			"model": {
				Type:        "string",
				Description: "The reviewer model to use by its configured name. Optional and only used when the advisor settings let this agent pick the reviewer; an unknown name falls back to the session model and the result lists the configured models.",
			},
		},
	},
	Readonly:      true,
	IsBuiltIn:     true,
	Interruptible: ToolInterruptibilitySignal,
	Run: func(args map[string]any, runCtx *ToolRunContext) (ToolRunResult, error) {
		ctx := context.Background()
		if runCtx != nil && runCtx.Signal != nil {
			ctx = runCtx.Signal
		}
		services, ok := engine.TryEngineServices(ctx)
		if !ok || services == nil {
			return advisorNoReviewer, nil
		}
		var settings *advisor.AdvisorSettings
		if services.AdvisorSettings != nil {
			settings = advisorSettingsFromValue(services.AdvisorSettings())
		}
		var modelState *AdvisorModelState
		if services.Model != nil {
			modelState = advisorStateFromEngine(services.Model.GetState())
		}
		focus, _ := args["focus"].(string)
		agentModel, _ := args["model"].(string)
		reviewer := ResolveAdvisorReviewer(modelState, AdvisorReviewerOptions{Settings: settings, AgentModel: agentModel})
		if reviewer == nil {
			return advisorNoReviewer, nil
		}
		var history []core.ChatHistoryItem
		if services.ChatHistory != nil {
			history = services.ChatHistory.GetHistory()
		}
		task := strings.TrimSpace(focus)
		if task == "" {
			task = advisor.LastUserTask(history)
		}
		sessionID := advisorEngineSessionID(services)
		result := advisor.RunAdvisorReview(ctx, advisor.AdvisorReviewInput{
			LlmAPI:    advisorBaseLlmAdapter{api: reviewer.LlmAPI},
			Model:     reviewer.Model.Model,
			History:   history,
			Task:      task,
			Delivered: advisor.DeliveredNotes(sessionID),
		})
		if err := ThrowIfAborted(ctx); err != nil {
			return nil, err
		}
		if result.Reason == "unavailable" || result.Reason == "noUsableAnswer" {
			return advisorNoUsableReply, nil
		}
		if len(result.Notes) == 0 {
			return advisorNothingToSay(reviewer), nil
		}
		advisor.RememberDeliveredNotes(sessionID, result.Notes)
		return result.Text + advisorSelfReviewNotice(reviewer), nil
	},
}
