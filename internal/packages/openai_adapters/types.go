// 本文件：openai-adapters 的配置 schema（provider 区分的 LlmConfig、请求选项、
// AskSage 响应类型等）以及 OpenAI 线协议类型在根包的别名。
// 来源：packages/openai-adapters/src/types.ts
package openai_adapters

import (
	"github.com/linanwanttodo/TNT/internal/packages/config_types"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

// 以下别名让调用方按 index.ts 的导出习惯使用 api 包的线协议类型。
type (
	ChatCompletion             = apis.ChatCompletion
	ChatCompletionChunk        = apis.ChatCompletionChunk
	ChatCompletionCreateParams = apis.ChatCompletionCreateParams
	ChatCompletionMessageParam = apis.ChatCompletionMessageParam
	ChatCompletionTool         = apis.ChatCompletionTool
	Completion                 = apis.Completion
	CompletionCreateParams     = apis.CompletionCreateParams
	CreateEmbeddingResponse    = apis.CreateEmbeddingResponse
	EmbeddingCreateParams      = apis.EmbeddingCreateParams
	Model                      = apis.Model
	BaseLlmApi                 = apis.BaseLlmApi
	RequestOptions             = config_types.RequestOptions
	ClientCertificateOptions   = config_types.ClientCertificateOptions
)

const (
	ProviderOpenAI      = "openai"
	ProviderMoonshot    = "moonshot"
	ProviderDeepseek    = "deepseek"
	ProviderMiniMax     = "minimax"
	ProviderBedrock     = "bedrock"
	ProviderLlamastack  = "llamastack"
	ProviderMock        = "mock"
	ProviderCohere      = "cohere"
	ProviderCometAPI    = "cometapi"
	ProviderAskSage     = "askSage"
	ProviderAzure       = "azure"
	ProviderGemini      = "gemini"
	ProviderAnthropic   = "anthropic"
	ProviderWatsonX     = "watsonx"
	ProviderJina        = "jina"
	ProviderInception   = "inception"
	ProviderVertexAI    = "vertexai"
	ProviderAiSdk       = "ai-sdk"
	ProviderOpenRouter  = "openrouter"
	ProviderOpenCode    = "opencode"
	ProviderClawRouter  = "clawrouter"
	ProviderOllama      = "ollama"
	ProviderHuggingFace = "huggingface-inference-api"
)

// OpenAICompatibleProviders 是 OpenAIConfigSchema 允许的 provider 字面量，
// 它们复用 OpenAIApi（部分有独立子类或默认 baseURL）。
var OpenAICompatibleProviders = map[string]bool{
	"openai": true, "mistral": true, "voyage": true, "deepinfra": true, "groq": true,
	"nvidia": true, "ovhcloud": true, "fireworks": true, "together": true, "novita": true,
	"nebius": true, "function-network": true, "llama.cpp": true, "llamafile": true,
	"lmstudio": true, "ollama": true, "cerebras": true, "kindo": true, "msty": true,
	"openrouter": true, "opencode": true, "clawrouter": true, "sambanova": true,
	"text-gen-webui": true, "vllm": true, "xAI": true, "zAI": true, "scaleway": true,
	"tensorix": true, "ncompass": true, "relace": true, "huggingface-inference-api": true,
}

// BaseConfig 是模型配置的公共部分。
type BaseConfig struct {
	Provider       string                       `json:"provider" yaml:"provider"`
	RequestOptions *config_types.RequestOptions `json:"requestOptions,omitempty" yaml:"requestOptions,omitempty"`
}

// BasePlusConfig 在公共部分上增加 apiBase / apiKey。
type BasePlusConfig struct {
	BaseConfig
	APIBase string `json:"apiBase,omitempty" yaml:"apiBase,omitempty"`
	APIKey  string `json:"apiKey,omitempty" yaml:"apiKey,omitempty"`
}

// LLMConfig 对应 types.ts 的 LLMConfig 判别联合，覆盖所有 provider 的配置字段。
type LLMConfig struct {
	Provider        string                       `json:"provider" yaml:"provider"`
	RequestOptions  *config_types.RequestOptions `json:"requestOptions,omitempty" yaml:"requestOptions,omitempty"`
	APIBase         string                       `json:"apiBase,omitempty" yaml:"apiBase,omitempty"`
	APIKey          string                       `json:"apiKey,omitempty" yaml:"apiKey,omitempty"`
	UseResponsesAPI *bool                        `json:"useResponsesApi,omitempty" yaml:"useResponsesApi,omitempty"`
	StreamOptions   *bool                        `json:"streamOptions,omitempty" yaml:"streamOptions,omitempty"`
	// Model 仅 ai-sdk 配置必填（provider/model 前缀由构造器拼接）。
	Model string `json:"model,omitempty" yaml:"model,omitempty"`
	// ProviderOptions 仅 ai-sdk 配置使用。
	ProviderOptions map[string]any `json:"providerOptions,omitempty" yaml:"providerOptions,omitempty"`
	// Env 携带 provider 专属环境配置（bedrock/azure/askSage/watsonx/vertexai）。
	Env map[string]string `json:"env,omitempty" yaml:"env,omitempty"`
	// CachingStrategy 由 OpenRouter 适配器读取。
	CachingStrategy string `json:"cachingStrategy,omitempty" yaml:"cachingStrategy,omitempty"`
}

// toAPIConfig 把根包配置转成 apis 包的构造参数。
func (c LLMConfig) toAPIConfig() apis.LlmConfig {
	return apis.LlmConfig{
		Provider:        c.Provider,
		APIBase:         c.APIBase,
		APIKey:          c.APIKey,
		RequestOptions:  c.RequestOptions,
		UseResponsesAPI: c.UseResponsesAPI,
		StreamOptions:   c.StreamOptions,
		Env:             c.Env,
		Model:           c.Model,
		ProviderOptions: c.ProviderOptions,
	}
}

// AskSageTool 是 AskSage 的 OpenAI 兼容工具格式。
type AskSageTool struct {
	Type     string              `json:"type"`
	Function AskSageToolFunction `json:"function"`
}

// AskSageToolFunction 是 AskSage 工具的函数描述。
type AskSageToolFunction struct {
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	Parameters  map[string]any `json:"parameters,omitempty"`
}

// AskSageToolChoice 是 AskSage 的 tool_choice（"auto" | "none" | {type,function}）。
type AskSageToolChoice any

// AskSageToolCall 是 AskSage 工具调用。
type AskSageToolCall struct {
	ID       string               `json:"id"`
	Type     string               `json:"type"`
	Function AskSageToolFunction2 `json:"function"`
}

// AskSageToolFunction2 是工具调用里的函数名与参数串。
type AskSageToolFunction2 struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// AskSageResponse 是 AskSage API 响应格式。
type AskSageResponse struct {
	Text      string            `json:"text,omitempty"`
	Answer    string            `json:"answer,omitempty"`
	Message   string            `json:"message,omitempty"`
	Status    any               `json:"status,omitempty"`
	Response  any               `json:"response,omitempty"`
	ToolCalls []AskSageToolCall `json:"tool_calls,omitempty"`
	Choices   []AskSageChoice   `json:"choices,omitempty"`
}

// AskSageChoice 是 AskSage 响应里的候选。
type AskSageChoice struct {
	Message *AskSageChoiceMessage `json:"message,omitempty"`
}

// AskSageChoiceMessage 是候选消息。
type AskSageChoiceMessage struct {
	Content   string            `json:"content,omitempty"`
	ToolCalls []AskSageToolCall `json:"tool_calls,omitempty"`
}

// AskSageTokenResponse 是 AskSage 鉴权响应。
type AskSageTokenResponse struct {
	Status   any `json:"status"`
	Response struct {
		AccessToken string `json:"access_token"`
	} `json:"response"`
}
