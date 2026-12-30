// 压缩与引擎的唯一衔接点：把摘要请求交给流式引擎，并通过角色模型路由选择摘要器。
//
// 来源：core/stream/summarizeWithEngine.ts
package stream

import (
	"context"

	"github.com/linanwanttodo/TNT/internal/core/compaction"
	"github.com/linanwanttodo/TNT/internal/core/engine"
	"github.com/linanwanttodo/TNT/internal/core/utils"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

// SummaryRoleModel 是摘要器使用的模型与 API。
type SummaryRoleModel struct {
	Model  schemas.ModelConfig
	LlmApi apis.BaseLlmApi
}

// ResolveRoleModelForSummary 按角色查找模型（对应 core/services/modelRouting.ts）。
// shortcut: core/services/ModelService（batch 06 services 子批次）未落盘前回退到请求给定的模型。
var ResolveRoleModelForSummary = func(role string, fallback SummaryRoleModel, getModelState func() *engine.ModelState) SummaryRoleModel {
	return fallback
}

func modelConfigFromUtils(model utils.ModelConfig) schemas.ModelConfig {
	out := schemas.ModelConfig{
		Name:     model.Name,
		Model:    model.Model,
		Provider: model.Provider,
	}
	if model.ContextLength != nil {
		value := *model.ContextLength
		out.ContextLength = &value
	}
	if model.MaxTokens != nil {
		value := *model.MaxTokens
		out.MaxTokens = &value
	}
	if model.DefaultCompletionOptions != nil {
		options := schemas.CompletionOptions{}
		if model.DefaultCompletionOptions.ContextLength != nil {
			value := *model.DefaultCompletionOptions.ContextLength
			options.ContextLength = &value
		}
		if model.DefaultCompletionOptions.MaxTokens != nil {
			value := *model.DefaultCompletionOptions.MaxTokens
			options.MaxTokens = &value
		}
		out.DefaultCompletionOptions = &options
	}
	return out
}

// SummarizeWithEngine 用流式引擎生成历史摘要，供压缩流程调用。
func SummarizeWithEngine(ctx context.Context, request compaction.SummaryRequest) (string, error) {
	runCtx := request.Context
	if runCtx == nil {
		runCtx = ctx
	}
	if runCtx == nil {
		runCtx = context.Background()
	}
	summarizer := ResolveRoleModelForSummary("summarize", SummaryRoleModel{
		Model:  modelConfigFromUtils(request.Model),
		LlmApi: request.LlmApi,
	}, func() *engine.ModelState {
		if services := streamEngineServices(runCtx); services != nil && services.Model != nil {
			state := services.Model.GetState()
			return &state
		}
		return nil
	})
	var callbacks *StreamCallbacks
	if request.Callbacks.OnContent != nil || request.Callbacks.OnContentComplete != nil {
		callbacks = &StreamCallbacks{OnContent: request.Callbacks.OnContent}
		if request.Callbacks.OnContentComplete != nil {
			complete := request.Callbacks.OnContentComplete
			callbacks.OnContentComplete = func(content string) { complete() }
		}
	}
	response, err := StreamChatResponse(runCtx, request.History, summarizer.Model, summarizer.LlmApi, runCtx, callbacks, true, nil, nil)
	if err != nil {
		return "", err
	}
	// 流式文本已经通过回调送达；一次性返回的 provider 由返回值补上。
	if response != "" {
		return response, nil
	}
	return "", nil
}
