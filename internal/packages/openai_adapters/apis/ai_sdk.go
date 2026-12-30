// Package apis 移植 openai-adapters 的各家 LLM 适配器与提示缓存策略。
//
// 本文件：AI SDK 适配器——按 "<provider>/<model>" 形式分派到对应 provider 适配器。
// Go 端没有 Vercel AI SDK，改为委托到已移植的各家适配器，对外行为保持一致。
// 来源：packages/openai-adapters/src/apis/AiSdk.ts
package apis

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// AiSdkConfig 与 OpenAIConfig 一致；Model 形如 "openai/gpt-4o"。
type AiSdkConfig = LlmConfig

// aiSdkProviders 是支持的分派前缀（保持与 TS PROVIDER_MAP 相同的键顺序）。
var aiSdkProviders = []string{"openai", "anthropic", "google", "xai", "deepseek", "openrouter", "clawrouter"}

// AiSdkApi 实现 BaseLlmApi：解析 provider/model 后委托给具体适配器。
type AiSdkApi struct {
	Config     AiSdkConfig
	ProviderID string
	ModelID    string
	delegate   BaseLlmApi
}

// NewAiSdkApi 构造 AI SDK 适配器；缺少 model 时按 TS 报错。
func NewAiSdkApi(config AiSdkConfig) (*AiSdkApi, error) {
	if config.Model == "" {
		return nil, errors.New("AI SDK provider requires a model in the format '<provider>/<model>' (e.g., 'openai/gpt-4o')")
	}
	parts := strings.SplitN(config.Model, "/", 2)
	api := &AiSdkApi{Config: config, ProviderID: parts[0]}
	if len(parts) > 1 {
		api.ModelID = parts[1]
	}
	if _, err := api.initializeProvider(); err != nil {
		return nil, err
	}
	return api, nil
}

// initializeProvider 按 provider 构造底层适配器（幂等）。
func (a *AiSdkApi) initializeProvider() (BaseLlmApi, error) {
	if a.delegate != nil {
		return a.delegate, nil
	}
	sub := a.Config
	sub.Provider = a.ProviderID
	delegateBase := func(defaultBase string) BaseLlmApi {
		if sub.APIBase == "" {
			sub.APIBase = defaultBase
		}
		return NewOpenAIApi(sub)
	}
	switch a.ProviderID {
	case "openai":
		a.delegate = delegateBase("")
	case "anthropic":
		a.delegate = NewAnthropicApi(AnthropicConfig{LlmConfig: sub})
	case "google":
		a.delegate = NewGeminiApi(sub)
	case "xai":
		a.delegate = delegateBase("https://api.x.ai/v1/")
	case "deepseek":
		a.delegate = delegateBase("https://api.deepseek.com/v1/")
	case "openrouter":
		a.delegate = delegateBase("https://openrouter.ai/api/v1/")
	case "clawrouter":
		a.delegate = delegateBase("http://localhost:1337/v1/")
	default:
		return nil, fmt.Errorf("Unknown AI SDK provider: %q. Supported providers: %s. "+
			"To use a different provider, install the @ai-sdk/* package and add it to the provider map.",
			a.ProviderID, strings.Join(aiSdkProviders, ", "))
	}
	return a.delegate, nil
}

func (a *AiSdkApi) resolveModel(bodyModel string) string {
	if a.ModelID != "" {
		return a.ModelID
	}
	return bodyModel
}

// ChatCompletionNonStream 非流式对话补全，委托给具体适配器。
func (a *AiSdkApi) ChatCompletionNonStream(ctx context.Context, body ChatCompletionCreateParams) (*ChatCompletion, error) {
	delegate, err := a.initializeProvider()
	if err != nil {
		return nil, err
	}
	body.Model = a.resolveModel(body.Model)
	result, err := delegate.ChatCompletionNonStream(ctx, body)
	if err == nil && result != nil {
		result.Model = a.resolveModel(body.Model)
	}
	return result, err
}

// ChatCompletionStream 流式对话补全，委托给具体适配器。
func (a *AiSdkApi) ChatCompletionStream(ctx context.Context, body ChatCompletionCreateParams) Stream[ChatCompletionChunk] {
	delegate, err := a.initializeProvider()
	if err != nil {
		return errorStream[ChatCompletionChunk](err)
	}
	body.Model = a.resolveModel(body.Model)
	return delegate.ChatCompletionStream(ctx, body)
}

// CompletionNonStream 不支持旧版补全接口。
func (a *AiSdkApi) CompletionNonStream(ctx context.Context, body CompletionCreateParams) (*Completion, error) {
	return nil, errors.New("AI SDK provider does not support legacy completions API. Use chat completions instead.")
}

// CompletionStream 不支持旧版补全接口。
func (a *AiSdkApi) CompletionStream(ctx context.Context, body CompletionCreateParams) Stream[Completion] {
	return errorStream[Completion](errors.New("AI SDK provider does not support legacy completions API. Use chat completions instead."))
}

// FimStream 不支持 FIM。
func (a *AiSdkApi) FimStream(ctx context.Context, body FimCreateParamsStreaming) Stream[ChatCompletionChunk] {
	return errorStream[ChatCompletionChunk](errors.New("AI SDK provider does not support fill-in-the-middle (FIM) completions."))
}

// Embed 向量化，委托给具体适配器。
func (a *AiSdkApi) Embed(ctx context.Context, body EmbeddingCreateParams) (*CreateEmbeddingResponse, error) {
	delegate, err := a.initializeProvider()
	if err != nil {
		return nil, err
	}
	if body.Model == "" || a.ModelID != "" {
		body.Model = a.resolveModel(body.Model)
	}
	return delegate.Embed(ctx, body)
}

// Rerank 不支持重排。
func (a *AiSdkApi) Rerank(ctx context.Context, body RerankCreateParams) (*CreateRerankResponse, error) {
	return nil, errors.New("AI SDK provider does not support reranking.")
}

// List 返回空列表（模型由配置显式给出）。
func (a *AiSdkApi) List(ctx context.Context) ([]Model, error) {
	return []Model{}, nil
}
