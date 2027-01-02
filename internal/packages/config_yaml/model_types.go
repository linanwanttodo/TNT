// 展开后 assistant 配置与模型配置的共享结构（core/config 与 core/settings 共用，
// 放在 config_yaml 避免 config ↔ settings 的循环依赖）。
//
// 来源：@tnt/config-yaml 的 AssistantUnrolled / ModelConfig 类型。
package config_yaml

import "github.com/linanwanttodo/TNT/internal/core"

// ModelConfig 对应 ModelConfig 中被本层用到的字段。
type ModelConfig struct {
	Name                     string                 `json:"name,omitempty"`
	Title                    string                 `json:"title,omitempty"`
	Provider                 string                 `json:"provider"`
	Model                    string                 `json:"model"`
	APIKey                   string                 `json:"apiKey,omitempty"`
	APIBase                  string                 `json:"apiBase,omitempty"`
	ContextLength            *int                   `json:"contextLength,omitempty"`
	MaxTokens                *int                   `json:"maxTokens,omitempty"`
	DefaultCompletionOptions *YamlCompletionOptions `json:"defaultCompletionOptions,omitempty"`
	Roles                    []string               `json:"roles,omitempty"`
	Capabilities             []string               `json:"capabilities,omitempty"`
	Env                      map[string]string      `json:"env,omitempty"`
	RequestOptions           *core.RequestOptions   `json:"requestOptions,omitempty"`
	SourceFile               string                 `json:"sourceFile,omitempty"`
	IsFromAutoDetect         bool                   `json:"isFromAutoDetect,omitempty"`
	Pricing                  *ModelPricing          `json:"pricing,omitempty"`
	Free                     bool                   `json:"free,omitempty"`
}

// ModelPricing 是模型配置里的自定义每百万 token 单价（美元），覆盖内置价目表。
type ModelPricing struct {
	Input      float64 `json:"input,omitempty"`
	Output     float64 `json:"output,omitempty"`
	CacheWrite float64 `json:"cacheWrite,omitempty"`
	CacheRead  float64 `json:"cacheRead,omitempty"`
}

// YamlCompletionOptions 是 config.yaml 模型上的 defaultCompletionOptions 投影。
type YamlCompletionOptions struct {
	ContextLength   *int   `json:"contextLength,omitempty"`
	MaxTokens       *int   `json:"maxTokens,omitempty"`
	Reasoning       *bool  `json:"reasoning,omitempty"`
	ReasoningEffort string `json:"reasoningEffort,omitempty"`
}

// AssistantUnrolled 是展开后的 assistant 配置。
type AssistantUnrolled struct {
	Name    string        `json:"name,omitempty"`
	Models  []ModelConfig `json:"models,omitempty"`
	Version string        `json:"version,omitempty"`
	Theme   string        `json:"theme,omitempty"`
}
