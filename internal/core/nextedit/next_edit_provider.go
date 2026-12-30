// 文件用途：next-edit 主服务：初始化请求、生成提示词、调用模型、处理 outcome 与编辑链。
// 来源：core/nextEdit/NextEditProvider.ts
package nextedit

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/autocomplete"
	autocompletecontext "github.com/linanwanttodo/TNT/internal/core/autocomplete/context"
	"github.com/linanwanttodo/TNT/internal/core/autocomplete/filtering"
	"github.com/linanwanttodo/TNT/internal/core/autocomplete/generation"
	"github.com/linanwanttodo/TNT/internal/core/autocomplete/postprocessing"
	"github.com/linanwanttodo/TNT/internal/core/autocomplete/prefiltering"
	"github.com/linanwanttodo/TNT/internal/core/autocomplete/snippets"
	autocompleteutil "github.com/linanwanttodo/TNT/internal/core/autocomplete/util"
	"github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/indexing"
	"github.com/linanwanttodo/TNT/internal/core/llm"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// errorsToIgnore 是正常使用中偶尔出现、不值得打断用户的错误片段。
var errorsToIgnore = []string{
	// 来自 Ollama
	"unexpected server status",
	"operation was aborted",
}

// 由 nextedit/context 包在 init 中注册的钩子：根包不能直接 import context（context 依赖根包，会成环）。
var (
	// CreateDiffHook 生成 unified diff 文本（context.CreateDiff）。
	CreateDiffHook func(beforeContent, afterContent, filePath, workspaceDir string) string
	// GetInProgressDiffHook 取编辑聚合器里尚未结算的 diff（EditAggregator.getInProgressDiff）。
	GetInProgressDiffHook func(filePath string) *string
)

// ChainInputContext 是链式补全请求的输入上下文（不含文件与位置，由链上前一个 outcome 补齐）。
type ChainInputContext struct {
	CompletionID             string
	ManuallyPassFileContents *string
	ManuallyPassPrefix       *string
	SelectedCompletionInfo   *autocompleteutil.SelectedCompletionInfo
	IsUntitledFile           bool
	RecentlyVisitedRanges    []autocompleteutil.AutocompleteCodeSnippet
	RecentlyEditedRanges     []autocompleteutil.RecentlyEditedRange
}

// ChainOptions 是 next-edit 调用的可选开关。
type ChainOptions struct {
	WithChain         bool
	UsingFullFileDiff bool
}

// NextEditProvider 是 next-edit 的单例主服务。
type NextEditProvider struct {
	mu sync.Mutex

	errorsShown             map[string]struct{}
	bracketMatchingService  *filtering.BracketMatchingService
	debouncer               *autocompleteutil.AutocompleteDebouncer
	completionStreamer      *generation.CompletionStreamer
	loggingService          *NextEditLoggingService
	contextRetrievalService *autocompletecontext.ContextRetrievalService
	endpointType            string
	diffContext             []string
	autocompleteContext     string
	promptMetadata          *PromptMetadata
	currentEditChainID      *string
	previousRequest         *autocompleteutil.AutocompleteInput
	previousCompletions     []*NextEditOutcome
	modelProvider           NextEditModelProvider
	configHandler           *config.ConfigHandler
	ide                     core.IDE
	injectedGetLlm          func(ctx context.Context) (core.ILLM, error)
	onErrorCallback         func(e any)
	getDefinitionsFromLsp   autocomplete.GetLspDefinitionsFunction
}

var (
	nextEditProviderInstance *NextEditProvider
	nextEditProviderMu       sync.Mutex
)

// Initialize 创建或复用 NextEditProvider 单例；身份相关参数变化时重建（避免用到陈旧 provider）。
func Initialize(
	configHandler *config.ConfigHandler,
	ide core.IDE,
	injectedGetLlm func(ctx context.Context) (core.ILLM, error),
	onError func(e any),
	getDefinitionsFromLsp autocomplete.GetLspDefinitionsFunction,
	endpointType string,
) *NextEditProvider {
	nextEditProviderMu.Lock()
	defer nextEditProviderMu.Unlock()
	if nextEditProviderInstance == nil ||
		nextEditProviderInstance.configHandler != configHandler ||
		nextEditProviderInstance.ide != ide ||
		nextEditProviderInstance.endpointType != endpointType {
		nextEditProviderInstance = &NextEditProvider{
			errorsShown:             make(map[string]struct{}),
			bracketMatchingService:  &filtering.BracketMatchingService{},
			debouncer:               &autocompleteutil.AutocompleteDebouncer{},
			completionStreamer:      generation.NewCompletionStreamer(func(err error) { onError(err) }),
			loggingService:          GetNextEditLoggingServiceInstance(),
			contextRetrievalService: autocompletecontext.NewContextRetrievalService(ide),
			endpointType:            endpointType,
			diffContext:             make([]string, 0),
			configHandler:           configHandler,
			ide:                     ide,
			injectedGetLlm:          injectedGetLlm,
			onErrorCallback:         onError,
			getDefinitionsFromLsp:   getDefinitionsFromLsp,
		}
	}
	return nextEditProviderInstance
}

// GetNextEditProviderInstance 返回已初始化的单例。
func GetNextEditProviderInstance() *NextEditProvider {
	nextEditProviderMu.Lock()
	defer nextEditProviderMu.Unlock()
	if nextEditProviderInstance == nil {
		panic("NextEditProvider has not been initialized. Call initialize() first.")
	}
	return nextEditProviderInstance
}

// AddDiffToContext 追加一条 diff 到上下文（最多保留最近 5 条）。
func (p *NextEditProvider) AddDiffToContext(diff string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.diffContext = append(p.diffContext, diff)
	if len(p.diffContext) > 5 {
		p.diffContext = p.diffContext[1:]
	}
}

// AddAutocompleteContext 设置最近一次 autocomplete 上下文。
func (p *NextEditProvider) AddAutocompleteContext(autoCtx string) {
	p.mu.Lock()
	p.autocompleteContext = autoCtx
	p.mu.Unlock()
}

// prepareLlm 预处理模型实例。
// shortcut: Go 的 core.ILLM 接口没有暴露 model/completionOptions/apiKey/promptTemplates 字段，
// 且 llm.BaseLLM 目前与接口签名不一致，这里只做取模型实例；默认温度、Mistral 空 key、OpenAI 兼容端点
// 与模型级 promptTemplates 等字段级处理等 batch 06 对齐 ILLM 后再补。
func (p *NextEditProvider) prepareLlm(ctx context.Context) (core.ILLM, error) {
	model, err := p.injectedGetLlm(ctx)
	if err != nil || model == nil {
		return nil, err
	}
	return model, nil
}

func (p *NextEditProvider) onError(e any) {
	message := fmt.Sprint(e)
	if err, ok := e.(error); ok && err != nil {
		message = err.Error()
	}
	for _, ignored := range errorsToIgnore {
		if strings.Contains(message, ignored) {
			return
		}
	}

	fmt.Println("Error generating autocompletion: ", e)
	if _, shown := p.errorsShown[message]; !shown {
		p.errorsShown[message] = struct{}{}
		if p.onErrorCallback != nil {
			p.onErrorCallback(e)
		}
	}
}

// Cancel 取消所有进行中的补全。
func (p *NextEditProvider) Cancel() {
	p.loggingService.Cancel()
}

// Accept 记录补全被接受。
func (p *NextEditProvider) Accept(completionID string) {
	p.loggingService.Accept(completionID)
}

// Reject 记录补全被拒绝。
func (p *NextEditProvider) Reject(completionID string) {
	p.loggingService.Reject(completionID)
}

// MarkDisplayed 记录补全已展示。
func (p *NextEditProvider) MarkDisplayed(completionID string, outcome *NextEditOutcome) {
	p.loggingService.MarkDisplayed(completionID, outcome)
}

func (p *NextEditProvider) getAutocompleteOptions(ctx context.Context) core.TabAutocompleteOptions {
	result := p.configHandler.LoadConfig(ctx)
	options := util.DefaultAutocompleteOpts
	if result.Config != nil && result.Config.TabAutocompleteOptions != nil {
		options = mergeAutocompleteOptions(options, *result.Config.TabAutocompleteOptions)
	}
	return options
}

// mergeAutocompleteOptions 用配置里的非零字段覆盖默认选项（对应 TS 的对象展开）。
func mergeAutocompleteOptions(base, override core.TabAutocompleteOptions) core.TabAutocompleteOptions {
	if override.Disable {
		base.Disable = true
	}
	if override.MaxPromptTokens != 0 {
		base.MaxPromptTokens = override.MaxPromptTokens
	}
	if override.DebounceDelay != 0 {
		base.DebounceDelay = override.DebounceDelay
	}
	if override.ModelTimeout != 0 {
		base.ModelTimeout = override.ModelTimeout
	}
	if override.MaxSuffixPercentage != 0 {
		base.MaxSuffixPercentage = override.MaxSuffixPercentage
	}
	if override.PrefixPercentage != 0 {
		base.PrefixPercentage = override.PrefixPercentage
	}
	if override.Template != "" {
		base.Template = override.Template
	}
	if override.MultilineCompletions != "" {
		base.MultilineCompletions = override.MultilineCompletions
	}
	if override.SlidingWindowPrefixPercentage != 0 {
		base.SlidingWindowPrefixPercentage = override.SlidingWindowPrefixPercentage
	}
	if override.SlidingWindowSize != 0 {
		base.SlidingWindowSize = override.SlidingWindowSize
	}
	if override.DisableInFiles != nil {
		base.DisableInFiles = override.DisableInFiles
	}
	if override.UseImports != nil {
		base.UseImports = override.UseImports
	}
	if override.Transform != nil {
		base.Transform = override.Transform
	}
	if override.ShowWhateverWeHaveAtXMs != nil {
		base.ShowWhateverWeHaveAtXMs = override.ShowWhateverWeHaveAtXMs
	}
	return base
}

// ChainExists 当前是否处于一次编辑链中。
func (p *NextEditProvider) ChainExists() bool {
	return p.currentEditChainID != nil
}

// GetChainLength 返回链上已有补全数量。
func (p *NextEditProvider) GetChainLength() int {
	return len(p.previousCompletions)
}

// GetPreviousCompletion 返回链上最近一次补全。
func (p *NextEditProvider) GetPreviousCompletion() *NextEditOutcome {
	if len(p.previousCompletions) == 0 {
		return nil
	}
	return p.previousCompletions[0]
}

// DeleteChain 结束当前链，并把上一个请求对应的当前文件状态压入文档历史。
func (p *NextEditProvider) DeleteChain(ctx context.Context) error {
	GetPrefetchQueueInstance(3).Abort()

	p.currentEditChainID = nil
	p.previousCompletions = nil

	if p.previousRequest != nil {
		fileContent, err := p.ide.ReadFile(ctx, p.previousRequest.Filepath)
		if err != nil {
			return err
		}
		ast := autocompleteutil.GetAst(p.previousRequest.Filepath, fileContent)
		if ast != nil {
			GetDocumentHistoryTrackerInstance().Push(
				util.LocalPathOrUriToPath(p.previousRequest.Filepath),
				fileContent,
				ast,
			)
		}
	}
	return nil
}

// StartChain 开始一次编辑链（id 为空时生成 uuid）。
func (p *NextEditProvider) StartChain(id string) {
	if id == "" {
		id = uuid.NewString()
	}
	p.currentEditChainID = &id
}

// GetChain 返回链上补全列表。
func (p *NextEditProvider) GetChain() []*NextEditOutcome {
	return p.previousCompletions
}

// IsStartOfChain 是否链上的第一个补全。
func (p *NextEditProvider) IsStartOfChain() bool {
	return len(p.previousCompletions) == 1
}

// ProvideInlineCompletionItems 是计算下一次编辑的主入口。
func (p *NextEditProvider) ProvideInlineCompletionItems(
	ctx context.Context,
	input autocompleteutil.AutocompleteInput,
	token context.Context,
	opts *ChainOptions,
) (*NextEditOutcome, error) {
	if indexing.IsSecurityConcern(input.Filepath) {
		return nil, nil
	}
	defer p.loggingService.DeleteAbortController(input.CompletionID)

	previousRequest := input
	p.previousRequest = &previousRequest

	abortToken, startTime, helper, err := p.initializeCompletionRequest(ctx, input, token)
	if err != nil {
		p.onError(err)
		return nil, nil
	}
	if helper == nil {
		return nil, nil
	}

	provider, err := CreateProvider(helper.ModelName)
	if err != nil {
		p.onError(err)
		return nil, nil
	}
	p.modelProvider = provider

	editableRegionStartLine, editableRegionEndLine, prompts, err := p.generatePrompts(ctx, helper, opts)
	if err != nil {
		p.onError(err)
		return nil, nil
	}

	outcome, err := p.handleCompletion(ctx, helper, prompts, abortToken, startTime, editableRegionStartLine, editableRegionEndLine, opts)
	if err != nil {
		p.onError(err)
		return nil, nil
	}
	return outcome, nil
}

func (p *NextEditProvider) initializeCompletionRequest(
	ctx context.Context,
	input autocompleteutil.AutocompleteInput,
	token context.Context,
) (context.Context, int64, *autocompleteutil.HelperVars, error) {
	if token == nil {
		token = p.loggingService.CreateAbortController(input.CompletionID)
	} else {
		// 外部传入了取消信号，只登记待完成请求。
		p.loggingService.TrackPendingCompletion(input.CompletionID)
	}

	startTime := time.Now().UnixMilli()
	options := p.getAutocompleteOptions(ctx)

	if p.debouncer.DelayAndShouldDebounce(time.Duration(options.DebounceDelay) * time.Millisecond) {
		return token, startTime, nil, nil
	}

	model, err := p.prepareLlm(ctx)
	if err != nil {
		return token, startTime, nil, err
	}
	if model == nil {
		return token, startTime, nil, nil
	}

	p.loggingService.UpdatePendingCompletion(input.CompletionID, llmModelName(model), model.ProviderName(), input.Filepath)

	if !llm.ModelSupportsNextEdit(nil, llmModelName(model), llmTitle(model)) {
		fmt.Printf("%s is not capable of next edit.\n", llmModelName(model))
		return token, startTime, nil, nil
	}

	helper, err := autocompleteutil.HelperVarsCreate(ctx, input, options, llmModelName(model), p.ide)
	if err != nil {
		return token, startTime, nil, err
	}

	shouldPrefilter, err := prefiltering.ShouldPrefilter(ctx, helper, p.ide)
	if err != nil {
		return token, startTime, nil, err
	}
	if shouldPrefilter {
		return token, startTime, nil, nil
	}

	return token, startTime, helper, nil
}

func (p *NextEditProvider) generatePrompts(
	ctx context.Context,
	helper *autocompleteutil.HelperVars,
	opts *ChainOptions,
) (int, int, []Prompt, error) {
	if p.modelProvider == nil {
		return 0, 0, nil, fmt.Errorf("Model provider not initialized")
	}

	snippetPayload, workspaceDirs, err := func() (*snippets.SnippetPayload, []string, error) {
		payload, payloadErr := snippets.GetAllSnippetsWithoutRace(ctx, snippets.GetAllSnippetsParams{
			Helper:                  helper,
			IDE:                     p.ide,
			GetDefinitionsFromLsp:   p.getDefinitionsFromLsp,
			ContextRetrievalService: p.contextRetrievalService,
		})
		dirs, dirsErr := p.ide.GetWorkspaceDirs(ctx)
		if payloadErr != nil {
			return nil, nil, payloadErr
		}
		if dirsErr != nil {
			return nil, nil, dirsErr
		}
		return payload, dirs, nil
	}()
	if err != nil {
		return 0, 0, nil, err
	}

	usingFullFileDiff := false
	if opts != nil {
		usingFullFileDiff = opts.UsingFullFileDiff
	}
	region := p.modelProvider.CalculateEditableRegion(helper, usingFullFileDiff)
	editableRegionStartLine := region.EditableRegionStartLine
	editableRegionEndLine := region.EditableRegionEndLine

	// diffContext 加上尚未结算的进行中编辑。
	p.mu.Lock()
	combinedDiffContext := append([]string{}, p.diffContext...)
	autoContext := p.autocompleteContext
	p.mu.Unlock()
	if GetInProgressDiffHook != nil {
		if inProgressDiff := GetInProgressDiffHook(helper.Filepath); inProgressDiff != nil {
			combinedDiffContext = append(combinedDiffContext, *inProgressDiff)
		}
	}

	historyContent := ""
	if content := GetDocumentHistoryTrackerInstance().GetMostRecentDocumentHistory(util.LocalPathOrUriToPath(helper.Filepath)); content != nil {
		historyContent = *content
	}
	workspaceDir := ""
	if len(workspaceDirs) > 0 {
		workspaceDir = workspaceDirs[0]
	}

	modelContext := &ModelSpecificContext{
		Helper:                  helper,
		SnippetPayload:          snippetPayload,
		EditableRegionStartLine: editableRegionStartLine,
		EditableRegionEndLine:   editableRegionEndLine,
		DiffContext:             combinedDiffContext,
		AutocompleteContext:     autoContext,
		HistoryDiff:             createDiffForPrompt(historyContent, helper.FileContents, helper.Filepath, workspaceDir),
	}

	prompts, err := p.modelProvider.GeneratePrompts(ctx, modelContext)
	if err != nil {
		return 0, 0, nil, err
	}

	metadata := p.modelProvider.BuildPromptMetadata(modelContext)
	p.promptMetadata = &metadata

	return editableRegionStartLine, editableRegionEndLine, prompts, nil
}

// createDiffForPrompt 生成历史内容到当前内容的 unified diff；钩子未注册时返回空串。
func createDiffForPrompt(beforeContent, afterContent, filePath, workspaceDir string) string {
	if CreateDiffHook == nil {
		return ""
	}
	return CreateDiffHook(beforeContent, afterContent, filePath, workspaceDir)
}

func (p *NextEditProvider) handleCompletion(
	ctx context.Context,
	helper *autocompleteutil.HelperVars,
	prompts []Prompt,
	token context.Context,
	startTime int64,
	editableRegionStartLine int,
	editableRegionEndLine int,
	opts *ChainOptions,
) (*NextEditOutcome, error) {
	if p.modelProvider == nil {
		return nil, fmt.Errorf("Model provider not initialized")
	}

	model, err := p.prepareLlm(ctx)
	if err != nil {
		return nil, err
	}
	if model == nil {
		return nil, nil
	}

	// Mercury 系列需要在用户提示词末尾注入唯一 token。
	if p.modelProvider.ShouldInjectUniqueToken() {
		if uniqueToken := p.modelProvider.GetUniqueToken(); uniqueToken != nil && len(prompts) > 0 {
			lastPrompt := &prompts[len(prompts)-1]
			if lastPrompt.Role == "user" {
				lastPrompt.Content += *uniqueToken
			}
		}
	}

	messages := make([]core.ChatMessage, 0, len(prompts))
	if p.endpointType == "fineTuned" {
		// 微调模型只发用户提示词。
		if len(prompts) > 1 {
			messages = append(messages, core.ChatMessage{Role: prompts[1].Role, Content: prompts[1].Content})
		}
	} else {
		for _, prompt := range prompts {
			messages = append(messages, core.ChatMessage{Role: prompt.Role, Content: prompt.Content})
		}
	}

	// 注意：Mercury Coder 目前不支持流式响应，所以这里固定 stream=false。
	msg, err := model.Chat(token, messages, &core.LLMFullCompletionOptions{
		BaseCompletionOptions: core.BaseCompletionOptions{Stream: boolPtr(false)},
	})
	if err != nil {
		return nil, err
	}
	messageText, ok := msg.Content.(string)
	if !ok {
		return nil, nil
	}

	nextCompletion := p.modelProvider.ExtractCompletion(messageText)

	postprocessed, ok := postprocessing.PostprocessCompletion(postprocessing.PostprocessCompletionParams{
		Completion: nextCompletion,
		Model:      llmModelName(model),
		Prefix:     helper.PrunedPrefix,
		Suffix:     helper.PrunedSuffix,
	})
	if !ok {
		return nil, nil
	}
	nextCompletion = postprocessed

	if p.promptMetadata == nil {
		return nil, nil
	}

	params := HandleDiffParams{
		Helper:                  helper,
		EditableRegionStartLine: editableRegionStartLine,
		EditableRegionEndLine:   editableRegionEndLine,
		StartTime:               startTime,
		LLM:                     model,
		NextCompletion:          nextCompletion,
		PromptMetadata:          *p.promptMetadata,
		IDE:                     p.ide,
	}

	usingFullFileDiff := opts != nil && opts.UsingFullFileDiff
	var outcome *NextEditOutcome
	if usingFullFileDiff {
		outcome, err = p.modelProvider.HandleFullFileDiff(ctx, params)
	} else {
		outcome, err = p.modelProvider.HandlePartialFileDiff(ctx, params)
	}
	if err != nil {
		return nil, err
	}

	if outcome != nil {
		p.previousCompletions = append([]*NextEditOutcome{outcome}, p.previousCompletions...)
		if err := p.markDisplayedIfJetBrains(ctx, helper.Input.CompletionID, outcome); err != nil {
			return outcome, err
		}
	}
	return outcome, nil
}

func (p *NextEditProvider) markDisplayedIfJetBrains(ctx context.Context, completionID string, outcome *NextEditOutcome) error {
	info, err := p.ide.GetIdeInfo(ctx)
	if err != nil {
		return err
	}
	if info.IdeType == "jetbrains" {
		p.MarkDisplayed(completionID, outcome)
	}
	return nil
}

// ProvideInlineCompletionItemsWithChain 供预取队列在后台调用：基于上一个 outcome 的位置构造输入再走主流程。
func (p *NextEditProvider) ProvideInlineCompletionItemsWithChain(
	ctx context.Context,
	chainCtx ChainInputContext,
	nextEditLocation core.RangeInFile,
	usingFullFileDiff bool,
) (*NextEditOutcome, error) {
	previousOutcome := p.GetPreviousCompletion()
	if previousOutcome == nil {
		fmt.Println("previousOutcome is undefined")
		return nil, nil
	}

	input := buildAutocompleteInputFromChain(previousOutcome, nextEditLocation, chainCtx)
	return p.ProvideInlineCompletionItems(ctx, input, ctx, &ChainOptions{
		WithChain:         true,
		UsingFullFileDiff: usingFullFileDiff,
	})
}

func buildAutocompleteInputFromChain(
	previousOutcome *NextEditOutcome,
	nextEditableRegion core.RangeInFile,
	chainCtx ChainInputContext,
) autocompleteutil.AutocompleteInput {
	return autocompleteutil.AutocompleteInput{
		IsUntitledFile: chainCtx.IsUntitledFile,
		CompletionID:   chainCtx.CompletionID,
		Filepath:       previousOutcome.FileURI,
		Pos: core.Position{
			Line:      nextEditableRegion.Range.Start.Line,
			Character: nextEditableRegion.Range.Start.Character,
		},
		RecentlyVisitedRanges:    chainCtx.RecentlyVisitedRanges,
		RecentlyEditedRanges:     chainCtx.RecentlyEditedRanges,
		ManuallyPassFileContents: chainCtx.ManuallyPassFileContents,
		ManuallyPassPrefix:       chainCtx.ManuallyPassPrefix,
		SelectedCompletionInfo:   chainCtx.SelectedCompletionInfo,
	}
}

// llmModelName 从 ILLM 上取模型名（读取配置层包装暴露的元信息）。
func llmModelName(l core.ILLM) string {
	if l == nil {
		return ""
	}
	if meta, ok := l.(interface{ ConfigModel() string }); ok {
		return meta.ConfigModel()
	}
	return ""
}

// llmTitle 从 ILLM 上取标题。
func llmTitle(l core.ILLM) string {
	if l == nil {
		return ""
	}
	if meta, ok := l.(interface{ ConfigTitle() string }); ok {
		return meta.ConfigTitle()
	}
	return ""
}
