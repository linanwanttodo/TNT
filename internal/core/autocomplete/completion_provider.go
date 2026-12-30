// 行内补全（FIM）总入口：准备模型与选项、防抖、收集上下文、渲染提示词、
// 流式生成并过滤补全，最后产出带统计信息的 AutocompleteOutcome。
//
// 来源：core/autocomplete/CompletionProvider.ts
package autocomplete

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/autocomplete/classification"
	autocompletecontext "github.com/linanwanttodo/TNT/internal/core/autocomplete/context"
	"github.com/linanwanttodo/TNT/internal/core/autocomplete/generation"
	"github.com/linanwanttodo/TNT/internal/core/autocomplete/postprocessing"
	"github.com/linanwanttodo/TNT/internal/core/autocomplete/prefiltering"
	"github.com/linanwanttodo/TNT/internal/core/autocomplete/snippets"
	"github.com/linanwanttodo/TNT/internal/core/autocomplete/templating"
	autocompleteutil "github.com/linanwanttodo/TNT/internal/core/autocomplete/util"
	"github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/indexing"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// 正常运行时也偶发的错误不值得打扰用户（如 Ollama 服务端状态异常/请求被中断）。
var errorsToIgnore = []string{
	"unexpected server status",
	"operation was aborted",
}

// ConfigLoader 是 CompletionProvider 所需的配置读取能力；*config.ConfigHandler 满足它。
type ConfigLoader interface {
	LoadConfig(ctx context.Context) config.ConfigResult[core.TntConfig]
}

// autocompleteCache 抽象补全结果缓存；*util.AutocompleteLruCache 满足它。
type autocompleteCache interface {
	Get(prefix string) (string, bool)
	Put(prefix string, completion string)
	Close() error
}

// CompletionProvider 是自动补全的核心服务。
type CompletionProvider struct {
	configHandler         ConfigLoader
	ide                   core.IDE
	injectedGetLLM        func(ctx context.Context) (core.ILLM, error)
	onErrorFn             func(e error)
	getDefinitionsFromLsp GetLspDefinitionsFunction
	// getHostFimSettings 是可选宿主设置回调；nil 表示无宿主层。
	getHostFimSettings func() (*FimHostSettings, error)

	autocompleteCache       autocompleteCache
	cacheMu                 sync.Mutex
	errorsShown             map[string]bool
	bracketMatchingService  util.BracketMatchingService
	debouncer               autocompleteutil.AutocompleteDebouncer
	completionStreamer      *generation.CompletionStreamer
	loggingService          autocompleteutil.AutocompleteLoggingService
	contextRetrievalService *autocompletecontext.ContextRetrievalService
}

// NewCompletionProvider 创建补全提供器。
func NewCompletionProvider(
	configHandler ConfigLoader,
	ide core.IDE,
	injectedGetLLM func(ctx context.Context) (core.ILLM, error),
	onError func(e error),
	getDefinitionsFromLsp GetLspDefinitionsFunction,
	getHostFimSettings func() (*FimHostSettings, error),
) *CompletionProvider {
	provider := &CompletionProvider{
		configHandler:           configHandler,
		ide:                     ide,
		injectedGetLLM:          injectedGetLLM,
		onErrorFn:               onError,
		getDefinitionsFromLsp:   getDefinitionsFromLsp,
		getHostFimSettings:      getHostFimSettings,
		errorsShown:             map[string]bool{},
		contextRetrievalService: autocompletecontext.NewContextRetrievalService(ide),
	}
	provider.completionStreamer = generation.NewCompletionStreamer(provider.onError)
	return provider
}

func (p *CompletionProvider) getCache() (autocompleteCache, error) {
	p.cacheMu.Lock()
	defer p.cacheMu.Unlock()
	if p.autocompleteCache != nil {
		return p.autocompleteCache, nil
	}
	cache, err := autocompleteutil.GetAutocompleteLruCache()
	if err != nil {
		return nil, err
	}
	p.autocompleteCache = cache
	return cache, nil
}

func (p *CompletionProvider) prepareLlm(ctx context.Context) (core.ILLM, error) {
	llm, err := p.injectedGetLLM(ctx)
	if err != nil || llm == nil {
		return nil, err
	}

	// JetBrains 兼容：model 为空但 completionOptions.model 有值时补齐。
	if llmStringField(llm, "Model") == "" {
		if co, ok := llmCompletionOptions(llm); ok && co.Model != "" {
			setLLMStringField(llm, "Model", co.Model)
		}
	}

	// onboarding 期间会写入没有 API Key 的 mistral 占位 provider，直接忽略。
	if llm.ProviderName() == "mistral" && llmStringField(llm, "APIKey") == "" {
		return nil, nil
	}

	// 设置默认温度（不覆盖已配置的值）。
	setLLMCompletionTemperatureIfNil(llm, 0.01)

	// OpenAI（非 openrouter）走旧版 completions 端点。
	if llm.ProviderName() == "openai" {
		setLLMBoolFieldIfPresent(llm, "UseLegacyCompletionsEndpoint", true)
	}

	return llm, nil
}

func (p *CompletionProvider) onError(e error) {
	if e == nil {
		return
	}
	message := e.Error()
	for _, ignored := range errorsToIgnore {
		if strings.Contains(message, ignored) {
			return
		}
	}
	fmt.Printf("Error generating autocompletion: %v\n", e)
	if !p.errorsShown[message] {
		p.errorsShown[message] = true
		if p.onErrorFn != nil {
			p.onErrorFn(e)
		}
	}
}

// Cancel 取消所有进行中的补全。
func (p *CompletionProvider) Cancel() {
	p.loggingService.Cancel()
}

// Accept 标记某个补全被用户接受。
func (p *CompletionProvider) Accept(completionID string) {
	outcome := p.loggingService.Accept(completionID)
	if outcome == nil {
		return
	}
	p.bracketMatchingService.HandleAcceptedCompletion(outcome.Completion, outcome.Filepath)
}

// MarkDisplayed 记录补全已展示给用户。
func (p *CompletionProvider) MarkDisplayed(completionID string, outcome *autocompleteutil.AutocompleteOutcome) {
	p.loggingService.MarkDisplayed(completionID, outcome)
}

func tabOptionsToFimNumeric(options *core.TabAutocompleteOptions) *FimNumericOptions {
	if options == nil {
		return nil
	}
	result := &FimNumericOptions{}
	if options.DebounceDelay > 0 {
		result.DebounceDelay = floatPtr(float64(options.DebounceDelay))
	}
	if options.MaxPromptTokens > 0 {
		result.MaxPromptTokens = floatPtr(float64(options.MaxPromptTokens))
	}
	if options.PrefixPercentage > 0 {
		result.PrefixPercentage = floatPtr(options.PrefixPercentage)
	}
	return result
}

// mergeTabOptions 把一层 TabAutocompleteOptions 覆盖到基础上。
//
// 说明：TS 的 Partial 能区分“未设置”与零值；Go 结构体没有这个信息，
// 因此只覆盖非零标量、非 nil 指针/切片（false/0 无法覆盖下层，属于已知限制）。
func mergeTabOptions(base, layer core.TabAutocompleteOptions) core.TabAutocompleteOptions {
	if layer.Disable {
		base.Disable = true
	}
	if layer.MaxPromptTokens != 0 {
		base.MaxPromptTokens = layer.MaxPromptTokens
	}
	if layer.DebounceDelay != 0 {
		base.DebounceDelay = layer.DebounceDelay
	}
	if layer.ModelTimeout != 0 {
		base.ModelTimeout = layer.ModelTimeout
	}
	if layer.MaxSuffixPercentage != 0 {
		base.MaxSuffixPercentage = layer.MaxSuffixPercentage
	}
	if layer.PrefixPercentage != 0 {
		base.PrefixPercentage = layer.PrefixPercentage
	}
	if layer.Transform != nil {
		base.Transform = layer.Transform
	}
	if layer.Template != "" {
		base.Template = layer.Template
	}
	if layer.MultilineCompletions != "" {
		base.MultilineCompletions = layer.MultilineCompletions
	}
	if layer.SlidingWindowPrefixPercentage != 0 {
		base.SlidingWindowPrefixPercentage = layer.SlidingWindowPrefixPercentage
	}
	if layer.SlidingWindowSize != 0 {
		base.SlidingWindowSize = layer.SlidingWindowSize
	}
	if layer.UseCache {
		base.UseCache = true
	}
	if layer.OnlyMyCode {
		base.OnlyMyCode = true
	}
	if layer.UseRecentlyEdited {
		base.UseRecentlyEdited = true
	}
	if layer.UseRecentlyOpened {
		base.UseRecentlyOpened = true
	}
	if layer.DisableInFiles != nil {
		base.DisableInFiles = layer.DisableInFiles
	}
	if layer.UseImports != nil {
		base.UseImports = layer.UseImports
	}
	if layer.ShowWhateverWeHaveAtXMs != nil {
		base.ShowWhateverWeHaveAtXMs = layer.ShowWhateverWeHaveAtXMs
	}
	if layer.ExperimentalIncludeClipboard != nil {
		base.ExperimentalIncludeClipboard = layer.ExperimentalIncludeClipboard
	}
	if layer.ExperimentalIncludeRecentlyVisitedRanges != nil {
		base.ExperimentalIncludeRecentlyVisitedRanges = layer.ExperimentalIncludeRecentlyVisitedRanges
	}
	if layer.ExperimentalIncludeRecentlyEditedRanges != nil {
		base.ExperimentalIncludeRecentlyEditedRanges = layer.ExperimentalIncludeRecentlyEditedRanges
	}
	if layer.ExperimentalIncludeDiff != nil {
		base.ExperimentalIncludeDiff = layer.ExperimentalIncludeDiff
	}
	if layer.ExperimentalEnableStaticContextualization {
		base.ExperimentalEnableStaticContextualization = true
	}
	return base
}

func (p *CompletionProvider) getAutocompleteOptions(ctx context.Context, llm core.ILLM) (core.TabAutocompleteOptions, error) {
	configResult := p.configHandler.LoadConfig(ctx)
	var configOptions *core.TabAutocompleteOptions
	var enableStaticContextualization bool
	if configResult.Config != nil {
		configOptions = configResult.Config.TabAutocompleteOptions
		if configResult.Config.Experimental != nil {
			enableStaticContextualization = configResult.Config.Experimental.EnableStaticContextualization
		}
	}

	options := util.DefaultAutocompleteOpts
	if configOptions != nil {
		options = mergeTabOptions(options, *configOptions)
	}
	modelOptions := llmAutocompleteOptions(llm)
	if modelOptions != nil {
		options = mergeTabOptions(options, *modelOptions)
	}

	// 三个数值选项按统一优先级解析并 clamp：
	// 默认值 < config tabAutocompleteOptions < 宿主 fim.* 设置 < 模型自身 autocompleteOptions。
	// 宿主回调失败时不阻断补全，退回无宿主层的结果（仍过 clamp）。
	var hostSettings *FimHostSettings
	if p.getHostFimSettings != nil {
		host, err := p.getHostFimSettings()
		if err != nil {
			fmt.Printf("Failed to read host FIM settings: %v\n", err)
		} else {
			hostSettings = host
		}
	}

	resolved := ResolveFimOptions(ResolveFimOptionsInput{
		Defaults: FimResolvedOptions{
			DebounceDelay:    util.DefaultAutocompleteOpts.DebounceDelay,
			MaxPromptTokens:  util.DefaultAutocompleteOpts.MaxPromptTokens,
			PrefixPercentage: util.DefaultAutocompleteOpts.PrefixPercentage,
		},
		ConfigOptions: tabOptionsToFimNumeric(configOptions),
		HostSettings:  hostSettings,
		ModelOptions:  tabOptionsToFimNumeric(modelOptions),
	})
	options.DebounceDelay = resolved.DebounceDelay
	options.MaxPromptTokens = resolved.MaxPromptTokens
	options.PrefixPercentage = resolved.PrefixPercentage

	// 启用静态上下文（实验性）。
	if enableStaticContextualization {
		options.ExperimentalEnableStaticContextualization = true
	}

	return options, nil
}

// ProvideInlineCompletionItems 生成一次行内补全；无结果时返回 nil。
// ctx 为 nil 时内部创建可取消上下文（对应 TS 的 AbortController）。
func (p *CompletionProvider) ProvideInlineCompletionItems(ctx context.Context, input autocompleteutil.AutocompleteInput, force bool) *autocompleteutil.AutocompleteOutcome {
	var cancel context.CancelFunc
	if ctx == nil {
		ctx, cancel = p.loggingService.CreateAbortController(input.CompletionID)
		defer cancel()
	}
	defer p.loggingService.DeleteAbortController(input.CompletionID)
	defer func() {
		if r := recover(); r != nil {
			p.onError(fmt.Errorf("%v", r))
		}
	}()

	startTime := time.Now()

	llm, err := p.prepareLlm(ctx)
	if err != nil {
		p.onError(err)
		return nil
	}
	if llm == nil {
		return nil
	}

	if indexing.IsSecurityConcern(input.Filepath) {
		return nil
	}

	options, err := p.getAutocompleteOptions(ctx, llm)
	if err != nil {
		p.onError(err)
		return nil
	}

	// 防抖：只有最后一次触发继续。
	if !force {
		if p.debouncer.DelayAndShouldDebounce(time.Duration(options.DebounceDelay) * time.Millisecond) {
			return nil
		}
	}

	// 防抖期间被取消：不再发送请求。
	if ctx.Err() != nil {
		return nil
	}

	if template := llmAutocompletePromptTemplate(llm); template != "" {
		options.Template = template
	}

	modelName := llmStringField(llm, "Model")
	helper, err := autocompleteutil.HelperVarsCreate(ctx, input, options, modelName, p.ide)
	if err != nil {
		p.onError(err)
		return nil
	}

	prefiltered, err := prefiltering.ShouldPrefilter(ctx, helper, p.ide)
	if err != nil {
		p.onError(err)
		return nil
	}
	if prefiltered {
		return nil
	}
	if ctx.Err() != nil {
		return nil
	}

	workspaceDirs, err := p.ide.GetWorkspaceDirs(ctx)
	if err != nil {
		p.onError(err)
		return nil
	}
	snippetPayload, err := snippets.GetAllSnippetsWithoutRace(ctx, snippets.GetAllSnippetsParams{
		Helper:                  helper,
		IDE:                     p.ide,
		GetDefinitionsFromLsp:   p.getDefinitionsFromLsp,
		ContextRetrievalService: p.contextRetrievalService,
	})
	if err != nil {
		p.onError(err)
		return nil
	}

	var llmTokenLimit *templating.TokenLimitLLM
	llmTokenLimit = &templating.TokenLimitLLM{
		ContextLength: llmContextLength(llm),
		ModelName:     modelName,
		MaxTokens:     llmMaxTokens(llm),
	}
	rendered, err := templating.RenderPromptWithTokenLimit(ctx, templating.RenderPromptWithTokenLimitParams{
		SnippetPayload: snippetPayload,
		WorkspaceDirs:  workspaceDirs,
		Helper:         helper,
		LLM:            llmTokenLimit,
	})
	if err != nil {
		p.onError(err)
		return nil
	}
	prompt := rendered.Prompt
	prefix := rendered.Prefix
	suffix := rendered.Suffix
	completionOptions := rendered.CompletionOptions

	transform := options.Transform == nil || *options.Transform
	multiline := !transform || classification.ShouldCompleteMultiline(helper)

	completion := ""
	cacheHit := false
	cache, cacheErr := p.getCache()
	cachedCompletion := ""
	if helper.Options.UseCache && cacheErr == nil && cache != nil {
		if value, ok := cache.Get(helper.PrunedPrefix); ok {
			cachedCompletion = value
		}
	}
	if cachedCompletion != "" {
		cacheHit = true
		completion = cachedCompletion
	} else {
		stream := p.completionStreamer.StreamCompletionWithFilters(
			ctx, llm, prefix, suffix, prompt, multiline, &completionOptions, helper,
		)
		var builder strings.Builder
		for update := range stream {
			builder.WriteString(update)
		}
		completion = builder.String()

		// 已取消就不再后处理。
		if ctx.Err() != nil {
			return nil
		}

		if transform {
			processed, ok := postprocessing.PostprocessCompletion(postprocessing.PostprocessCompletionParams{
				Completion: completion,
				Model:      modelName,
				Prefix:     helper.PrunedPrefix,
				Suffix:     helper.PrunedSuffix,
			})
			if ok {
				completion = processed
			} else {
				completion = ""
			}
		}
	}

	if completion == "" || ctx.Err() != nil {
		return nil
	}

	repoName, _ := p.ide.GetRepoName(ctx, helper.Filepath)
	uniqueID, _ := p.ide.GetUniqueID(ctx)

	outcome := &autocompleteutil.AutocompleteOutcome{
		TabAutocompleteOptions: options,
		Time:                   int64(time.Since(startTime).Milliseconds()),
		Completion:             completion,
		Prefix:                 prefix,
		Suffix:                 suffix,
		Prompt:                 prompt,
		ModelProvider:          llm.UnderlyingProviderName(),
		ModelName:              modelName,
		CompletionOptions:      completionOptions,
		CacheHit:               cacheHit,
		Filepath:               helper.Filepath,
		NumLines:               strings.Count(completion, "\n") + 1,
		CompletionID:           helper.Input.CompletionID,
		GitRepo:                repoName,
		UniqueID:               uniqueID,
		Timestamp:              time.Now().UTC().Format("2006-01-02T15:04:05.000Z"),
	}

	if options.ExperimentalEnableStaticContextualization {
		enabled := true
		outcome.EnabledStaticContextualization = &enabled
	}

	if !outcome.CacheHit && helper.Options.UseCache && cacheErr == nil && cache != nil {
		cache.Put(outcome.Prefix, outcome.Completion)
	}

	if ideInfo, err := p.ide.GetIdeInfo(ctx); err == nil && ideInfo.IdeType == "jetbrains" {
		p.MarkDisplayed(input.CompletionID, outcome)
	}

	return outcome
}

// Dispose 关闭补全缓存。
func (p *CompletionProvider) Dispose() {
	p.cacheMu.Lock()
	cache := p.autocompleteCache
	p.autocompleteCache = nil
	p.cacheMu.Unlock()
	if cache != nil {
		_ = cache.Close()
	}
}

// 以下反射辅助用于访问 core.ILLM 接口之外的模型字段（TS 里直接读 llm.model 等）。

func llmStructValue(llm any) reflect.Value {
	v := reflect.ValueOf(llm)
	for v.IsValid() && v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return reflect.Value{}
		}
		v = v.Elem()
	}
	if !v.IsValid() || v.Kind() != reflect.Struct {
		return reflect.Value{}
	}
	return v
}

func llmFieldValue(llm any, name string) reflect.Value {
	v := llmStructValue(llm)
	if !v.IsValid() {
		return reflect.Value{}
	}
	return v.FieldByName(name)
}

func llmStringField(llm any, name string) string {
	field := llmFieldValue(llm, name)
	if !field.IsValid() || field.Kind() != reflect.String {
		return ""
	}
	return field.String()
}

func setLLMStringField(llm any, name, value string) {
	field := llmFieldValue(llm, name)
	if !field.IsValid() || field.Kind() != reflect.String || !field.CanSet() {
		return
	}
	field.SetString(value)
}

func setLLMBoolFieldIfPresent(llm any, name string, value bool) {
	field := llmFieldValue(llm, name)
	if !field.IsValid() || field.Kind() != reflect.Bool || !field.CanSet() {
		return
	}
	field.SetBool(value)
}

func llmCompletionOptions(llm any) (core.CompletionOptions, bool) {
	field := llmFieldValue(llm, "CompletionOptions")
	if !field.IsValid() || field.Type() != reflect.TypeOf(core.CompletionOptions{}) {
		return core.CompletionOptions{}, false
	}
	options, ok := field.Interface().(core.CompletionOptions)
	return options, ok
}

func setLLMCompletionTemperatureIfNil(llm any, temperature float64) {
	field := llmFieldValue(llm, "CompletionOptions")
	if !field.IsValid() || field.Type() != reflect.TypeOf(core.CompletionOptions{}) || !field.CanSet() {
		return
	}
	tempField := field.FieldByName("Temperature")
	if !tempField.IsValid() || tempField.Kind() != reflect.Pointer || !tempField.CanSet() {
		return
	}
	if tempField.IsNil() {
		value := temperature
		tempField.Set(reflect.ValueOf(&value))
	}
}

func llmAutocompleteOptions(llm any) *core.TabAutocompleteOptions {
	field := llmFieldValue(llm, "AutocompleteOptions")
	if !field.IsValid() || field.Kind() != reflect.Pointer || field.IsNil() {
		return nil
	}
	options, _ := field.Interface().(*core.TabAutocompleteOptions)
	return options
}

func llmAutocompletePromptTemplate(llm any) string {
	field := llmFieldValue(llm, "PromptTemplates")
	if !field.IsValid() || field.Kind() != reflect.Map {
		return ""
	}
	if field.IsNil() {
		return ""
	}
	value := field.MapIndex(reflect.ValueOf("autocomplete"))
	if !value.IsValid() {
		return ""
	}
	if template, ok := value.Interface().(string); ok {
		return template
	}
	if template, ok := value.Interface().(core.PromptTemplate); ok {
		if s, ok := template.(string); ok {
			return s
		}
	}
	return ""
}

func llmContextLength(llm any) int {
	if field := llmFieldValue(llm, "ContextLengthValue"); field.IsValid() && field.Kind() == reflect.Int && field.Int() > 0 {
		return int(field.Int())
	}
	if field := llmFieldValue(llm, "DeclaredContextLength"); field.IsValid() && field.Kind() == reflect.Int && field.Int() > 0 {
		return int(field.Int())
	}
	if field := llmFieldValue(llm, "ContextLength"); field.IsValid() && field.Kind() == reflect.Int {
		return int(field.Int())
	}
	return 0
}

func llmMaxTokens(llm any) *int {
	field := llmFieldValue(llm, "CompletionOptions")
	if !field.IsValid() || field.Type() != reflect.TypeOf(core.CompletionOptions{}) {
		return nil
	}
	maxTokensField := field.FieldByName("MaxTokens")
	if !maxTokensField.IsValid() || maxTokensField.Kind() != reflect.Pointer || maxTokensField.IsNil() {
		return nil
	}
	value, _ := maxTokensField.Interface().(*int)
	return value
}
