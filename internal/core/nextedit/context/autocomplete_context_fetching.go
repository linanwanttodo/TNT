// 文件用途：按给定位置生成“如果此刻做自动补全会用到的上下文前缀”，供 next-edit 复用并作为其历史上下文。
// 来源：core/nextEdit/context/autocompleteContextFetching.ts
package context

import (
	"context"
	"fmt"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/autocomplete"
	autocompletecontext "github.com/linanwanttodo/TNT/internal/core/autocomplete/context"
	"github.com/linanwanttodo/TNT/internal/core/autocomplete/snippets"
	"github.com/linanwanttodo/TNT/internal/core/autocomplete/templating"
	autocompleteutil "github.com/linanwanttodo/TNT/internal/core/autocomplete/util"
	"github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/indexing"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// GetAutocompleteContext 复刻自动补全的上下文生成流程但不真正触发补全，返回渲染后的前缀文本。
// autocompleteModel 可为 core.ILLM 或模型名字符串（nil 表示使用配置里的自动补全模型）。
func GetAutocompleteContext(
	ctx context.Context,
	filepath string,
	pos core.Position,
	ide core.IDE,
	configHandler *config.ConfigHandler,
	getDefinitionsFromLsp autocomplete.GetLspDefinitionsFunction,
	recentlyEditedRanges []autocompleteutil.RecentlyEditedRange,
	recentlyVisitedRanges []autocompleteutil.AutocompleteCodeSnippet,
	maxPromptTokens int,
	manuallyPassFileContents string,
	autocompleteModel any,
) (string, error) {
	if recentlyEditedRanges == nil {
		recentlyEditedRanges = []autocompleteutil.RecentlyEditedRange{}
	}
	if recentlyVisitedRanges == nil {
		recentlyVisitedRanges = []autocompleteutil.AutocompleteCodeSnippet{}
	}

	manualContents := manuallyPassFileContents
	input := autocompleteutil.AutocompleteInput{
		IsUntitledFile:           false,
		CompletionID:             fmt.Sprintf("context-fetch-%d", time.Now().UnixMilli()),
		Filepath:                 filepath,
		Pos:                      pos,
		RecentlyVisitedRanges:    recentlyVisitedRanges,
		RecentlyEditedRanges:     recentlyEditedRanges,
		ManuallyPassFileContents: &manualContents,
	}

	result := configHandler.LoadConfig(ctx)
	if result.Config == nil {
		return "", fmt.Errorf("No config available")
	}
	cfg := result.Config

	if indexing.IsSecurityConcern(input.Filepath) {
		return "", fmt.Errorf("File is a security concern, autocomplete disabled")
	}

	// 只取模板选择用的模型名；TS 还会合并 finalModel.autocompleteOptions，
	// 但 Go 的 core.ILLM 没有暴露该字段（见上一条 shortcut）。
	modelNameForTemplating := ""
	configuredModel := cfg.SelectedModelByRole["autocomplete"]

	switch model := autocompleteModel.(type) {
	case nil:
		if configuredModel == nil {
			return "", fmt.Errorf("No autocomplete model configured and no model provided")
		}
		modelNameForTemplating = llmModelNameOf(configuredModel)
	case string:
		var foundModel core.ILLM
		for _, candidate := range cfg.ModelsByRole["autocomplete"] {
			if llmTitleOf(candidate) == model {
				foundModel = candidate
				break
			}
		}
		if foundModel != nil {
			modelNameForTemplating = llmModelNameOf(foundModel)
		} else {
			if configuredModel == nil {
				return "", fmt.Errorf("No autocomplete model configured and provided model not found in config")
			}
			modelNameForTemplating = model
		}
	default:
		if llmModel, ok := model.(core.ILLM); ok {
			modelNameForTemplating = llmModelNameOf(llmModel)
		} else {
			return "", fmt.Errorf("No autocomplete model configured and no model provided")
		}
	}

	options := MergeAutocompleteOptions(util.DefaultAutocompleteOpts, cfg.TabAutocompleteOptions)

	if maxPromptTokens != 0 {
		options.MaxPromptTokens = maxPromptTokens
	}

	// shortcut: core.ILLM 未暴露 promptTemplates，模型级 autocomplete 模板这里读不到，等 batch 06 对齐 ILLM 字段后补上。

	helper, err := autocompleteutil.HelperVarsCreate(ctx, input, options, modelNameForTemplating, ide)
	if err != nil {
		return "", err
	}

	contextRetrievalService := autocompletecontext.NewContextRetrievalService(ide)
	contextRetrievalService.InitializeForFile(filepath)

	type snippetsResult struct {
		payload *snippets.SnippetPayload
		err     error
	}
	type dirsResult struct {
		dirs []string
		err  error
	}
	snippetsCh := make(chan snippetsResult, 1)
	dirsCh := make(chan dirsResult, 1)
	go func() {
		payload, payloadErr := snippets.GetAllSnippetsWithoutRace(ctx, snippets.GetAllSnippetsParams{
			Helper:                  helper,
			IDE:                     ide,
			GetDefinitionsFromLsp:   getDefinitionsFromLsp,
			ContextRetrievalService: contextRetrievalService,
		})
		snippetsCh <- snippetsResult{payload: payload, err: payloadErr}
	}()
	go func() {
		dirs, dirsErr := ide.GetWorkspaceDirs(ctx)
		dirsCh <- dirsResult{dirs: dirs, err: dirsErr}
	}()
	snippetResult := <-snippetsCh
	dirsResultValue := <-dirsCh
	if snippetResult.err != nil {
		return "", snippetResult.err
	}
	if dirsResultValue.err != nil {
		return "", dirsResultValue.err
	}

	rendered, err := templating.RenderPrompt(ctx, templating.RenderPromptParams{
		SnippetPayload: snippetResult.payload,
		WorkspaceDirs:  dirsResultValue.dirs,
		Helper:         helper,
	})
	if err != nil {
		return "", err
	}

	return rendered.Prefix, nil
}

// MergeAutocompleteOptions 用配置里的非零字段覆盖默认选项（对应 TS 的对象展开）。
func MergeAutocompleteOptions(base core.TabAutocompleteOptions, override *core.TabAutocompleteOptions) core.TabAutocompleteOptions {
	if override == nil {
		return base
	}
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

// llmTitleOf / llmModelNameOf 从 ILLM 读取配置层暴露的标题与模型名（Go 的 ILLM 接口没有直接字段）。
func llmTitleOf(l core.ILLM) string {
	if l == nil {
		return ""
	}
	if meta, ok := l.(interface{ ConfigTitle() string }); ok {
		return meta.ConfigTitle()
	}
	return ""
}

func llmModelNameOf(l core.ILLM) string {
	if l == nil {
		return ""
	}
	if meta, ok := l.(interface{ ConfigModel() string }); ok {
		if name := meta.ConfigModel(); name != "" {
			return name
		}
	}
	return ""
}
