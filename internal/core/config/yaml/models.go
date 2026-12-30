// 从 YAML 模型配置构造 LLM 实例（含 AUTODETECT 展开）。
//
// 具体 LLM 类由 batch 06 的 llm 注册表提供；这里通过可替换的 LLMClasses 注册表解耦，
// 测试可注入 mock 类。
//
// 来源：core/config/yaml/models.ts
package yaml

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
)

const autodetectModelName = "AUTODETECT"

// ChatOptions 是模型 YAML 的 chatOptions。
type ChatOptions struct {
	BaseSystemMessage      string                    `json:"baseSystemMessage,omitempty"`
	BaseAgentSystemMessage string                    `json:"baseAgentSystemMessage,omitempty"`
	BasePlanSystemMessage  string                    `json:"basePlanSystemMessage,omitempty"`
	ToolOverrides          map[string]map[string]any `json:"toolOverrides,omitempty"`
}

// EmbedOptions 是模型 YAML 的 embedOptions。
type EmbedOptions struct {
	MaxChunkSize int `json:"maxChunkSize,omitempty"`
	MaxBatchSize int `json:"maxBatchSize,omitempty"`
}

// ModelConfig 是 config.yaml 中单个模型条目的 Go 视图。
type ModelConfig struct {
	Name                     string               `json:"name"`
	Provider                 string               `json:"provider"`
	Model                    string               `json:"model"`
	APIKey                   string               `json:"apiKey,omitempty"`
	APIBase                  string               `json:"apiBase,omitempty"`
	Roles                    []string             `json:"roles,omitempty"`
	Capabilities             []string             `json:"capabilities,omitempty"`
	DefaultCompletionOptions map[string]any       `json:"defaultCompletionOptions,omitempty"`
	RequestOptions           *core.RequestOptions `json:"requestOptions,omitempty"`
	ContextLength            int                  `json:"contextLength,omitempty"`
	MaxTokens                int                  `json:"maxTokens,omitempty"`
	MaxStopWords             int                  `json:"maxStopWords,omitempty"`
	PromptTemplates          map[string]any       `json:"promptTemplates,omitempty"`
	AutocompleteOptions      map[string]any       `json:"autocompleteOptions,omitempty"`
	ChatOptions              *ChatOptions         `json:"chatOptions,omitempty"`
	EmbedOptions             *EmbedOptions        `json:"embedOptions,omitempty"`
	Env                      map[string]any       `json:"env,omitempty"`
	SourceFile               string               `json:"sourceFile,omitempty"`
}

// Capabilities 是模型能力标记（三态对应 TS 的 undefined/true）。
type Capabilities struct {
	Tools       bool `json:"tools"`
	UploadImage bool `json:"uploadImage"`
	NextEdit    bool `json:"nextEdit"`
}

// BaseLLM 是本包与外部 LLM 注册表之间的最小模型对象。
type BaseLLM struct {
	ProviderName                 string
	Title                        string
	Model                        string
	APIKey                       string
	APIBase                      string
	ContextLength                int
	CompletionOptions            map[string]any
	RequestOptions               *core.RequestOptions
	Capabilities                 *Capabilities
	Roles                        []string
	IsFromAutoDetect             bool
	AutocompleteOptions          map[string]any
	MaxEmbeddingBatchSize        int
	MaxEmbeddingChunkSize        int
	BaseAgentSystemMessage       string
	BasePlanSystemMessage        string
	BaseChatSystemMessage        string
	UseLegacyCompletionsEndpoint bool
	APIType                      string
	APIVersion                   string
	Deployment                   string
	DeploymentID                 string
	ProjectID                    string
	Region                       string
	Profile                      string
	AccessKeyID                  string
	SecretAccessKey              string
	ModelARN                     string
	AIGatewaySlug                string
	AccountID                    string
	SourceFile                   string
	UniqueID                     string
	Logger                       core.ILLMLogger
	// ListModels 用于 AUTODETECT 展开；由具体 provider 实现/测试注入。
	ListModels func(ctx context.Context) ([]string, error)
}

// LLMClass 是 provider 对应的 LLM 构造函数与默认选项。
type LLMClass struct {
	ProviderName   string
	DefaultOptions *BaseLLM
	New            func(options *BaseLLM) *BaseLLM
}

// LLMClasses 是 LLM provider 注册表；batch 06 落盘后接入真实实现。
var LLMClasses []LLMClass

func findLLMClass(provider string) *LLMClass {
	for i := range LLMClasses {
		if LLMClasses[i].ProviderName == provider {
			return &LLMClasses[i]
		}
	}
	return nil
}

func cloneRequestOptions(options *core.RequestOptions) *core.RequestOptions {
	if options == nil {
		return nil
	}
	copied := *options
	if options.Headers != nil {
		copied.Headers = map[string]string{}
		for k, v := range options.Headers {
			copied.Headers[k] = v
		}
	}
	if options.NoProxy != nil {
		copied.NoProxy = append([]string(nil), options.NoProxy...)
	}
	return &copied
}

// mergeConfigYamlRequestOptions 合并模型级与全局请求选项：简单值模型覆盖全局，
// headers 逐键合并，空 headers 变成 nil。
func mergeConfigYamlRequestOptions(base, global *core.RequestOptions) *core.RequestOptions {
	if base == nil && global == nil {
		return nil
	}
	if base == nil {
		return cloneRequestOptions(global)
	}
	if global == nil {
		return cloneRequestOptions(base)
	}
	merged := *global
	override := *base
	// 简单值：模型级非零时覆盖全局（TS 用展开覆盖 undefined，JS 字段存在即覆盖）。
	if override.Timeout != 0 {
		merged.Timeout = override.Timeout
	}
	if override.VerifySSL != nil {
		merged.VerifySSL = override.VerifySSL
	}
	if override.CABundlePath != nil {
		merged.CABundlePath = override.CABundlePath
	}
	if override.Proxy != "" {
		merged.Proxy = override.Proxy
	}
	if override.ExtraBodyProperties != nil {
		merged.ExtraBodyProperties = override.ExtraBodyProperties
	}
	if override.NoProxy != nil {
		merged.NoProxy = override.NoProxy
	}
	if override.ClientCertificate != nil {
		merged.ClientCertificate = override.ClientCertificate
	}
	headers := map[string]string{}
	for k, v := range global.Headers {
		headers[k] = v
	}
	for k, v := range base.Headers {
		headers[k] = v
	}
	if len(headers) == 0 {
		merged.Headers = nil
	} else {
		merged.Headers = headers
	}
	return &merged
}

func numberFromMap(source map[string]any, key string) (float64, bool) {
	if source == nil {
		return 0, false
	}
	raw, ok := source[key]
	if !ok {
		return 0, false
	}
	switch v := raw.(type) {
	case float64:
		return v, true
	case int:
		return float64(v), true
	case json.Number:
		f, err := v.Float64()
		return f, err == nil
	}
	return 0, false
}

func applyEnvOptions(options *BaseLLM, env map[string]any) {
	if value, ok := env["useLegacyCompletionsEndpoint"].(bool); ok {
		options.UseLegacyCompletionsEndpoint = value
	}
	setString := func(key string, target *string) {
		if value, ok := env[key].(string); ok {
			*target = value
		}
	}
	setString("apiType", &options.APIType)
	setString("apiVersion", &options.APIVersion)
	setString("deployment", &options.Deployment)
	setString("deploymentId", &options.DeploymentID)
	setString("projectId", &options.ProjectID)
	setString("region", &options.Region)
	setString("profile", &options.Profile)
	setString("accessKeyId", &options.AccessKeyID)
	setString("secretAccessKey", &options.SecretAccessKey)
	setString("modelArn", &options.ModelARN)
	setString("aiGatewaySlug", &options.AIGatewaySlug)
	setString("accountId", &options.AccountID)
}

func modelConfigToBaseLLM(ctx context.Context, model ModelConfig, uniqueID string, llmLogger core.ILLMLogger, config *TntRuntimeConfig, isFromAutoDetect bool) *BaseLLM {
	cls := findLLMClass(model.Provider)
	if cls == nil {
		return nil
	}
	mergedRequestOptions := mergeConfigYamlRequestOptions(model.RequestOptions, config.RequestOptions)

	contextLength := model.ContextLength
	if contextLength == 0 {
		if value, ok := numberFromMap(model.DefaultCompletionOptions, "contextLength"); ok {
			contextLength = int(value)
		}
	}
	completionOptions := map[string]any{}
	for k, v := range model.DefaultCompletionOptions {
		completionOptions[k] = v
	}
	completionOptions["model"] = model.Model
	if _, ok := completionOptions["maxTokens"]; !ok {
		if model.MaxTokens > 0 {
			completionOptions["maxTokens"] = model.MaxTokens
		} else if cls.DefaultOptions != nil {
			if value, ok := numberFromMap(cls.DefaultOptions.CompletionOptions, "maxTokens"); ok {
				completionOptions["maxTokens"] = value
			}
		}
	}

	hasCapability := func(name string) bool {
		for _, cap := range model.Capabilities {
			if cap == name {
				return true
			}
		}
		return false
	}
	var optionCapabilities *Capabilities
	if model.Capabilities != nil {
		optionCapabilities = &Capabilities{
			Tools:       hasCapability("tool_use"),
			UploadImage: hasCapability("image_input"),
			NextEdit:    hasCapability("next_edit"),
		}
	}
	if hasCapability("tool_use") && optionCapabilities != nil {
		optionCapabilities.Tools = true
	}
	if hasCapability("image_input") && optionCapabilities != nil {
		optionCapabilities.UploadImage = true
	}

	options := &BaseLLM{
		ProviderName:        model.Provider,
		Title:               model.Name,
		Model:               model.Model,
		APIKey:              model.APIKey,
		APIBase:             model.APIBase,
		ContextLength:       contextLength,
		CompletionOptions:   completionOptions,
		Logger:              llmLogger,
		UniqueID:            uniqueID,
		RequestOptions:      mergedRequestOptions,
		Capabilities:        optionCapabilities,
		Roles:               model.Roles,
		AutocompleteOptions: model.AutocompleteOptions,
		IsFromAutoDetect:    isFromAutoDetect,
		SourceFile:          model.SourceFile,
	}
	if model.ChatOptions != nil {
		options.BaseAgentSystemMessage = model.ChatOptions.BaseAgentSystemMessage
		options.BasePlanSystemMessage = model.ChatOptions.BasePlanSystemMessage
		options.BaseChatSystemMessage = model.ChatOptions.BaseSystemMessage
	}
	if model.EmbedOptions != nil {
		if model.EmbedOptions.MaxBatchSize > 0 {
			options.MaxEmbeddingBatchSize = model.EmbedOptions.MaxBatchSize
		}
		if model.EmbedOptions.MaxChunkSize > 0 {
			options.MaxEmbeddingChunkSize = model.EmbedOptions.MaxChunkSize
		}
	}
	if model.Env != nil {
		applyEnvOptions(options, model.Env)
	}
	if cls.New != nil {
		return cls.New(options)
	}
	return options
}

func autodetectModels(ctx context.Context, baseLLM *BaseLLM, model ModelConfig, uniqueID string, llmLogger core.ILLMLogger, config *TntRuntimeConfig) []*BaseLLM {
	if baseLLM.ListModels == nil {
		return nil
	}
	modelNames, err := baseLLM.ListModels(ctx)
	if err != nil {
		fmt.Println("Error listing models: ", err)
		return nil
	}
	var detected []*BaseLLM
	for _, modelName := range modelNames {
		if modelName == autodetectModelName {
			continue
		}
		clone := model
		clone.Model = modelName
		clone.Name = modelName
		llm := modelConfigToBaseLLM(ctx, clone, uniqueID, llmLogger, config, true)
		if llm != nil {
			detected = append(detected, llm)
		}
	}
	return detected
}

// LLMsFromModelConfig 从一条模型配置构造一个或多个 LLM（AUTODETECT 会展开）。
func LLMsFromModelConfig(ctx context.Context, model ModelConfig, uniqueID string, llmLogger core.ILLMLogger, config *TntRuntimeConfig) []*BaseLLM {
	baseLLM := modelConfigToBaseLLM(ctx, model, uniqueID, llmLogger, config, false)
	if baseLLM == nil {
		return nil
	}
	if model.Model == autodetectModelName {
		return autodetectModels(ctx, baseLLM, model, uniqueID, llmLogger, config)
	}
	return []*BaseLLM{baseLLM}
}

var _ = strings.TrimSpace
