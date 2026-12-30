// Package providers 存放 llm-info 各模型提供商的内置模型目录。
// 用途：定义 LlmInfo/ModelProvider 等元数据类型并按提供商导出静态模型表。
// 来源：packages/llm-info/src/types.ts（类型定义放在 providers 包，避免 llm_info 与 providers 的循环引用）
package providers

import "regexp"

// UseCase 表示模型的推荐用途。
type UseCase string

const (
	UseCaseChat         UseCase = "chat"
	UseCaseAutocomplete UseCase = "autocomplete"
	UseCaseRerank       UseCase = "rerank"
	UseCaseEmbed        UseCase = "embed"
)

// ParameterType 是额外配置参数的值类型。
type ParameterType string

const (
	ParameterTypeString  ParameterType = "string"
	ParameterTypeNumber  ParameterType = "number"
	ParameterTypeBoolean ParameterType = "boolean"
)

// Parameter 描述某个模型需要额外配置的参数。
type Parameter struct {
	Key          string        `json:"key"`
	Required     bool          `json:"required"`
	ValueType    ParameterType `json:"valueType"`
	DisplayName  string        `json:"displayName,omitempty"`
	Description  string        `json:"description,omitempty"`
	DefaultValue any           `json:"defaultValue,omitempty"`
}

// ChatTemplate 是聊天模板标识。
type ChatTemplate string

const (
	ChatTemplateNone ChatTemplate = "none"
)

// MediaType 是模型支持的媒体类型。
type MediaType string

const (
	MediaTypeText  MediaType = "text"
	MediaTypeImage MediaType = "image"
	MediaTypeAudio MediaType = "audio"
	MediaTypeVideo MediaType = "video"
)

// AllMediaTypes 是全部媒体类型（Gemini 等全模态模型使用）。
var AllMediaTypes = []MediaType{
	MediaTypeText,
	MediaTypeImage,
	MediaTypeAudio,
	MediaTypeVideo,
}

// LlmInfo 是单个模型的静态元数据。
// 上下文字段用零值表示“未声明”（TS 中为 undefined）。
type LlmInfo struct {
	Model               string `json:"model"`
	DisplayName         string `json:"displayName,omitempty"`
	Description         string `json:"description,omitempty"`
	ContextLength       int    `json:"contextLength,omitempty"`
	MaxCompletionTokens int    `json:"maxCompletionTokens,omitempty"`
	// Regex 非空时按正则匹配模型名，否则按 Model 精确匹配。
	Regex           *regexp.Regexp `json:"-"`
	ChatTemplate    ChatTemplate   `json:"chatTemplate,omitempty"`
	MediaTypes      []MediaType    `json:"mediaTypes,omitempty"`
	RecommendedFor  []UseCase      `json:"recommendedFor,omitempty"`
	ExtraParameters []Parameter    `json:"extraParameters,omitempty"`
}

// LlmInfoWithProvider 是带提供商 id 的模型元数据。
type LlmInfoWithProvider struct {
	LlmInfo
	Provider string `json:"provider"`
}

// ApiProviderInfo 描述 API 提供商的能力声明。
type ApiProviderInfo struct {
	DisplayName       string `json:"displayName"`
	SupportsStreaming bool   `json:"supportsStreaming"`
	HandlesTemplating bool   `json:"handlesTemplating"`
}

// ModelProviderCapability 是模型提供商能力标识。
type ModelProviderCapability string

const (
	ModelProviderCapabilityStream       ModelProviderCapability = "stream"
	ModelProviderCapabilityFim          ModelProviderCapability = "fim"
	ModelProviderCapabilityImage        ModelProviderCapability = "image"
	ModelProviderCapabilityTemplateChat ModelProviderCapability = "template_chat"
	ModelProviderCapabilityTools        ModelProviderCapability = "tools"
)

// ModelProvider 是一个提供商的模型集合。
type ModelProvider struct {
	ID              string      `json:"id"`
	DisplayName     string      `json:"displayName"`
	Models          []LlmInfo   `json:"models"`
	ExtraParameters []Parameter `json:"extraParameters,omitempty"`
}
