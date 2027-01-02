// 模型配置相关的 schema 与 Go 类型：请求选项、补全选项、角色/能力、embed/chat 选项与 model 条目。
//
// requestOptions / completionOptions 的 schema 与底层类型定义在 schemas/data 包里（避免 Go
// 包循环依赖），这里用别名转发，保持 TS 侧从 models.ts 导入的语义一致。
//
// 来源：packages/config-yaml/src/schemas/models.ts
package schemas

import "github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas/data"

// ClientCertificateOptions / RequestOptions 是 data 包共享类型的别名。
type (
	ClientCertificateOptions = data.ClientCertificateOptions
	RequestOptions           = data.RequestOptions
)

// ClientCertificateOptionsSchema / RequestOptionsSchema / CompletionOptionsSchema 来自 data 包。
var (
	ClientCertificateOptionsSchema = data.ClientCertificateOptionsSchema
	RequestOptionsSchema           = data.RequestOptionsSchema
	CompletionOptionsSchema        = data.CompletionOptionsSchema
)

// ModelRole 是模型路由角色字符串。
type ModelRole = string

// ModelRolesSchema 对应 TS 的 modelRolesSchema。
var ModelRolesSchema = data.Enum(
	"chat",
	"autocomplete",
	"embed",
	"rerank",
	"edit",
	"apply",
	"summarize",
	"title",
	"classify",
	"subagent",
	"advisor",
	"search",
	"commitMessage",
)

// ModelCapability 是模型能力字符串（前向兼容未知能力）。
type ModelCapability = string

// ModelCapabilitySchema：字面量联合后跟 z.string()，实际接受任意字符串。
var ModelCapabilitySchema = data.Str()

// OpenAIRequestOptions 是 completionOptions.openaiRequestOptions 子对象。
type OpenAIRequestOptions struct {
	Store          *bool   `json:"store,omitempty"`
	PromptCacheKey *string `json:"promptCacheKey,omitempty"`
	ServiceTier    *string `json:"serviceTier,omitempty"`
}

// CompletionOptions 对应 TS 的 CompletionOptions。
type CompletionOptions struct {
	ContextLength         *float64              `json:"contextLength,omitempty"`
	MaxTokens             *float64              `json:"maxTokens,omitempty"`
	Temperature           *float64              `json:"temperature,omitempty"`
	TopP                  *float64              `json:"topP,omitempty"`
	TopK                  *float64              `json:"topK,omitempty"`
	MinP                  *float64              `json:"minP,omitempty"`
	PresencePenalty       *float64              `json:"presencePenalty,omitempty"`
	FrequencyPenalty      *float64              `json:"frequencyPenalty,omitempty"`
	Stop                  []string              `json:"stop,omitempty"`
	N                     *float64              `json:"n,omitempty"`
	Reasoning             *bool                 `json:"reasoning,omitempty"`
	ReasoningBudgetTokens *float64              `json:"reasoningBudgetTokens,omitempty"`
	ReasoningEffort       *string               `json:"reasoningEffort,omitempty"`
	ResponseFormat        any                   `json:"responseFormat,omitempty"`
	ContextManagement     *bool                 `json:"contextManagement,omitempty"`
	OpenAIRequestOptions  *OpenAIRequestOptions `json:"openaiRequestOptions,omitempty"`
	PromptCaching         *bool                 `json:"promptCaching,omitempty"`
	Stream                *bool                 `json:"stream,omitempty"`
	KeepAlive             *float64              `json:"keepAlive,omitempty"`
}

// EmbeddingTasks 是 embedOptions.embeddingPrefixes 的键。
type EmbeddingTasks = string

// EmbeddingPrefixes 对应 TS 的 EmbeddingPrefixes（chunk/query → 前缀字符串）。
type EmbeddingPrefixes = map[string]string

var embeddingTasksSchema = data.Enum("chunk", "query")

// EmbeddingPrefixesSchema 对应 TS 的 embeddingPrefixesSchema。
var EmbeddingPrefixesSchema = data.Record(embeddingTasksSchema)

// CacheBehavior 对应 TS 的 CacheBehavior。
type CacheBehavior struct {
	CacheSystemMessage *bool `json:"cacheSystemMessage,omitempty"`
	CacheConversation  *bool `json:"cacheConversation,omitempty"`
}

// CacheBehaviorSchema 对应 TS 的 cacheBehaviorSchema。
var CacheBehaviorSchema = data.Schema{
	"cacheSystemMessage": data.Bool().Opt(),
	"cacheConversation":  data.Bool().Opt(),
}

// ModelPricing 是用户在模型配置里给出的每百万 token 单价（美元），用于费用统计。
type ModelPricing struct {
	Input      float64 `json:"input,omitempty"`
	Output     float64 `json:"output,omitempty"`
	CacheWrite float64 `json:"cacheWrite,omitempty"`
	CacheRead  float64 `json:"cacheRead,omitempty"`
}

// ModelPricingSchema 校验可选的每百万 token 单价表。
var ModelPricingSchema = data.Schema{
	"input":      data.Num().Opt(),
	"output":     data.Num().Opt(),
	"cacheWrite": data.Num().Opt(),
	"cacheRead":  data.Num().Opt(),
}

// EmbedOptions 对应 TS 的 EmbedOptions。
type EmbedOptions struct {
	MaxChunkSize      *float64          `json:"maxChunkSize,omitempty"`
	MaxBatchSize      *float64          `json:"maxBatchSize,omitempty"`
	EmbeddingPrefixes EmbeddingPrefixes `json:"embeddingPrefixes,omitempty"`
}

// EmbedOptionsSchema 对应 TS 的 embedOptionsSchema。
var EmbedOptionsSchema = data.Schema{
	"maxChunkSize":      data.Num().Opt(),
	"maxBatchSize":      data.Num().Opt(),
	"embeddingPrefixes": EmbeddingPrefixesSchema.Opt(),
}

// SystemMessageDescriptionOverride 对应 TS 的 systemMessageDescriptionOverrideSchema 推断类型。
type SystemMessageDescriptionOverride struct {
	Prefix      *string `json:"prefix,omitempty"`
	ExampleArgs [][]any `json:"exampleArgs,omitempty"` // [name, string|number] 二元组
}

// SystemMessageDescriptionOverrideSchema 对应 TS 的 systemMessageDescriptionOverrideSchema。
var SystemMessageDescriptionOverrideSchema = data.Schema{
	"prefix": data.Str().Opt(),
	"exampleArgs": data.Arr(data.Tuple(
		data.Str(),
		data.Union(data.Str(), data.Num()),
	)).Opt(),
}

// ToolOverrideConfig 对应 TS 的 ToolOverrideConfig。
type ToolOverrideConfig struct {
	Description              *string                           `json:"description,omitempty"`
	DisplayTitle             *string                           `json:"displayTitle,omitempty"`
	WouldLikeTo              *string                           `json:"wouldLikeTo,omitempty"`
	IsCurrently              *string                           `json:"isCurrently,omitempty"`
	HasAlready               *string                           `json:"hasAlready,omitempty"`
	SystemMessageDescription *SystemMessageDescriptionOverride `json:"systemMessageDescription,omitempty"`
	Disabled                 *bool                             `json:"disabled,omitempty"`
}

// ToolOverrideSchema 对应 TS 的 toolOverrideSchema。
var ToolOverrideSchema = data.Schema{
	"description":              data.Str().Opt(),
	"displayTitle":             data.Str().Opt(),
	"wouldLikeTo":              data.Str().Opt(),
	"isCurrently":              data.Str().Opt(),
	"hasAlready":               data.Str().Opt(),
	"systemMessageDescription": data.Obj(SystemMessageDescriptionOverrideSchema).Opt(),
	"disabled":                 data.Bool().Opt(),
}

// ChatOptions 对应 TS 的 ChatOptions。
type ChatOptions struct {
	BaseSystemMessage              *string                       `json:"baseSystemMessage,omitempty"`
	BaseAgentSystemMessage         *string                       `json:"baseAgentSystemMessage,omitempty"`
	BasePlanSystemMessage          *string                       `json:"basePlanSystemMessage,omitempty"`
	SupportsInHistorySystemUpdates *bool                         `json:"supportsInHistorySystemUpdates,omitempty"`
	ToolOverrides                  map[string]ToolOverrideConfig `json:"toolOverrides,omitempty"`
}

// ChatOptionsSchema 对应 TS 的 chatOptionsSchema。
var ChatOptionsSchema = data.Schema{
	"baseSystemMessage":              data.Str().Opt(),
	"baseAgentSystemMessage":         data.Str().Opt(),
	"basePlanSystemMessage":          data.Str().Opt(),
	"supportsInHistorySystemUpdates": data.Bool().Opt(),
	"toolOverrides":                  data.Record(data.Obj(ToolOverrideSchema)).Opt(),
}

// templateSchema（autocompleteOptions.template 用的枚举），TS 里是局部常量。
var templateSchema = data.Enum(
	"llama2",
	"alpaca",
	"zephyr",
	"phi2",
	"phind",
	"anthropic",
	"chatml",
	"none",
	"openchat",
	"deepseek",
	"xwin-coder",
	"neural-chat",
	"codellama-70b",
	"llava",
	"gemma",
	"granite",
	"llama3",
	"codestral",
)

// AutocompleteOptions 对应 TS 的 autocompleteOptionsSchema 推断类型。
type AutocompleteOptions struct {
	Disable                                   *bool    `json:"disable,omitempty"`
	MaxPromptTokens                           *float64 `json:"maxPromptTokens,omitempty"`
	DebounceDelay                             *float64 `json:"debounceDelay,omitempty"`
	ModelTimeout                              *float64 `json:"modelTimeout,omitempty"`
	MaxSuffixPercentage                       *float64 `json:"maxSuffixPercentage,omitempty"`
	PrefixPercentage                          *float64 `json:"prefixPercentage,omitempty"`
	Transform                                 *bool    `json:"transform,omitempty"`
	Template                                  *string  `json:"template,omitempty"`
	OnlyMyCode                                *bool    `json:"onlyMyCode,omitempty"`
	UseCache                                  *bool    `json:"useCache,omitempty"`
	UseImports                                *bool    `json:"useImports,omitempty"`
	UseRecentlyEdited                         *bool    `json:"useRecentlyEdited,omitempty"`
	UseRecentlyOpened                         *bool    `json:"useRecentlyOpened,omitempty"`
	ExperimentalIncludeClipboard              *bool    `json:"experimental_includeClipboard,omitempty"`
	ExperimentalIncludeRecentlyVisitedRanges  *bool    `json:"experimental_includeRecentlyVisitedRanges,omitempty"`
	ExperimentalIncludeRecentlyEditedRanges   *bool    `json:"experimental_includeRecentlyEditedRanges,omitempty"`
	ExperimentalIncludeDiff                   *bool    `json:"experimental_includeDiff,omitempty"`
	ExperimentalEnableStaticContextualization *bool    `json:"experimental_enableStaticContextualization,omitempty"`
}

// AutocompleteOptionsSchema 对应 TS 的 autocompleteOptionsSchema。
var AutocompleteOptionsSchema = data.Schema{
	"disable":             data.Bool().Opt(),
	"maxPromptTokens":     data.Num().Opt(),
	"debounceDelay":       data.Num().Opt(),
	"modelTimeout":        data.Num().Opt(),
	"maxSuffixPercentage": data.Num().Opt(),
	"prefixPercentage":    data.Num().Opt(),
	"transform":           data.Bool().Opt(),
	"template":            data.Str().Opt(),
	"onlyMyCode":          data.Bool().Opt(),
	"useCache":            data.Bool().Opt(),
	"useImports":          data.Bool().Opt(),
	"useRecentlyEdited":   data.Bool().Opt(),
	"useRecentlyOpened":   data.Bool().Opt(),
	// 实验项：true=开，false=关
	"experimental_includeClipboard":              data.Bool().Opt(),
	"experimental_includeRecentlyVisitedRanges":  data.Bool().Opt(),
	"experimental_includeRecentlyEditedRanges":   data.Bool().Opt(),
	"experimental_includeDiff":                   data.Bool().Opt(),
	"experimental_enableStaticContextualization": data.Bool().Opt(),
}

// PromptTemplates 对应 TS 的 PromptTemplates（apply/edit/autocomplete 用 Handlebars）。
type PromptTemplates struct {
	Apply        *string `json:"apply,omitempty"`
	Chat         *string `json:"chat,omitempty"`
	Edit         *string `json:"edit,omitempty"`
	Autocomplete *string `json:"autocomplete,omitempty"`
}

var promptTemplatesSchema = data.Schema{
	"apply":        data.Str().Opt(),
	"chat":         templateSchema.Opt(),
	"edit":         data.Str().Opt(),
	"autocomplete": data.Str().Opt(),
}

// baseModelFields 是 model 与 partial model 共用的字段集合。
var baseModelFields = data.Schema{
	"name":                         data.Str(),
	"model":                        data.Str(),
	"apiKey":                       data.Str().Opt(),
	"apiBase":                      data.Str().Opt(),
	"contextLength":                data.Num().Opt(),
	"maxTokens":                    data.Num().Opt(),
	"maxStopWords":                 data.Num().Opt(),
	"roles":                        data.Arr(ModelRolesSchema).Opt(),
	"capabilities":                 data.Arr(ModelCapabilitySchema).Opt(),
	"defaultCompletionOptions":     data.Obj(CompletionOptionsSchema).Opt(),
	"cacheBehavior":                data.Obj(CacheBehaviorSchema).Opt(),
	"pricing":                      data.Obj(ModelPricingSchema).Opt(),
	"free":                         data.Bool().Opt(),
	"requestOptions":               data.Obj(RequestOptionsSchema).Opt(),
	"embedOptions":                 data.Obj(EmbedOptionsSchema).Opt(),
	"chatOptions":                  data.Obj(ChatOptionsSchema).Opt(),
	"promptTemplates":              data.Obj(promptTemplatesSchema).Opt(),
	"useLegacyCompletionsEndpoint": data.Bool().Opt(),
	"useResponsesApi":              data.Bool().Opt(),
	"streamOptions":                data.Bool().Opt(),
	"env":                          data.Record(data.StrNumBool()).Opt(),
	"autocompleteOptions":          data.Obj(AutocompleteOptionsSchema).Opt(),
}

// ModelSchema 对应 TS 的 modelSchema。
var ModelSchema = baseModelFields.Extend(data.Schema{
	"provider":   data.Str(),
	"sourceFile": data.Str().Opt(),
})

// PartialModelSchema 对应 TS 的 partialModelSchema（全部字段可选）。
var PartialModelSchema = ModelSchema.Partial()

// ModelConfig 对应 TS 的 ModelConfig。
type ModelConfig struct {
	Name                         string               `json:"name"`
	Model                        string               `json:"model"`
	Provider                     string               `json:"provider"`
	APIKey                       *string              `json:"apiKey,omitempty"`
	APIBase                      *string              `json:"apiBase,omitempty"`
	ContextLength                *float64             `json:"contextLength,omitempty"`
	MaxTokens                    *float64             `json:"maxTokens,omitempty"`
	MaxStopWords                 *float64             `json:"maxStopWords,omitempty"`
	Roles                        []string             `json:"roles,omitempty"`
	Capabilities                 []string             `json:"capabilities,omitempty"`
	DefaultCompletionOptions     *CompletionOptions   `json:"defaultCompletionOptions,omitempty"`
	CacheBehavior                *CacheBehavior       `json:"cacheBehavior,omitempty"`
	Pricing                      *ModelPricing        `json:"pricing,omitempty"`
	Free                         bool                 `json:"free,omitempty"`
	RequestOptions               *RequestOptions      `json:"requestOptions,omitempty"`
	EmbedOptions                 *EmbedOptions        `json:"embedOptions,omitempty"`
	ChatOptions                  *ChatOptions         `json:"chatOptions,omitempty"`
	PromptTemplates              *PromptTemplates     `json:"promptTemplates,omitempty"`
	UseLegacyCompletionsEndpoint *bool                `json:"useLegacyCompletionsEndpoint,omitempty"`
	UseResponsesApi              *bool                `json:"useResponsesApi,omitempty"`
	StreamOptions                *bool                `json:"streamOptions,omitempty"`
	Env                          map[string]any       `json:"env,omitempty"`
	AutocompleteOptions          *AutocompleteOptions `json:"autocompleteOptions,omitempty"`
	SourceFile                   *string              `json:"sourceFile,omitempty"`
}

// ParseModelConfig 校验 model 条目并解码为 ModelConfig。
func ParseModelConfig(input map[string]any) (ModelConfig, error) {
	parsed, err := ModelSchema.Parse(input)
	if err != nil {
		return ModelConfig{}, err
	}
	var out ModelConfig
	if err := data.Decode(parsed, &out); err != nil {
		return ModelConfig{}, err
	}
	return out, nil
}

// ParseCompletionOptions 校验 completionOptions 对象。
func ParseCompletionOptions(input map[string]any) (CompletionOptions, error) {
	parsed, err := CompletionOptionsSchema.Parse(input)
	if err != nil {
		return CompletionOptions{}, err
	}
	var out CompletionOptions
	if err := data.Decode(parsed, &out); err != nil {
		return CompletionOptions{}, err
	}
	return out, nil
}
