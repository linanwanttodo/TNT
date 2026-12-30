// 文件用途：OpenAI 及 OpenAI 兼容 provider 的基类实现——公共 LLM 生命周期
// （请求选项合并、HTTP 调用与错误映射、SSE 流解析、embedding 分批）以及
// OpenAI 请求体构造、Responses API 与模型名判断。
// 来源：core/llm/llms/OpenAI.ts
//
// 说明：TS 中 OpenAI 继承 core/llm/index.ts 的 BaseLLM；与本文件同包的
// 06.1/06.2/06.4 文件并行落盘。这里用一个包内 providerBase 承载 BaseLLM 的
// 公共职责（对应 core/llm/index.ts），并保留 OpenAI 的覆盖点作为显式挂钩。
// shortcut: 等 internal/core/llm 的 BaseLLM 与 openai_type_converters 落盘后，
// providerBase 与本地精简转换器应替换为其导出符号，避免两套实现漂移。
package llms

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
	corellm "github.com/linanwanttodo/TNT/internal/core/llm"
	"github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/core/util/handlebars"
	"github.com/linanwanttodo/TNT/internal/packages/llm_info"
)

// HTTPStatusError 是带状态码与响应头的上游 HTTP 错误（对应 TS annotateError 的 Error）。
type HTTPStatusError struct {
	StatusCode int
	StatusText string
	URL        string
	Body       string
	Headers    map[string]string
}

func (e *HTTPStatusError) Error() string {
	if e.Body != "" {
		return e.Body
	}
	return fmt.Sprintf("HTTP %d %s from %s", e.StatusCode, e.StatusText, e.URL)
}

// HTTPStatus 让 util.WithExponentialBackoff 识别 429。
func (e *HTTPStatusError) HTTPStatus() int { return e.StatusCode }

// providerBase 承载 BaseLLM（core/llm/index.ts）的公共字段与核心 ILLM 方法。
// 子类通过挂钩字段注入自身的流式实现。
type providerBase struct {
	ProviderNameValue      string
	Model                  string
	Title                  string
	UniqueID               string
	BaseChatSystemMessage  string
	BasePlanSystemMessage  string
	BaseAgentSystemMessage string
	DeclaredContextLength  int
	ContextLengthValue     int
	CompletionOptions      core.CompletionOptions
	RequestOptions         *core.RequestOptions
	Template               core.TemplateType
	PromptTemplates        map[string]core.PromptTemplate
	TemplateMessages       func(messages []core.ChatMessage) string
	Logger                 core.ILLMLogger
	LLMRequestHook         func(model, prompt string) any
	APIKey                 string
	APIKeyLocation         string
	EnvSecretLocations     map[string]string
	APIBase                string
	OnPremProxyURL         *string
	CacheBehavior          *core.CacheBehavior
	Capabilities           *core.ModelCapability
	Roles                  []core.ModelRole
	AutocompleteOptions    *core.TabAutocompleteOptions
	Deployment             string
	APIVersion             string
	APIType                string
	Region                 string
	ProjectID              string
	AccountID              string
	AIGatewaySlug          string
	Profile                string
	AccessKeyID            string
	SecretAccessKey        string
	DeploymentID           string
	MaxStopWordsValue      *int
	SourceFile             string
	IsFromAutoDetect       bool
	ToolOverrides          []core.ToolOverride
	MaxEmbeddingBatchSize  int
	MaxEmbeddingChunkSize  int
	EmbeddingID            string
	LastRequestID          string
	HTTPClient             *http.Client
	UseResponsesAPI        bool
	Env                    map[string]any

	options core.LLMOptions

	// 子类注入的流式实现。
	streamChatHook          func(ctx context.Context, messages []core.ChatMessage, options core.CompletionOptions, emit func(core.ChatMessage) error) error
	streamCompleteHook      func(ctx context.Context, prompt string, options core.CompletionOptions, emit func(string) error) error
	streamFimHook           func(ctx context.Context, prefix, suffix string, options core.CompletionOptions, emit func(string) error) error
	completeHook            func(ctx context.Context, prompt string, options core.CompletionOptions) (string, error)
	embedHook               func(ctx context.Context, chunks []string) ([][]float64, error)
	rerankHook              func(ctx context.Context, query string, chunks []core.Chunk) ([]float64, error)
	listModelsHook          func(ctx context.Context) ([]string, error)
	supportsFimHook         func() bool
	supportsImagesHook      func() bool
	supportsCompletionsHook func() bool
	supportsPrefillHook     func() bool
	statusHook              func() core.LLMConfigurationStatuses
}

// mergeLLMOptions 合并默认选项与用户选项；用户非零字段覆盖默认值。
func mergeLLMOptions(defaults, options core.LLMOptions) core.LLMOptions {
	out := defaults
	if options.Model != "" {
		out.Model = options.Model
	}
	if options.Title != "" {
		out.Title = options.Title
	}
	if options.UniqueID != "" {
		out.UniqueID = options.UniqueID
	}
	if options.BaseAgentSystemMessage != "" {
		out.BaseAgentSystemMessage = options.BaseAgentSystemMessage
	}
	if options.BasePlanSystemMessage != "" {
		out.BasePlanSystemMessage = options.BasePlanSystemMessage
	}
	if options.BaseChatSystemMessage != "" {
		out.BaseChatSystemMessage = options.BaseChatSystemMessage
	}
	if options.AutocompleteOptions != nil {
		out.AutocompleteOptions = options.AutocompleteOptions
	}
	if options.ContextLength != 0 {
		out.ContextLength = options.ContextLength
	}
	if options.MaxStopWords != 0 {
		out.MaxStopWords = options.MaxStopWords
	}
	if options.CompletionOptions != nil {
		out.CompletionOptions = options.CompletionOptions
	}
	if options.RequestOptions != nil {
		out.RequestOptions = options.RequestOptions
	}
	if options.Template != "" {
		out.Template = options.Template
	}
	if len(options.PromptTemplates) > 0 {
		merged := make(map[string]core.PromptTemplate, len(defaults.PromptTemplates)+len(options.PromptTemplates))
		for k, v := range defaults.PromptTemplates {
			merged[k] = v
		}
		for k, v := range options.PromptTemplates {
			merged[k] = v
		}
		out.PromptTemplates = merged
	}
	if options.TemplateMessages != nil {
		out.TemplateMessages = options.TemplateMessages
	}
	if options.Logger != nil {
		out.Logger = options.Logger
	}
	if options.LLMRequestHook != nil {
		out.LLMRequestHook = options.LLMRequestHook
	}
	if options.APIKey != "" {
		out.APIKey = options.APIKey
	}
	if options.APIKeyLocation != "" {
		out.APIKeyLocation = options.APIKeyLocation
	}
	if len(options.EnvSecretLocations) > 0 {
		out.EnvSecretLocations = options.EnvSecretLocations
	}
	if options.APIBase != "" {
		out.APIBase = options.APIBase
	}
	if options.OnPremProxyURL != nil {
		out.OnPremProxyURL = options.OnPremProxyURL
	}
	if options.AIGatewaySlug != "" {
		out.AIGatewaySlug = options.AIGatewaySlug
	}
	if options.CacheBehavior != nil {
		out.CacheBehavior = options.CacheBehavior
	}
	if options.Capabilities != nil {
		out.Capabilities = options.Capabilities
	}
	if len(options.Roles) > 0 {
		out.Roles = options.Roles
	}
	if options.UseLegacyCompletionsEndpoint {
		out.UseLegacyCompletionsEndpoint = true
	}
	if options.UseResponsesAPI {
		out.UseResponsesAPI = true
	}
	if options.StreamOptions {
		out.StreamOptions = true
	}
	if options.EmbeddingID != "" {
		out.EmbeddingID = options.EmbeddingID
	}
	if options.MaxEmbeddingChunkSize != 0 {
		out.MaxEmbeddingChunkSize = options.MaxEmbeddingChunkSize
	}
	if options.MaxEmbeddingBatchSize != 0 {
		out.MaxEmbeddingBatchSize = options.MaxEmbeddingBatchSize
	}
	if options.AccountID != "" {
		out.AccountID = options.AccountID
	}
	if options.Deployment != "" {
		out.Deployment = options.Deployment
	}
	if options.APIVersion != "" {
		out.APIVersion = options.APIVersion
	}
	if options.APIType != "" {
		out.APIType = options.APIType
	}
	if options.Profile != "" {
		out.Profile = options.Profile
	}
	if options.AccessKeyID != "" {
		out.AccessKeyID = options.AccessKeyID
	}
	if options.SecretAccessKey != "" {
		out.SecretAccessKey = options.SecretAccessKey
	}
	if options.Region != "" {
		out.Region = options.Region
	}
	if options.ProjectID != "" {
		out.ProjectID = options.ProjectID
	}
	if options.DeploymentID != "" {
		out.DeploymentID = options.DeploymentID
	}
	if options.Env != nil {
		out.Env = options.Env
	}
	if options.SourceFile != "" {
		out.SourceFile = options.SourceFile
	}
	if options.IsFromAutoDetect {
		out.IsFromAutoDetect = true
	}
	if len(options.ToolOverrides) > 0 {
		out.ToolOverrides = options.ToolOverrides
	}
	return out
}

// newProviderBase 按 BaseLLM 构造函数语义初始化公共字段。
func newProviderBase(providerName string, defaults, options core.LLMOptions) *providerBase {
	opts := mergeLLMOptions(defaults, options)
	b := &providerBase{
		ProviderNameValue:      providerName,
		Model:                  opts.Model,
		Title:                  opts.Title,
		UniqueID:               opts.UniqueID,
		BaseChatSystemMessage:  opts.BaseChatSystemMessage,
		BasePlanSystemMessage:  opts.BasePlanSystemMessage,
		BaseAgentSystemMessage: opts.BaseAgentSystemMessage,
		Template:               opts.Template,
		PromptTemplates:        opts.PromptTemplates,
		TemplateMessages:       opts.TemplateMessages,
		Logger:                 opts.Logger,
		LLMRequestHook:         opts.LLMRequestHook,
		APIKey:                 opts.APIKey,
		APIKeyLocation:         opts.APIKeyLocation,
		EnvSecretLocations:     opts.EnvSecretLocations,
		APIBase:                opts.APIBase,
		OnPremProxyURL:         opts.OnPremProxyURL,
		AIGatewaySlug:          opts.AIGatewaySlug,
		CacheBehavior:          opts.CacheBehavior,
		Capabilities:           opts.Capabilities,
		Roles:                  opts.Roles,
		AutocompleteOptions:    opts.AutocompleteOptions,
		Deployment:             opts.Deployment,
		APIVersion:             opts.APIVersion,
		APIType:                opts.APIType,
		Region:                 opts.Region,
		ProjectID:              opts.ProjectID,
		AccountID:              opts.AccountID,
		Profile:                opts.Profile,
		AccessKeyID:            opts.AccessKeyID,
		SecretAccessKey:        opts.SecretAccessKey,
		DeploymentID:           opts.DeploymentID,
		MaxStopWordsValue:      nil,
		SourceFile:             opts.SourceFile,
		IsFromAutoDetect:       opts.IsFromAutoDetect,
		ToolOverrides:          opts.ToolOverrides,
		UseResponsesAPI:        opts.UseResponsesAPI,
		Env:                    opts.Env,
		options:                opts,
		HTTPClient:             http.DefaultClient,
	}
	if b.Title == "" {
		b.Title = providerName
	}
	if b.UniqueID == "" {
		b.UniqueID = "None"
	}
	if opts.MaxStopWords != 0 {
		v := opts.MaxStopWords
		b.MaxStopWordsValue = &v
	}

	info := llm_info.FindLlmInfo(b.Model, providerName)
	b.DeclaredContextLength = opts.ContextLength
	if opts.ContextLength > 0 {
		b.ContextLengthValue = opts.ContextLength
	} else if info != nil {
		b.ContextLengthValue = info.ContextLength
	}

	co := core.CompletionOptions{}
	if opts.CompletionOptions != nil {
		co = *opts.CompletionOptions
	}
	if co.Model == "" {
		if b.Model != "" {
			co.Model = b.Model
		} else {
			co.Model = "gpt-4"
		}
	}
	if co.MaxTokens == nil {
		var maxTokens int
		if info != nil && info.MaxCompletionTokens > 0 {
			maxTokens = info.MaxCompletionTokens
			if quarter := b.ContextLength() / 4; quarter < maxTokens {
				maxTokens = quarter
			}
		} else {
			maxTokens = corellm.DefaultMaxOutputTokens(b.ContextLength())
		}
		co.MaxTokens = &maxTokens
	}
	b.CompletionOptions = co

	if b.APIBase != "" && !strings.HasSuffix(b.APIBase, "/") {
		b.APIBase += "/"
	}

	if opts.MaxEmbeddingBatchSize > 0 {
		b.MaxEmbeddingBatchSize = opts.MaxEmbeddingBatchSize
	} else {
		b.MaxEmbeddingBatchSize = corellm.DefaultMaxBatchSize
	}
	if opts.MaxEmbeddingChunkSize > 0 {
		b.MaxEmbeddingChunkSize = opts.MaxEmbeddingChunkSize
	} else {
		b.MaxEmbeddingChunkSize = corellm.DefaultMaxChunkSize
	}
	if opts.EmbeddingID != "" {
		b.EmbeddingID = opts.EmbeddingID
	} else {
		b.EmbeddingID = fmt.Sprintf("%s::%s::%d", providerName, b.Model, b.MaxEmbeddingChunkSize)
	}
	return b
}

// ProviderName 返回 provider 标识。
func (b *providerBase) ProviderName() string { return b.ProviderNameValue }

// UnderlyingProviderName 默认与 ProviderName 相同。
func (b *providerBase) UnderlyingProviderName() string { return b.ProviderNameValue }

// ContextLength 解析上下文窗口：显式声明 → 全局覆盖 → 模型目录 → 默认回退。
func (b *providerBase) ContextLength() int {
	if b.DeclaredContextLength > 0 {
		return b.DeclaredContextLength
	}
	if g := corellm.GetGlobalContextWindow(); g > 0 {
		return g
	}
	if b.ContextLengthValue > 0 {
		return b.ContextLengthValue
	}
	return corellm.DefaultContextLength
}

// KnownContextLength 返回配置/全局/目录已知的窗口，不含本地回退。
func (b *providerBase) KnownContextLength() int {
	if b.DeclaredContextLength > 0 {
		return b.DeclaredContextLength
	}
	if g := corellm.GetGlobalContextWindow(); g > 0 {
		return g
	}
	if b.ContextLengthValue > 0 {
		return b.ContextLengthValue
	}
	return 0
}

// parseCompletionOptions 合并实例默认补全参数与本次调用参数。
func (b *providerBase) parseCompletionOptions(options *core.LLMFullCompletionOptions) (core.CompletionOptions, bool, bool) {
	co := b.CompletionOptions
	if co.Model == "" {
		co.Model = b.Model
		if co.Model == "" {
			co.Model = "gpt-4"
		}
	}
	logEnabled := true
	if options != nil {
		if options.Log != nil {
			logEnabled = *options.Log
		}
		if options.Model != "" {
			co.Model = options.Model
		}
		mergeBaseCompletionOptions(&co.BaseCompletionOptions, options.BaseCompletionOptions)
	}
	if co.MaxTokens == nil {
		n := corellm.DefaultMaxOutputTokens(b.ContextLength())
		co.MaxTokens = &n
	}
	raw := co.Raw != nil && *co.Raw
	return co, logEnabled, raw
}

// mergeBaseCompletionOptions 用调用级参数覆盖实例默认参数（仅覆盖非 nil 字段）。
func mergeBaseCompletionOptions(dst *core.BaseCompletionOptions, src core.BaseCompletionOptions) {
	if src.Temperature != nil {
		dst.Temperature = src.Temperature
	}
	if src.TopP != nil {
		dst.TopP = src.TopP
	}
	if src.TopK != nil {
		dst.TopK = src.TopK
	}
	if src.MinP != nil {
		dst.MinP = src.MinP
	}
	if src.PresencePenalty != nil {
		dst.PresencePenalty = src.PresencePenalty
	}
	if src.FrequencyPenalty != nil {
		dst.FrequencyPenalty = src.FrequencyPenalty
	}
	if src.Mirostat != nil {
		dst.Mirostat = src.Mirostat
	}
	if src.Stop != nil {
		dst.Stop = src.Stop
	}
	if src.MaxTokens != nil {
		dst.MaxTokens = src.MaxTokens
	}
	if src.NumThreads != nil {
		dst.NumThreads = src.NumThreads
	}
	if src.UseMmap != nil {
		dst.UseMmap = src.UseMmap
	}
	if src.KeepAlive != nil {
		dst.KeepAlive = src.KeepAlive
	}
	if src.NumGpu != nil {
		dst.NumGpu = src.NumGpu
	}
	if src.Raw != nil {
		dst.Raw = src.Raw
	}
	if src.Stream != nil {
		dst.Stream = src.Stream
	}
	if src.Prediction != nil {
		dst.Prediction = src.Prediction
	}
	if len(src.Tools) > 0 {
		dst.Tools = src.Tools
	}
	if src.ToolChoice != nil {
		dst.ToolChoice = src.ToolChoice
	}
	if src.Reasoning != nil {
		dst.Reasoning = src.Reasoning
	}
	if src.ReasoningBudgetTokens != nil {
		dst.ReasoningBudgetTokens = src.ReasoningBudgetTokens
	}
	if src.ReasoningEffort != "" {
		dst.ReasoningEffort = src.ReasoningEffort
	}
	if src.ResponseFormat != nil {
		dst.ResponseFormat = src.ResponseFormat
	}
	if src.ContextManagement != nil {
		dst.ContextManagement = src.ContextManagement
	}
	if src.OpenAIRequestOptions != nil {
		dst.OpenAIRequestOptions = src.OpenAIRequestOptions
	}
	if src.PromptCaching != nil {
		dst.PromptCaching = src.PromptCaching
	}
}

// logEnd 记录一次交互结束状态（简化：只产出状态，不再落库）。
func (b *providerBase) logEnd(prompt, completion string, err error) string {
	if err == nil {
		return "success"
	}
	if util.IsAbortError(err) {
		return "cancelled"
	}
	return "error"
}

// StreamChat 实现 core.ILLM：优先模板化补全，否则走子类流式对话实现。
func (b *providerBase) StreamChat(
	ctx context.Context,
	messages []core.ChatMessage,
	options *core.LLMFullCompletionOptions,
	messageOptions *core.MessageOption,
	emit func(core.ChatMessage) error,
) (core.PromptLog, error) {
	co, _, raw := b.parseCompletionOptions(options)
	if messageOptions != nil && messageOptions.Precompiled {
		// 已预编译的消息直接透传。
	}
	log := core.PromptLog{ModelTitle: b.Title, ModelProvider: b.UnderlyingProviderName()}
	if b.Model != "" {
		log.ModelTitle = b.Title
	}
	prompt := b.formatChatMessages(messages)
	if b.TemplateMessages != nil && !raw {
		prompt = b.TemplateMessages(messages)
	}
	log.Prompt = prompt

	var completion strings.Builder
	var err error
	if b.TemplateMessages != nil {
		err = b.streamCompleteHook(ctx, prompt, co, func(chunk string) error {
			completion.WriteString(chunk)
			return emit(core.ChatMessage{Role: "assistant", Content: chunk})
		})
	} else if b.streamChatHook != nil {
		err = b.streamChatHook(ctx, messages, co, func(msg core.ChatMessage) error {
			if msg.Role == "assistant" {
				completion.WriteString(util.RenderChatMessage(msg))
			}
			return emit(msg)
		})
	} else {
		err = errors.New("You must either implement templateMessages or _streamChat")
	}
	log.Completion = completion.String()
	return log, err
}

// StreamComplete 实现 core.ILLM。
func (b *providerBase) StreamComplete(
	ctx context.Context,
	prompt string,
	options *core.LLMFullCompletionOptions,
	emit func(string) error,
) (core.PromptLog, error) {
	co, _, _ := b.parseCompletionOptions(options)
	log := core.PromptLog{ModelTitle: b.Title, ModelProvider: b.UnderlyingProviderName(), Prompt: prompt}
	var completion strings.Builder
	var err error
	if b.streamCompleteHook != nil {
		err = b.streamCompleteHook(ctx, prompt, co, func(chunk string) error {
			completion.WriteString(chunk)
			return emit(chunk)
		})
	} else {
		err = errors.New("Not implemented")
	}
	log.Completion = completion.String()
	return log, err
}

// Complete 实现 core.ILLM。
func (b *providerBase) Complete(
	ctx context.Context,
	prompt string,
	options *core.LLMFullCompletionOptions,
) (string, error) {
	co, _, _ := b.parseCompletionOptions(options)
	if b.completeHook != nil {
		return b.completeHook(ctx, prompt, co)
	}
	if b.streamCompleteHook == nil {
		return "", errors.New("Not implemented")
	}
	var completion strings.Builder
	err := b.streamCompleteHook(ctx, prompt, co, func(chunk string) error {
		completion.WriteString(chunk)
		return nil
	})
	return completion.String(), err
}

// StreamFim 实现 core.ILLM。
func (b *providerBase) StreamFim(
	ctx context.Context,
	prefix, suffix string,
	options *core.LLMFullCompletionOptions,
	emit func(string) error,
) (core.PromptLog, error) {
	co, _, _ := b.parseCompletionOptions(options)
	log := core.PromptLog{
		ModelTitle:    b.Title,
		ModelProvider: b.UnderlyingProviderName(),
		Prompt:        fmt.Sprintf("Prefix: %s\nSuffix: %s", prefix, suffix),
	}
	if b.streamFimHook == nil {
		return log, errors.New("Not implemented")
	}
	var completion strings.Builder
	err := b.streamFimHook(ctx, prefix, suffix, co, func(chunk string) error {
		completion.WriteString(chunk)
		return emit(chunk)
	})
	log.Completion = completion.String()
	return log, err
}

// Chat 实现 core.ILLM：聚合 streamChat 的 assistant 文本。
func (b *providerBase) Chat(
	ctx context.Context,
	messages []core.ChatMessage,
	options *core.LLMFullCompletionOptions,
) (core.ChatMessage, error) {
	var completion strings.Builder
	_, err := b.StreamChat(ctx, messages, options, nil, func(msg core.ChatMessage) error {
		if msg.Role == "thinking" {
			return nil
		}
		completion.WriteString(util.RenderChatMessage(msg))
		return nil
	})
	return core.ChatMessage{Role: "assistant", Content: completion.String()}, err
}

// CompileChatMessages 实现 core.ILLM：按上下文预算裁剪历史消息。
func (b *providerBase) CompileChatMessages(
	_ context.Context,
	messages []core.ChatMessage,
	options core.LLMFullCompletionOptions,
) (core.CompiledChatMessagesReport, error) {
	co, _, _ := b.parseCompletionOptions(&options)
	maxTokens := corellm.DefaultMaxOutputTokens(b.ContextLength())
	if co.MaxTokens != nil {
		maxTokens = *co.MaxTokens
	}
	var knownPtr *int
	if known := b.KnownContextLength(); known > 0 {
		knownPtr = &known
	}
	return corellm.CompileChatMessages(corellm.CompileChatMessagesArgs{
		ModelName:          co.Model,
		Msgs:               messages,
		KnownContextLength: knownPtr,
		MaxTokens:          maxTokens,
		SupportsImages:     b.SupportsImages(),
		Tools:              co.Tools,
	})
}

// Embed 实现 core.ILLM：按批次大小分批调用 embedHook。
func (b *providerBase) Embed(ctx context.Context, chunks []string) ([][]float64, error) {
	if b.embedHook == nil {
		return nil, fmt.Errorf("Embedding is not supported for provider type %s", b.ProviderNameValue)
	}
	batchSize := b.MaxEmbeddingBatchSize
	if batchSize <= 0 {
		batchSize = 64
	}
	var out [][]float64
	for i := 0; i < len(chunks); i += batchSize {
		end := i + batchSize
		if end > len(chunks) {
			end = len(chunks)
		}
		batch := chunks[i:end]
		if len(batch) == 0 {
			continue
		}
		embeddings, err := b.embedHook(ctx, batch)
		if err != nil {
			return nil, err
		}
		out = append(out, embeddings...)
	}
	return out, nil
}

// Rerank 实现 core.ILLM。
func (b *providerBase) Rerank(ctx context.Context, query string, chunks []core.Chunk) ([]float64, error) {
	if b.rerankHook == nil {
		return nil, fmt.Errorf("Reranking is not supported for provider type %s", b.ProviderNameValue)
	}
	return b.rerankHook(ctx, query, chunks)
}

// CountTokens 用本模型名估算 token 数（与 core/llm.BaseLLM 一致）。
func (b *providerBase) CountTokens(text string) int {
	return corellm.CountTokens(text, b.Model)
}

// SupportsImages 判断模型是否支持图片输入。
func (b *providerBase) SupportsImages() bool {
	if b.supportsImagesHook != nil {
		return b.supportsImagesHook()
	}
	return corellm.ModelSupportsImages(b.ProviderNameValue, b.Model, b.Title, b.Capabilities)
}

// SupportsCompletions 判断是否支持 /completions 旧式补全端点。
func (b *providerBase) SupportsCompletions() bool {
	if b.supportsCompletionsHook != nil {
		return b.supportsCompletionsHook()
	}
	return b.defaultSupportsCompletions()
}

// defaultSupportsCompletions 是 BaseLLM 的默认实现。
func (b *providerBase) defaultSupportsCompletions() bool {
	name := b.ProviderNameValue
	if name == "openai" || name == "azure" {
		if strings.Contains(b.APIBase, "api.groq.com") ||
			strings.Contains(b.APIBase, "api.mistral.ai") ||
			strings.Contains(b.APIBase, ":1337") ||
			strings.Contains(b.APIBase, "integrate.api.nvidia.com") {
			return false
		}
	}
	if name == "groq" || name == "mistral" || name == "deepseek" {
		return false
	}
	return true
}

// SupportsPrefill 判断是否支持 assistant 前缀预填。
func (b *providerBase) SupportsPrefill() bool {
	if b.supportsPrefillHook != nil {
		return b.supportsPrefillHook()
	}
	return b.defaultSupportsPrefill()
}

func (b *providerBase) defaultSupportsPrefill() bool {
	switch b.ProviderNameValue {
	case "ollama", "anthropic", "mistral":
		return true
	}
	return false
}

// SupportsFim 判断是否支持 FIM。
func (b *providerBase) SupportsFim() bool {
	if b.supportsFimHook != nil {
		return b.supportsFimHook()
	}
	return false
}

// ListModels 实现 core.ILLM。
func (b *providerBase) ListModels(ctx context.Context) ([]string, error) {
	if b.listModelsHook != nil {
		return b.listModelsHook(ctx)
	}
	return []string{}, nil
}

// GetConfigurationStatus 默认返回 valid。
func (b *providerBase) GetConfigurationStatus() core.LLMConfigurationStatuses {
	if b.statusHook != nil {
		return b.statusHook()
	}
	return corellm.LLMConfigurationStatusValid
}

// RenderPromptTemplate 与 core/llm.BaseLLM 一致：字符串走 handlebars，函数模板注入能力开关。
func (b *providerBase) RenderPromptTemplate(
	template core.PromptTemplate,
	history []core.ChatMessage,
	otherData map[string]string,
	canPutWordsInModelsMouth bool,
) any {
	if s, ok := template.(string); ok {
		data := map[string]string{}
		for key, value := range otherData {
			data[key] = value
		}
		if len(history) > 0 && history[0].Role == "system" {
			if content, ok := history[0].Content.(string); ok {
				data["system_message"] = content
			}
		}
		rendered, err := handlebars.RenderTemplatedString(s, data, nil, func(string) (string, error) { return "", nil }, func(string) (string, bool) { return "", false })
		if err != nil {
			return s
		}
		return rendered
	}
	fn, ok := template.(core.PromptTemplateFunction)
	if !ok {
		return template
	}
	merged := map[string]string{}
	for key, value := range otherData {
		merged[key] = value
	}
	merged["supportsCompletions"] = boolString(b.SupportsCompletions())
	merged["supportsPrefill"] = boolString(b.SupportsPrefill())
	rendered := fn(history, merged)
	if messages, ok := rendered.([]core.ChatMessage); ok && len(messages) > 0 && !canPutWordsInModelsMouth {
		last := messages[len(messages)-1]
		if last.Role == "assistant" {
			if templateMessages := corellm.AutodetectTemplateFunction(b.Model, b.ProviderNameValue, corellm.AutodetectTemplateType(b.Model)); templateMessages != nil {
				return templateMessages(messages)
			}
		}
	}
	return rendered
}

func boolString(value bool) string {
	if value {
		return "true"
	}
	return "false"
}

// formatChatMessages 把消息列表格式化成 `<role>\ncontent\n\n` 文本。
func (b *providerBase) formatChatMessages(messages []core.ChatMessage) string {
	var sb strings.Builder
	for _, msg := range messages {
		sb.WriteString(formatChatMessage(msg))
	}
	return sb.String()
}

func formatChatMessage(msg core.ChatMessage) string {
	content := util.RenderChatMessage(msg)
	if msg.Role == "assistant" && len(msg.ToolCalls) > 0 {
		var parts []string
		for _, tc := range msg.ToolCalls {
			name, args := "", ""
			if tc.Function != nil {
				name = tc.Function.Name
				args = tc.Function.Arguments
			}
			parts = append(parts, fmt.Sprintf("%s(%s)", name, args))
		}
		content += "\n" + strings.Join(parts, "\n")
	}
	return fmt.Sprintf("<%s>\n%s\n\n", msg.Role, content)
}

// requestContext 构造 HTTP 请求并发起调用。
func (b *providerBase) newRequest(
	ctx context.Context,
	method, urlStr string,
	headers map[string]string,
	body []byte,
) (*http.Request, error) {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, urlStr, reader)
	if err != nil {
		return nil, err
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	return req, nil
}

// fetch 发送请求并做错误映射（对应 BaseLLM.fetch）。
func (b *providerBase) fetch(
	ctx context.Context,
	method, urlStr string,
	headers map[string]string,
	body []byte,
) (*http.Response, error) {
	if b.RequestOptions != nil {
		for k, v := range b.RequestOptions.Headers {
			if _, exists := headers[k]; !exists {
				headers[k] = v
			}
		}
	}
	req, err := b.newRequest(ctx, method, urlStr, headers, body)
	if err != nil {
		return nil, err
	}
	client := b.HTTPClient
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, mapNetworkError(err)
	}
	if !respIsOK(resp) {
		if resp.StatusCode == 499 {
			return resp, nil
		}
		return nil, b.parseError(resp)
	}
	return resp, nil
}

func respIsOK(resp *http.Response) bool {
	return resp.StatusCode >= 200 && resp.StatusCode < 300
}

// mapNetworkError 将底层连接错误映射为更友好的提示。
func mapNetworkError(err error) error {
	msg := err.Error()
	if strings.Contains(msg, "/api/tags") {
		return fmt.Errorf("Error fetching tags: %s", msg)
	}
	if strings.Contains(msg, "http://127.0.0.1:11434") || strings.Contains(msg, "127.0.0.1:11434") {
		if util.IsOllamaInstalled() {
			return errors.New("Unable to connect to local Ollama instance. Ollama may not be running.")
		}
		return errors.New("Unable to connect to local Ollama instance. Ollama may not be installed or may not running.")
	}
	if strings.Contains(msg, "http://localhost:8000") || strings.Contains(msg, "localhost:8000") {
		return errors.New("Unable to connect to local Lemonade instance. Please ensure Lemonade is running. Visit http://lemonade-server.ai for setup instructions.")
	}
	return err
}

// parseError 读取错误响应体并转换成带状态信息的错误。
func (b *providerBase) parseError(resp *http.Response) error {
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	text := string(raw)
	headers := map[string]string{}
	for name, values := range resp.Header {
		if len(values) > 0 {
			headers[strings.ToLower(name)] = values[0]
		}
	}
	httpErr := &HTTPStatusError{
		StatusCode: resp.StatusCode,
		StatusText: resp.Status,
		URL:        resp.Request.URL.String(),
		Headers:    headers,
	}
	respURL := httpErr.URL

	if resp.StatusCode == 404 && !strings.Contains(respURL, "/v1") {
		var parsed map[string]any
		if json.Unmarshal(raw, &parsed) == nil {
			errMsg, _ := parsed["error"].(string)
			if errMsg == "" {
				errMsg, _ = parsed["message"].(string)
			}
			errMsg = strings.ReplaceAll(errMsg, "\"", "'")
			modelRE := regexp.MustCompile(`model '(.*)' not found`)
			if m := modelRE.FindStringSubmatch(errMsg); len(m) > 1 && strings.Contains(respURL, "127.0.0.1:11434") {
				httpErr.Body = fmt.Sprintf("The model \"%s\" was not found. To download it, run `ollama run %s`.", m[1], m[1])
				return httpErr
			}
		}
		if strings.Contains(text, "/api/chat") {
			text = "The /api/chat endpoint was not found. This may mean that you are using an older version of Ollama that does not support /api/chat. Upgrading to the latest version will solve the issue."
		} else {
			text = "This may mean that you forgot to add '/v1' to the end of your 'apiBase' in config.json."
		}
	} else if resp.StatusCode == 404 && strings.Contains(respURL, "api.openai.com") {
		text = "You may need to add pre-paid credits before using the OpenAI API."
	} else if resp.StatusCode == 401 && (strings.Contains(respURL, "api.mistral.ai") || strings.Contains(respURL, "codestral.mistral.ai")) {
		if strings.Contains(respURL, "codestral.mistral.ai") {
			httpErr.Body = "You are using a Mistral API key, which is not compatible with the Codestral API. Please either obtain a Codestral API key, or use the Mistral API by setting 'apiBase' to 'https://api.mistral.ai/v1' in config.json."
			return httpErr
		}
		httpErr.Body = "You are using a Codestral API key, which is not compatible with the Mistral API. Please either obtain a Mistral API key, or use the the Codestral API by setting 'apiBase' to 'https://codestral.mistral.ai/v1' in config.json."
		return httpErr
	}
	httpErr.Body = fmt.Sprintf("HTTP %d %s from %s\n\n%s", resp.StatusCode, resp.Status, respURL, text)
	return httpErr
}

// readJSON 解码响应体到目标结构。
func readJSON(resp *http.Response, target any) error {
	defer resp.Body.Close()
	decoder := json.NewDecoder(resp.Body)
	decoder.UseNumber()
	return decoder.Decode(target)
}

// streamSSE 逐条回调 SSE 的 data 负载（JSON 或 [DONE] 之外的内容）。
func streamSSE(resp *http.Response, onData func(data []byte) error) error {
	defer resp.Body.Close()
	scanner := bufio.NewScanner(resp.Body)
	// 单条 SSE data 可能较长（工具调用参数），放宽扫描缓冲。
	scanner.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
	for scanner.Scan() {
		line := strings.TrimRight(scanner.Text(), "\r")
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if payload == "" || payload == "[DONE]" {
			continue
		}
		if err := onData([]byte(payload)); err != nil {
			return err
		}
	}
	return scanner.Err()
}

// ---- OpenAI ----

// OpenAI 是 OpenAI 官方与所有 OpenAI 兼容 provider 的基类。
type OpenAI struct {
	*providerBase

	UseLegacyCompletionsEndpoint *bool

	SupportsReasoningField        bool
	SupportsReasoningDetailsField bool
	SupportsReasoningContentField bool

	// UseOpenAIAdapterFor 声明走 openai-adapters 的请求路径（TS protected 字段）。
	UseOpenAIAdapterFor []string

	// MaxStopWords 覆盖停止词上限；nil 表示未设置。
	MaxStopWords *int

	// 子类覆盖点（nil 时沿用 OpenAI 默认行为）。
	ConvertModelNameFn        func(model string) string
	ConvertArgsFn             func(o *OpenAI, options core.CompletionOptions, messages []core.ChatMessage) map[string]any
	ModifyChatBodyFn          func(o *OpenAI, body map[string]any) map[string]any
	GetHeadersFn              func(o *OpenAI) map[string]string
	ExtraBodyPropertiesFn     func(o *OpenAI) map[string]any
	SupportsPredictionFn      func(o *OpenAI, model string) bool
	SupportsReasoningEffortFn func(o *OpenAI, model string) bool
	SupportsFimFn             func(o *OpenAI) bool
	EmbedFn                   func(o *OpenAI, ctx context.Context, chunks []string) ([][]float64, error)
	StreamFimFn               func(o *OpenAI, ctx context.Context, prefix, suffix string, options core.CompletionOptions, emit func(string) error) error
	RerankFn                  func(o *OpenAI, ctx context.Context, query string, chunks []core.Chunk) ([]float64, error)
	StreamChatFn              func(o *OpenAI, ctx context.Context, messages []core.ChatMessage, options core.CompletionOptions, emit func(core.ChatMessage) error) error
	ListModelsFn              func(o *OpenAI, ctx context.Context) ([]string, error)
	SupportsCompletionsFn     func(o *OpenAI) bool
	SupportsPrefillFn         func(o *OpenAI) bool
}

// OpenAIDefaultOptions 是 openai provider 的默认选项。
func OpenAIDefaultOptions() core.LLMOptions {
	maxBatch := 128
	return core.LLMOptions{
		APIBase:               "https://api.openai.com/v1/",
		MaxEmbeddingBatchSize: maxBatch,
	}
}

// NewOpenAI 用 openai 默认值创建实例。
func NewOpenAI(options core.LLMOptions) *OpenAI {
	return NewOpenAIWithDefaults("openai", OpenAIDefaultOptions(), options)
}

// NewOpenAIWithDefaults 合并子类默认选项后创建 OpenAI 实例（子类构造函数使用）。
func NewOpenAIWithDefaults(providerName string, defaults core.LLMOptions, options core.LLMOptions) *OpenAI {
	base := newProviderBase(providerName, defaults, options)
	o := &OpenAI{
		providerBase:        base,
		UseOpenAIAdapterFor: []string{"chat", "embed", "list", "rerank", "streamChat", "streamFim"},
	}
	if options.UseLegacyCompletionsEndpoint {
		v := true
		o.UseLegacyCompletionsEndpoint = &v
	}
	if options.APIVersion != "" {
		o.APIVersion = options.APIVersion
	} else {
		o.APIVersion = "2023-07-01-preview"
	}
	o.wireHooks()
	return o
}

// wireHooks 把 OpenAI 的实现接入基类公共方法。
func (o *OpenAI) wireHooks() {
	o.streamChatHook = func(ctx context.Context, messages []core.ChatMessage, options core.CompletionOptions, emit func(core.ChatMessage) error) error {
		if o.StreamChatFn != nil {
			return o.StreamChatFn(o, ctx, messages, options, emit)
		}
		return o.streamChatInternal(ctx, messages, options, emit)
	}
	o.streamCompleteHook = func(ctx context.Context, prompt string, options core.CompletionOptions, emit func(string) error) error {
		return o.streamCompleteInternal(ctx, prompt, options, emit)
	}
	o.completeHook = func(ctx context.Context, prompt string, options core.CompletionOptions) (string, error) {
		return o.completeInternal(ctx, prompt, options)
	}
	o.streamFimHook = func(ctx context.Context, prefix, suffix string, options core.CompletionOptions, emit func(string) error) error {
		if o.StreamFimFn != nil {
			return o.StreamFimFn(o, ctx, prefix, suffix, options, emit)
		}
		return o.streamFimInternal(ctx, prefix, suffix, options, emit)
	}
	o.embedHook = func(ctx context.Context, chunks []string) ([][]float64, error) {
		if o.EmbedFn != nil {
			return o.EmbedFn(o, ctx, chunks)
		}
		return o.embedInternal(ctx, chunks)
	}
	o.rerankHook = func(ctx context.Context, query string, chunks []core.Chunk) ([]float64, error) {
		if o.RerankFn != nil {
			return o.RerankFn(o, ctx, query, chunks)
		}
		return nil, fmt.Errorf("Reranking is not supported for provider type %s", o.ProviderNameValue)
	}
	o.listModelsHook = func(ctx context.Context) ([]string, error) {
		if o.ListModelsFn != nil {
			return o.ListModelsFn(o, ctx)
		}
		return o.listModelsInternal(ctx)
	}
	o.supportsFimHook = func() bool {
		if o.SupportsFimFn != nil {
			return o.SupportsFimFn(o)
		}
		return false
	}
	o.supportsCompletionsHook = func() bool {
		if o.SupportsCompletionsFn != nil {
			return o.SupportsCompletionsFn(o)
		}
		return o.defaultSupportsCompletions()
	}
	o.supportsPrefillHook = func() bool {
		if o.SupportsPrefillFn != nil {
			return o.SupportsPrefillFn(o)
		}
		return o.defaultSupportsPrefill()
	}
}

// DefaultStreamChat 暴露 OpenAI 默认的流式对话实现给子类 StreamChatFn 回退使用。
func (o *OpenAI) DefaultStreamChat(ctx context.Context, messages []core.ChatMessage, options core.CompletionOptions, emit func(core.ChatMessage) error) error {
	return o.streamChatInternal(ctx, messages, options, emit)
}

// shouldUseOpenAIAdapter 判断某条请求路径是否声明走 adapter（UseOpenAIAdapterFor）。
func (o *OpenAI) shouldUseOpenAIAdapter(requestType string) bool {
	for _, item := range o.UseOpenAIAdapterFor {
		if item == "*" || item == requestType {
			return true
		}
	}
	return false
}

// IsOSeriesOrGpt5PlusModel 判断是否 o 系列或 gpt-5+ 模型。
func (o *OpenAI) IsOSeriesOrGpt5PlusModel(model string) bool {
	if model == "" {
		return false
	}
	if oSeriesRE.MatchString(model) {
		return true
	}
	return gpt5PlusRE.MatchString(model)
}

var (
	oSeriesRE  = regexp.MustCompile(`^o[0-9]+`)
	gpt5PlusRE = regexp.MustCompile(`gpt-[5-9]`)
)

// SupportsReasoningEffort 仅 o 系列 / gpt-5+ 接受 reasoning_effort。
func (o *OpenAI) SupportsReasoningEffort(model string) bool {
	if o.SupportsReasoningEffortFn != nil {
		return o.SupportsReasoningEffortFn(o, model)
	}
	return o.IsOSeriesOrGpt5PlusModel(model)
}

// SupportsPrediction 判断模型是否支持 prediction。
func (o *OpenAI) SupportsPrediction(model string) bool {
	if o.SupportsPredictionFn != nil {
		return o.SupportsPredictionFn(o, model)
	}
	for _, m := range []string{"gpt-4o-mini", "gpt-4o", "mistral-large", "Fast-Apply"} {
		if strings.Contains(model, m) {
			return true
		}
	}
	return false
}

// ExtraBodyProperties 返回附加到请求体的字段。
func (o *OpenAI) ExtraBodyProperties() map[string]any {
	if o.ExtraBodyPropertiesFn != nil {
		return o.ExtraBodyPropertiesFn(o)
	}
	return map[string]any{}
}

func (o *OpenAI) isFireworksAiModel(model string) bool {
	return strings.HasPrefix(model, "accounts/fireworks/models")
}

// IsOfficialOpenAIAPI 判断是否官方 OpenAI 端点（apiType 为 azure 时否）。
func (o *OpenAI) IsOfficialOpenAIAPI() bool {
	if o.APIType == "azure" || o.APIBase == "" {
		return false
	}
	u, err := url.Parse(o.APIBase)
	if err != nil {
		return false
	}
	return u.Host == "api.openai.com"
}

// GetMaxStopWords 返回停止词上限；-1 表示不限。
func (o *OpenAI) GetMaxStopWords() int {
	if o.MaxStopWords != nil {
		return *o.MaxStopWords
	}
	if o.MaxStopWordsValue != nil {
		return *o.MaxStopWordsValue
	}
	u, err := url.Parse(o.APIBase)
	if err != nil {
		u = &url.URL{}
	}
	if u.Host == "api.deepseek.com" {
		return 16
	}
	if u.Port() == "1337" || u.Host == "api.openai.com" || u.Host == "api.groq.com" || o.APIType == "azure" {
		return 4
	}
	return -1
}

// GetHeaders 返回请求头。
func (o *OpenAI) GetHeaders() map[string]string {
	if o.GetHeadersFn != nil {
		return o.GetHeadersFn(o)
	}
	headers := map[string]string{"Content-Type": "application/json"}
	if o.APIKey != "" {
		headers["Authorization"] = "Bearer " + o.APIKey
	}
	headers["api-key"] = o.APIKey
	return headers
}

// ConvertModelName 转换模型名（子类可覆盖）。
func (o *OpenAI) ConvertModelName(model string) string {
	if o.ConvertModelNameFn != nil {
		return o.ConvertModelNameFn(model)
	}
	return model
}

// GetEndpoint 构造 API 端点 URL。
func (o *OpenAI) GetEndpoint(endpoint string) (*url.URL, error) {
	if o.APIBase == "" {
		return nil, errors.New("No API base URL provided. Please set the 'apiBase' option in config.yaml")
	}
	if strings.Contains(o.APIType, "azure") {
		isAzureOpenAI := o.APIType == "azure-openai" || o.APIType == "azure"
		path := endpoint
		if isAzureOpenAI {
			path = fmt.Sprintf("openai/deployments/%s/%s", o.Deployment, endpoint)
		}
		version := ""
		if o.APIVersion != "" {
			version = "?api-version=" + o.APIVersion
		}
		return url.Parse(o.APIBase + path + version)
	}
	base := o.APIBase
	return url.Parse(base + endpoint)
}

// ConvertArgs 构造 Chat Completions 请求体。
func (o *OpenAI) ConvertArgs(options core.CompletionOptions, messages []core.ChatMessage) map[string]any {
	if o.ConvertArgsFn != nil {
		return o.ConvertArgsFn(o, options, messages)
	}
	return o.defaultConvertArgs(options, messages)
}

// DefaultConvertArgs 暴露 OpenAI 的默认请求体构造给子类 ConvertArgsFn 复用。
func (o *OpenAI) DefaultConvertArgs(options core.CompletionOptions, messages []core.ChatMessage) map[string]any {
	return o.defaultConvertArgs(options, messages)
}

func (o *OpenAI) defaultConvertArgs(options core.CompletionOptions, messages []core.ChatMessage) map[string]any {
	model := options.Model
	includeReasoningEffort := o.SupportsReasoningEffort(model) || options.ReasoningEffort != ""
	body := toChatBodyLocal(messages, options, chatBodyFlags{
		includeReasoningField:        o.SupportsReasoningField,
		includeReasoningDetailsField: o.SupportsReasoningDetailsField,
		includeReasoningContentField: o.SupportsReasoningContentField,
		includeReasoningEffortField:  includeReasoningEffort,
	})

	if stop, ok := body["stop"].([]string); ok {
		if limit := o.GetMaxStopWords(); limit >= 0 && len(stop) > limit {
			body["stop"] = stop[:limit]
		}
	}

	if o.IsOSeriesOrGpt5PlusModel(model) {
		body["max_completion_tokens"] = options.MaxTokens
		delete(body, "max_tokens")
		body["messages"] = formatMessageForO1OrGpt5(body["messages"].([]map[string]any))
	}

	if o.IsOfficialOpenAIAPI() {
		if opts := options.OpenAIRequestOptions; opts != nil {
			if opts.Store != nil {
				body["store"] = *opts.Store
			}
			if opts.PromptCacheKey != "" {
				body["prompt_cache_key"] = opts.PromptCacheKey
			}
			if opts.ServiceTier != "" {
				body["service_tier"] = opts.ServiceTier
			}
		}
	}

	if options.Prediction != nil && o.SupportsPrediction(model) {
		if pp := options.PresencePenalty; pp != nil && *pp != 0 {
			delete(body, "presence_penalty")
		}
		if fp := options.FrequencyPenalty; fp != nil && *fp != 0 {
			delete(body, "frequency_penalty")
		}
		delete(body, "max_completion_tokens")
		body["prediction"] = predictionToMap(*options.Prediction)
	}
	return body
}

func predictionToMap(p core.Prediction) map[string]any {
	return map[string]any{"type": p.Type, "content": p.Content}
}

func formatMessageForO1OrGpt5(messages []map[string]any) []map[string]any {
	out := make([]map[string]any, len(messages))
	for i, message := range messages {
		if message["role"] == "system" {
			clone := make(map[string]any, len(message))
			for k, v := range message {
				clone[k] = v
			}
			clone["role"] = "developer"
			out[i] = clone
			continue
		}
		out[i] = message
	}
	return out
}

// ModifyChatBody 对请求体做 provider 级修改（如 o 系列字段、并行工具调用开关）。
func (o *OpenAI) ModifyChatBody(body map[string]any) map[string]any {
	if o.ModifyChatBodyFn != nil {
		return o.ModifyChatBodyFn(o, body)
	}
	return o.defaultModifyChatBody(body)
}

func (o *OpenAI) defaultModifyChatBody(body map[string]any) map[string]any {
	model, _ := body["model"].(string)
	if stop, ok := body["stop"].([]string); ok {
		if limit := o.GetMaxStopWords(); limit >= 0 && len(stop) > limit {
			body["stop"] = stop[:limit]
		}
	}
	if o.IsOSeriesOrGpt5PlusModel(model) {
		if maxTokens, ok := body["max_tokens"]; ok {
			body["max_completion_tokens"] = maxTokens
			delete(body, "max_tokens")
		}
		if messages, ok := body["messages"].([]map[string]any); ok {
			body["messages"] = formatMessageForO1OrGpt5(messages)
		}
	}
	if _, hasPrediction := body["prediction"]; hasPrediction && o.SupportsPrediction(model) {
		if pp, ok := body["presence_penalty"].(float64); ok && pp != 0 {
			delete(body, "presence_penalty")
		}
		if fp, ok := body["frequency_penalty"].(float64); ok && fp != 0 {
			delete(body, "frequency_penalty")
		}
		delete(body, "max_completion_tokens")
	}
	if tools, ok := body["tools"].([]map[string]any); ok && len(tools) > 0 {
		if o.isFireworksAiModel(model) {
			body["parallel_tool_calls"] = true
		}
		if !strings.HasPrefix(model, "o3") {
			body["parallel_tool_calls"] = false
		}
	}
	return body
}

// streamChatInternal 是 OpenAI 的流式对话实现。
func (o *OpenAI) streamChatInternal(ctx context.Context, messages []core.ChatMessage, options core.CompletionOptions, emit func(core.ChatMessage) error) error {
	if !isChatOnlyModel(options.Model) && o.SupportsCompletions() &&
		(containsString(nonChatModels, options.Model) || o.isLegacyCompletionsEnabled() || (options.Raw != nil && *options.Raw)) {
		last := messages[len(messages)-1]
		return o.legacyStreamComplete(ctx, util.RenderChatMessage(last), options, func(content string) error {
			return emit(core.ChatMessage{Role: "assistant", Content: content})
		})
	}

	body := o.ConvertArgs(options, messages)
	// TS 只在走 openai adapter 的路径上应用 provider 级请求体修改。
	if o.shouldUseOpenAIAdapter("streamChat") {
		body = o.ModifyChatBody(body)
	}
	for k, v := range o.ExtraBodyProperties() {
		body[k] = v
	}

	endpoint, err := o.GetEndpoint("chat/completions")
	if err != nil {
		return err
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return err
	}
	resp, err := o.fetch(ctx, http.MethodPost, endpoint.String(), o.GetHeaders(), payload)
	if err != nil {
		return err
	}

	// 非流式响应
	if stream, ok := body["stream"].(bool); ok && !stream {
		if resp.StatusCode == 499 {
			return nil
		}
		var data map[string]any
		if err := readJSON(resp, &data); err != nil {
			return err
		}
		if choices, ok := data["choices"].([]any); ok && len(choices) > 0 {
			if choice, ok := choices[0].(map[string]any); ok {
				if message, ok := choice["message"].(map[string]any); ok {
					return emit(chatMessageFromWire(message))
				}
			}
		}
		return nil
	}

	return streamSSE(resp, func(data []byte) error {
		chunk, ok := fromChatCompletionChunkLocal(data)
		if !ok {
			return nil
		}
		return emit(chunk)
	})
}

func (o *OpenAI) isLegacyCompletionsEnabled() bool {
	if o.UseLegacyCompletionsEndpoint != nil {
		return *o.UseLegacyCompletionsEndpoint
	}
	return false
}

var nonChatModels = []string{
	"text-davinci-002", "text-davinci-003", "code-davinci-002", "text-ada-001",
	"text-babbage-001", "text-curie-001", "davinci", "curie", "babbage", "ada",
}

func isChatOnlyModel(model string) bool {
	return strings.HasPrefix(model, "gpt") || strings.HasPrefix(model, "o")
}

func containsString(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}

// streamCompleteInternal 走 streamChat 的文本补全。
func (o *OpenAI) streamCompleteInternal(ctx context.Context, prompt string, options core.CompletionOptions, emit func(string) error) error {
	messages := []core.ChatMessage{{Role: "user", Content: prompt}}
	return o.streamChatHook(ctx, messages, options, func(msg core.ChatMessage) error {
		return emit(util.RenderChatMessage(msg))
	})
}

// completeInternal 聚合 streamChat 结果。
func (o *OpenAI) completeInternal(ctx context.Context, prompt string, options core.CompletionOptions) (string, error) {
	var sb strings.Builder
	messages := []core.ChatMessage{{Role: "user", Content: prompt}}
	err := o.streamChatHook(ctx, messages, options, func(msg core.ChatMessage) error {
		sb.WriteString(util.RenderChatMessage(msg))
		return nil
	})
	return sb.String(), err
}

// legacyStreamComplete 走旧式 /completions 端点。
func (o *OpenAI) legacyStreamComplete(ctx context.Context, prompt string, options core.CompletionOptions, emit func(string) error) error {
	args := o.ConvertArgs(options, []core.ChatMessage{})
	args["prompt"] = prompt
	delete(args, "messages")
	args["stream"] = true
	for k, v := range o.ExtraBodyProperties() {
		args[k] = v
	}
	endpoint, err := o.GetEndpoint("completions")
	if err != nil {
		return err
	}
	payload, err := json.Marshal(args)
	if err != nil {
		return err
	}
	resp, err := o.fetch(ctx, http.MethodPost, endpoint.String(), o.GetHeaders(), payload)
	if err != nil {
		return err
	}
	return streamSSE(resp, func(data []byte) error {
		var value map[string]any
		if err := json.Unmarshal(data, &value); err != nil {
			return nil
		}
		if finish, _ := value["finish_reason"].(string); finish == "eos" {
			return nil
		}
		choices, _ := value["choices"].([]any)
		if len(choices) == 0 {
			return nil
		}
		choice, _ := choices[0].(map[string]any)
		if text, ok := choice["text"].(string); ok && text != "" {
			return emit(text)
		}
		return nil
	})
}

// streamFimInternal 走 FIM 端点。
func (o *OpenAI) streamFimInternal(ctx context.Context, prefix, suffix string, options core.CompletionOptions, emit func(string) error) error {
	endpoint, err := url.Parse(o.APIBase + "fim/completions")
	if err != nil {
		return err
	}
	body := map[string]any{
		"model":  options.Model,
		"prompt": prefix,
		"suffix": suffix,
		"stream": true,
	}
	if options.MaxTokens != nil {
		body["max_tokens"] = *options.MaxTokens
	}
	if options.Temperature != nil {
		body["temperature"] = *options.Temperature
	}
	if options.TopP != nil {
		body["top_p"] = *options.TopP
	}
	if options.FrequencyPenalty != nil {
		body["frequency_penalty"] = *options.FrequencyPenalty
	}
	if options.PresencePenalty != nil {
		body["presence_penalty"] = *options.PresencePenalty
	}
	if len(options.Stop) > 0 {
		body["stop"] = options.Stop
	}
	for k, v := range o.ExtraBodyProperties() {
		body[k] = v
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return err
	}
	headers := map[string]string{
		"Content-Type":  "application/json",
		"Accept":        "application/json",
		"x-api-key":     o.APIKey,
		"Authorization": "Bearer " + o.APIKey,
	}
	resp, err := o.fetch(ctx, http.MethodPost, endpoint.String(), headers, payload)
	if err != nil {
		return err
	}
	return streamSSE(resp, func(data []byte) error {
		var chunk map[string]any
		if err := json.Unmarshal(data, &chunk); err != nil {
			return nil
		}
		content := nestedString(chunk, "choices", 0, "delta", "content")
		if content != "" {
			return emit(content)
		}
		return nil
	})
}

// listModelsInternal 通过 GET /models 列出模型。
func (o *OpenAI) listModelsInternal(ctx context.Context) ([]string, error) {
	endpoint, err := o.GetEndpoint("models")
	if err != nil {
		return nil, err
	}
	resp, err := o.fetch(ctx, http.MethodGet, endpoint.String(), o.GetHeaders(), nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var data any
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return nil, err
	}
	var models []any
	switch v := data.(type) {
	case []any:
		models = v
	case map[string]any:
		models, _ = v["data"].([]any)
	}
	out := make([]string, 0, len(models))
	for _, item := range models {
		if m, ok := item.(map[string]any); ok {
			if id, ok := m["id"].(string); ok {
				out = append(out, id)
			}
		}
	}
	return out, nil
}

// getEmbedEndpoint 返回向量化端点。
func (o *OpenAI) getEmbedEndpoint() (*url.URL, error) {
	if o.APIBase == "" {
		return nil, errors.New("No API base URL provided. Please set the 'apiBase' option in config.yaml")
	}
	if o.APIType == "azure" {
		return url.Parse(fmt.Sprintf("%sopenai/deployments/%s/embeddings?api-version=%s", o.APIBase, o.Deployment, o.APIVersion))
	}
	return url.Parse(o.APIBase + "embeddings")
}

// embedInternal 调用 /embeddings 端点。
func (o *OpenAI) embedInternal(ctx context.Context, chunks []string) ([][]float64, error) {
	endpoint, err := o.getEmbedEndpoint()
	if err != nil {
		return nil, err
	}
	body := map[string]any{
		"input": chunks,
		"model": o.Model,
	}
	for k, v := range o.ExtraBodyProperties() {
		body[k] = v
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	headers := map[string]string{
		"Authorization": "Bearer " + o.APIKey,
		"Content-Type":  "application/json",
		"api-key":       o.APIKey,
	}
	resp, err := o.fetch(ctx, http.MethodPost, endpoint.String(), headers, payload)
	if err != nil {
		return nil, err
	}
	if !respIsOK(resp) {
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		return nil, errors.New(string(raw))
	}
	var data struct {
		Data []struct {
			Embedding []float64 `json:"embedding"`
		} `json:"data"`
	}
	if err := readJSON(resp, &data); err != nil {
		return nil, err
	}
	out := make([][]float64, 0, len(data.Data))
	for _, item := range data.Data {
		out = append(out, item.Embedding)
	}
	return out, nil
}

// ---- 本地精简转换器（等 internal/core/llm/openai_type_converters.go 落盘） ----

type chatBodyFlags struct {
	includeReasoningField        bool
	includeReasoningDetailsField bool
	includeReasoningContentField bool
	includeReasoningEffortField  bool
}

// toChatBodyLocal 对应 openaiTypeConverters.toChatBody 的 Go 精简版。
func toChatBodyLocal(messages []core.ChatMessage, options core.CompletionOptions, flags chatBodyFlags) map[string]any {
	wire := make([]map[string]any, 0, len(messages))
	for i, m := range messages {
		var prev *core.ChatMessage
		if i > 0 {
			prev = &messages[i-1]
		}
		if converted := toChatMessageLocal(m, options, prev, flags); converted != nil {
			wire = append(wire, converted)
		}
	}
	params := map[string]any{
		"messages": wire,
		"model":    options.Model,
		"stream":   true,
	}
	if options.Stream != nil {
		params["stream"] = *options.Stream
	}
	if options.MaxTokens != nil {
		params["max_tokens"] = *options.MaxTokens
	}
	if options.Temperature != nil {
		params["temperature"] = *options.Temperature
	}
	if options.TopP != nil {
		params["top_p"] = *options.TopP
	}
	if options.FrequencyPenalty != nil {
		params["frequency_penalty"] = *options.FrequencyPenalty
	}
	if options.PresencePenalty != nil {
		params["presence_penalty"] = *options.PresencePenalty
	}
	if len(options.Stop) > 0 {
		params["stop"] = options.Stop
	}
	if options.Prediction != nil {
		params["prediction"] = predictionToMap(*options.Prediction)
	}
	if options.ToolChoice != nil {
		params["tool_choice"] = map[string]any{
			"type": options.ToolChoice.Type,
			"function": map[string]any{
				"name": options.ToolChoice.Function.Name,
			},
		}
	}
	if options.ReasoningEffort != "" && flags.includeReasoningEffortField {
		params["reasoning_effort"] = options.ReasoningEffort
	}
	if rf := toOpenAIResponseFormat(options.ResponseFormat); rf != nil {
		params["response_format"] = rf
	}
	if len(options.Tools) > 0 {
		tools := make([]map[string]any, 0, len(options.Tools))
		for _, tool := range options.Tools {
			if tool.Type != "" && tool.Type != "function" {
				continue
			}
			function := map[string]any{
				"name": tool.Function.Name,
			}
			if tool.Function.Description != "" {
				function["description"] = tool.Function.Description
			}
			if tool.Function.Parameters != nil {
				function["parameters"] = tool.Function.Parameters
			}
			if tool.Function.Strict != nil {
				function["strict"] = *tool.Function.Strict
			}
			tools = append(tools, map[string]any{
				"type":     "function",
				"function": function,
			})
		}
		params["tools"] = tools
	}
	return params
}

func toOpenAIResponseFormat(responseFormat any) map[string]any {
	if responseFormat == nil {
		return nil
	}
	if s, ok := responseFormat.(string); ok {
		if s == "json" {
			return map[string]any{"type": "json_object"}
		}
		return nil
	}
	return map[string]any{
		"type":   "json_schema",
		"name":   "response",
		"strict": true,
		"schema": responseFormat,
	}
}

// toChatMessageLocal 对应 toChatMessage 的精简版（不含 materialize 附件内联）。
func toChatMessageLocal(message core.ChatMessage, options core.CompletionOptions, prev *core.ChatMessage, flags chatBodyFlags) map[string]any {
	switch message.Role {
	case "tool":
		return map[string]any{
			"role":         "tool",
			"content":      message.Content,
			"tool_call_id": message.ToolCallID,
		}
	case "system":
		return map[string]any{
			"role":    "system",
			"content": message.Content,
		}
	case "thinking":
		return nil
	case "assistant":
		msg := map[string]any{
			"role":    "assistant",
			"content": assistantContentToWire(message.Content),
		}
		if len(message.ToolCalls) > 0 {
			toolCalls := make([]map[string]any, 0, len(message.ToolCalls))
			for _, tc := range message.ToolCalls {
				function := tc.Function
				if function == nil {
					function = &core.ToolCallFunction{}
				}
				args := function.Arguments
				if args == "" {
					args = "{}"
				}
				toolType := tc.Type
				if toolType == "" {
					toolType = "function"
				}
				toolCalls = append(toolCalls, map[string]any{
					"id":   tc.ID,
					"type": toolType,
					"function": map[string]any{
						"name":      function.Name,
						"arguments": args,
					},
				})
			}
			msg["tool_calls"] = toolCalls
		}
		appendReasoningFieldsLocal(msg, options, prev, flags)
		return msg
	default:
		return map[string]any{
			"role":    "user",
			"content": userContentToWire(message.Content),
		}
	}
}

func assistantContentToWire(content any) any {
	switch v := content.(type) {
	case nil:
		return " "
	case string:
		if v == "" {
			return " "
		}
		return v
	case []core.MessagePart:
		return textPartsToWire(v)
	case []any:
		parts := make([]core.MessagePart, 0, len(v))
		for _, item := range v {
			if part, ok := item.(core.MessagePart); ok {
				parts = append(parts, part)
			}
		}
		return textPartsToWire(parts)
	default:
		return v
	}
}

func textPartsToWire(parts []core.MessagePart) []map[string]any {
	out := make([]map[string]any, 0, len(parts))
	for _, part := range parts {
		if part.Type == "text" {
			out = append(out, map[string]any{"type": "text", "text": part.Text})
		}
	}
	return out
}

func userContentToWire(content any) any {
	switch v := content.(type) {
	case nil:
		return " "
	case string:
		if v == "" {
			return " "
		}
		return v
	case []core.MessagePart:
		return partsToWire(v)
	case []any:
		parts := make([]core.MessagePart, 0, len(v))
		for _, item := range v {
			if part, ok := item.(core.MessagePart); ok {
				parts = append(parts, part)
			}
		}
		return partsToWire(parts)
	default:
		return v
	}
}

func partsToWire(parts []core.MessagePart) any {
	hasMedia := false
	for _, part := range parts {
		if part.Type != "text" {
			hasMedia = true
			break
		}
	}
	if !hasMedia {
		var sb strings.Builder
		for _, part := range parts {
			sb.WriteString(part.Text)
		}
		if sb.Len() == 0 {
			return " "
		}
		return sb.String()
	}
	out := make([]map[string]any, 0, len(parts))
	for _, part := range parts {
		switch part.Type {
		case "imageUrl":
			if part.ImageURL != nil {
				out = append(out, map[string]any{
					"type": "image_url",
					"image_url": map[string]any{
						"url":    part.ImageURL.URL,
						"detail": "auto",
					},
				})
			}
		case "audio":
			if part.Audio != nil {
				out = append(out, map[string]any{
					"type": "input_audio",
					"input_audio": map[string]any{
						"data":   part.Audio.Data,
						"format": part.Audio.Format,
					},
				})
			}
		case "attachment":
			if part.Attachment != nil {
				label := part.Attachment.Path
				if label == "" {
					label = part.Attachment.Name
				}
				if label == "" {
					label = part.Attachment.Ref
				}
				kindLabel := "File"
				if part.Attachment.Kind == "image" {
					kindLabel = "Image"
				}
				out = append(out, map[string]any{
					"type": "text",
					"text": fmt.Sprintf("[%s: %s]", kindLabel, label),
				})
			}
		default:
			if part.Type == "text" {
				out = append(out, map[string]any{"type": "text", "text": part.Text})
			}
		}
	}
	return out
}

func appendReasoningFieldsLocal(msg map[string]any, options core.CompletionOptions, prev *core.ChatMessage, flags chatBodyFlags) {
	includeReasoning := flags.includeReasoningField
	includeDetails := flags.includeReasoningDetailsField
	includeContent := flags.includeReasoningContentField
	if !includeReasoning && !includeDetails && !includeContent {
		return
	}
	hasThinking := prev != nil && prev.Role == "thinking"
	if includeContent {
		if hasThinking {
			msg["reasoning_content"] = util.StripImages(prev.Content)
		} else {
			msg["reasoning_content"] = ""
		}
	}
	if !hasThinking {
		return
	}
	var reasoningDetails any
	if prev.ReasoningDetails != nil {
		reasoningDetails = prev.ReasoningDetails
	} else if prev.Signature != "" {
		reasoningDetails = []map[string]any{{"signature": prev.Signature}}
	}
	if includeDetails && strings.Contains(options.Model, "claude") {
		hasSignature := false
		if list, ok := reasoningDetails.([]map[string]any); ok {
			for _, d := range list {
				if _, ok := d["signature"]; ok {
					hasSignature = true
					break
				}
			}
		}
		if !hasSignature {
			return
		}
	}
	if includeDetails && reasoningDetails != nil {
		msg["reasoning_details"] = reasoningDetails
	}
	if includeReasoning {
		msg["reasoning"] = util.StripImages(prev.Content)
	}
}

// fromChatCompletionChunkLocal 把 OpenAI chunk 转成内部 ChatMessage。
func fromChatCompletionChunkLocal(data []byte) (core.ChatMessage, bool) {
	var chunk map[string]any
	if err := json.Unmarshal(data, &chunk); err != nil {
		return core.ChatMessage{}, false
	}
	choices, _ := chunk["choices"].([]any)
	if len(choices) == 0 {
		return core.ChatMessage{}, false
	}
	choice, _ := choices[0].(map[string]any)
	delta, _ := choice["delta"].(map[string]any)
	if delta == nil {
		return core.ChatMessage{}, false
	}
	if content, ok := delta["content"].(string); ok && content != "" {
		return core.ChatMessage{Role: "assistant", Content: content}, true
	}
	if toolCalls, ok := delta["tool_calls"].([]any); ok && len(toolCalls) > 0 {
		var calls []core.ToolCallDelta
		for _, raw := range toolCalls {
			tc, _ := raw.(map[string]any)
			if tc == nil {
				continue
			}
			if t, ok := tc["type"].(string); ok && t != "" && t != "function" {
				continue
			}
			deltaCall := core.ToolCallDelta{Type: "function"}
			if id, ok := tc["id"].(string); ok {
				deltaCall.ID = id
			}
			if idx, ok := tc["index"].(float64); ok {
				i := int(idx)
				deltaCall.Index = &i
			}
			if fn, ok := tc["function"].(map[string]any); ok {
				fnDelta := core.ToolCallFunction{}
				if name, ok := fn["name"].(string); ok {
					fnDelta.Name = name
				}
				if args, ok := fn["arguments"].(string); ok {
					fnDelta.Arguments = args
				}
				deltaCall.Function = &fnDelta
			}
			calls = append(calls, deltaCall)
		}
		if len(calls) > 0 {
			return core.ChatMessage{Role: "assistant", Content: "", ToolCalls: calls}, true
		}
	}
	reasoningContent, _ := delta["reasoning_content"].(string)
	reasoning, _ := delta["reasoning"].(string)
	details, _ := delta["reasoning_details"].([]any)
	if reasoningContent != "" || reasoning != "" || len(details) > 0 {
		msg := core.ChatMessage{Role: "thinking"}
		if reasoningContent != "" {
			msg.Content = reasoningContent
		} else {
			msg.Content = reasoning
		}
		if len(details) > 0 {
			msgDetails := make([]map[string]any, 0, len(details))
			for _, d := range details {
				if m, ok := d.(map[string]any); ok {
					msgDetails = append(msgDetails, m)
					if sig, ok := m["signature"].(string); ok && msg.Signature == "" {
						msg.Signature = sig
					}
				}
			}
			msg.ReasoningDetails = msgDetails
		}
		return msg, true
	}
	return core.ChatMessage{}, false
}

func chatMessageFromWire(message map[string]any) core.ChatMessage {
	role, _ := message["role"].(string)
	if role == "" {
		role = "assistant"
	}
	out := core.ChatMessage{Role: role}
	if content, ok := message["content"].(string); ok {
		out.Content = content
	}
	if toolCalls, ok := message["tool_calls"].([]any); ok && len(toolCalls) > 0 {
		for _, raw := range toolCalls {
			tc, _ := raw.(map[string]any)
			if tc == nil {
				continue
			}
			deltaCall := core.ToolCallDelta{Type: "function"}
			if id, ok := tc["id"].(string); ok {
				deltaCall.ID = id
			}
			if fn, ok := tc["function"].(map[string]any); ok {
				fnDelta := core.ToolCallFunction{}
				if name, ok := fn["name"].(string); ok {
					fnDelta.Name = name
				}
				if args, ok := fn["arguments"].(string); ok {
					fnDelta.Arguments = args
				}
				deltaCall.Function = &fnDelta
			}
			out.ToolCalls = append(out.ToolCalls, deltaCall)
		}
	}
	return out
}

// nestedString 从 map/切片嵌套结构中取值。
func nestedString(root map[string]any, keys ...any) string {
	var cur any = root
	for _, key := range keys {
		switch k := key.(type) {
		case string:
			m, ok := cur.(map[string]any)
			if !ok {
				return ""
			}
			cur = m[k]
		case int:
			list, ok := cur.([]any)
			if !ok || k >= len(list) {
				return ""
			}
			cur = list[k]
		default:
			return ""
		}
	}
	s, _ := cur.(string)
	return s
}

// 便于子类构造时使用的指针辅助。
func ptr[T any](v T) *T { return &v }

// intPtrValue 返回指针值，nil 时返回默认值。
func intPtrValue(p *int, fallback int) int {
	if p == nil {
		return fallback
	}
	return *p
}

// floatPtrValue 返回指针值，nil 时返回 false。
func floatPtrValue(p *float64) (float64, bool) {
	if p == nil {
		return 0, false
	}
	return *p, true
}

// parseJSONLine 解析单行 JSON 为 map；空行返回 nil。
func parseJSONLine(line string) map[string]any {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return nil
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(trimmed), &out); err != nil {
		return nil
	}
	return out
}

// retryDelay 计算指数退避秒数（保留给 429 重试路径使用）。
func retryDelay(attempt int) time.Duration {
	seconds := math.Pow(2, float64(attempt)) * 0.5
	return time.Duration(seconds * float64(time.Second))
}

// parseIntSafe 解析整数，失败返回 0。
func parseIntSafe(s string) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return 0
	}
	return n
}

// ConfigTitle 返回配置里的模型标题。
func (b *providerBase) ConfigTitle() string { return b.Title }

// ConfigModel 返回配置里的模型名。
func (b *providerBase) ConfigModel() string { return b.Model }

// ConfigProviderName 返回配置里的 provider 名。
func (b *providerBase) ConfigProviderName() string { return b.ProviderName() }
