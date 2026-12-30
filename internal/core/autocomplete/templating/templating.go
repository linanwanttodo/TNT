// 补全提示词渲染入口：准备上下文、编译前缀/后缀、格式化片段并渲染模板。
// 来源：core/autocomplete/templating/index.ts
package templating

import (
	"context"
	"math"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/autocomplete/snippets"
	autocompleteutil "github.com/linanwanttodo/TNT/internal/core/autocomplete/util"
	"github.com/linanwanttodo/TNT/internal/core/llm"
	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
)

// TemplateForModelFn 可被测试替换（对应 TS 测试 mock getTemplateForModel）。
var TemplateForModelFn = GetTemplateForModel

// TokenLimitLLM 是 RenderPromptWithTokenLimit 需要的 LLM 能力
// （TS 里直接读 ILLM 的 contextLength / model / completionOptions.maxTokens）。
type TokenLimitLLM struct {
	ContextLength int
	ModelName     string
	MaxTokens     *int
}

// RenderPromptParams 是 RenderPrompt 的入参。
type RenderPromptParams struct {
	SnippetPayload *snippets.SnippetPayload
	WorkspaceDirs  []string
	Helper         *autocompleteutil.HelperVars
}

// RenderPromptWithTokenLimitParams 额外接收 LLM（可为 nil）。
type RenderPromptWithTokenLimitParams struct {
	SnippetPayload *snippets.SnippetPayload
	WorkspaceDirs  []string
	Helper         *autocompleteutil.HelperVars
	LLM            *TokenLimitLLM
}

// RenderPromptResult 是渲染结果。
type RenderPromptResult struct {
	Prompt            string
	Prefix            string
	Suffix            string
	CompletionOptions core.LLMFullCompletionOptions
}

func getTemplate(helper *autocompleteutil.HelperVars) AutocompleteTemplate {
	if helper.Options.Template != "" {
		return AutocompleteTemplate{
			Template:          helper.Options.Template,
			CompletionOptions: &core.BaseCompletionOptions{},
		}
	}
	return TemplateForModelFn(helper.ModelName)
}

// renderStringTemplate 替换字符串模板中的变量占位符
// （TS 用 Handlebars.compile；模板只用下列变量，直接替换等价，包括 {{{x}}} 三花括号写法）。
func renderStringTemplate(template, prefix, suffix string, lang coreutil.LanguageInfo, filepath, reponame string) string {
	filename := coreutil.GetURIPathBasename(filepath)
	replacer := strings.NewReplacer(
		"{{{prefix}}}", prefix, "{{prefix}}", prefix,
		"{{{suffix}}}", suffix, "{{suffix}}", suffix,
		"{{{filename}}}", filename, "{{filename}}", filename,
		"{{{reponame}}}", reponame, "{{reponame}}", reponame,
		"{{{language}}}", lang.Name, "{{language}}", lang.Name,
	)
	return replacer.Replace(template)
}

type promptContext struct {
	prefix   string
	suffix   string
	reponame string
	template AutocompleteTemplate
	snippets []snippets.AutocompleteSnippet
}

// preparePromptContext 整合 renderPrompt 与 renderPromptWithTokenLimit 的共享准备逻辑。
func preparePromptContext(snippetPayload snippets.SnippetPayload, workspaceDirs []string, helper *autocompleteutil.HelperVars) promptContext {
	// 基础前后缀，考虑手动传入的 prefix
	prefix := helper.PrunedPrefix
	suffix := helper.PrunedSuffix
	if helper.Input.ManuallyPassPrefix != nil && *helper.Input.ManuallyPassPrefix != "" {
		prefix = *helper.Input.ManuallyPassPrefix
		suffix = ""
	}
	if suffix == "" {
		suffix = "\n"
	}

	baseDir := "myproject"
	if len(workspaceDirs) > 0 {
		baseDir = workspaceDirs[0]
	}
	reponame := coreutil.GetURIPathBasename(baseDir)

	template := getTemplate(helper)
	snippetList := GetSnippets(helper, snippetPayload)

	return promptContext{
		prefix:   prefix,
		suffix:   suffix,
		reponame: reponame,
		template: template,
		snippets: snippetList,
	}
}

// buildPrompt 应用前缀/后缀编译或片段格式化，再渲染模板。
func buildPrompt(
	template AutocompleteTemplate,
	prefix string,
	suffix string,
	helper *autocompleteutil.HelperVars,
	snippetList []snippets.AutocompleteSnippet,
	workspaceDirs []string,
	reponame string,
) (string, string, string) {
	if template.CompilePrefixSuffix != nil {
		prefix, suffix = template.CompilePrefixSuffix(
			prefix, suffix, helper.Filepath, reponame, snippetList, helper.WorkspaceUris,
		)
	} else {
		formatted := FormatSnippets(helper, snippetList, workspaceDirs)
		prefix = formatted + "\n" + prefix
	}

	var prompt string
	switch t := template.Template.(type) {
	case string:
		prompt = renderStringTemplate(t, prefix, suffix, helper.Lang, helper.Filepath, reponame)
	case TemplateFunc:
		prompt = t(prefix, suffix, helper.Filepath, reponame, helper.Lang.Name, snippetList, helper.WorkspaceUris)
	case func(string, string, string, string, string, []snippets.AutocompleteSnippet, []string) string:
		prompt = t(prefix, suffix, helper.Filepath, reponame, helper.Lang.Name, snippetList, helper.WorkspaceUris)
	}
	return prompt, prefix, suffix
}

func mergeCompletionOptions(base *core.BaseCompletionOptions, stopTokens []string) core.LLMFullCompletionOptions {
	var merged core.BaseCompletionOptions
	if base != nil {
		merged = *base
	}
	merged.Stop = stopTokens
	return core.LLMFullCompletionOptions{BaseCompletionOptions: merged}
}

func payloadOrDefault(payload *snippets.SnippetPayload) snippets.SnippetPayload {
	if payload == nil {
		return snippets.SnippetPayload{}
	}
	return *payload
}

// RenderPrompt 渲染补全提示词。
func RenderPrompt(ctx context.Context, params RenderPromptParams) (RenderPromptResult, error) {
	_ = ctx
	promptCtx := preparePromptContext(payloadOrDefault(params.SnippetPayload), params.WorkspaceDirs, params.Helper)

	prompt, compiledPrefix, compiledSuffix := buildPrompt(
		promptCtx.template, promptCtx.prefix, promptCtx.suffix, params.Helper, promptCtx.snippets, params.WorkspaceDirs, promptCtx.reponame,
	)

	stopTokens := GetStopTokens(promptCtx.template.CompletionOptions, params.Helper.Lang, params.Helper.ModelName)

	return RenderPromptResult{
		Prompt:            prompt,
		Prefix:            compiledPrefix,
		Suffix:            compiledSuffix,
		CompletionOptions: mergeCompletionOptions(promptCtx.template.CompletionOptions, stopTokens),
	}, nil
}

func pruneLength(llm_ *TokenLimitLLM, prompt string) float64 {
	contextLength := llm_.ContextLength
	reservedTokens := llm.DefaultMaxTokens
	if llm_.MaxTokens != nil {
		reservedTokens = *llm_.MaxTokens
	}
	safetyBuffer := llm.GetTokenCountingBufferSafety(contextLength)
	maxAllowedPromptTokens := float64(contextLength) - float64(reservedTokens) - safetyBuffer
	promptTokenCount := llm.CountTokens(prompt, llm_.ModelName)
	return float64(promptTokenCount) - maxAllowedPromptTokens
}

// RenderPromptWithTokenLimit 渲染提示词；当 llm 不为 nil 且超出其窗口预算时裁剪前后缀后重新渲染。
func RenderPromptWithTokenLimit(ctx context.Context, params RenderPromptWithTokenLimitParams) (RenderPromptResult, error) {
	_ = ctx
	promptCtx := preparePromptContext(payloadOrDefault(params.SnippetPayload), params.WorkspaceDirs, params.Helper)

	prefix := promptCtx.prefix
	suffix := promptCtx.suffix

	prompt, compiledPrefix, compiledSuffix := buildPrompt(
		promptCtx.template, prefix, suffix, params.Helper, promptCtx.snippets, params.WorkspaceDirs, promptCtx.reponame,
	)

	if params.LLM != nil {
		prune := pruneLength(params.LLM, prompt)
		if prune > 0 {
			tokensToDrop := prune
			prefixTokenCount := llm.CountTokens(prefix, params.Helper.ModelName)
			suffixTokenCount := llm.CountTokens(suffix, params.Helper.ModelName)
			totalContextTokens := prefixTokenCount + suffixTokenCount
			if totalContextTokens > 0 {
				dropPrefix := math.Ceil(tokensToDrop * (float64(prefixTokenCount) / float64(totalContextTokens)))
				dropSuffix := math.Ceil(tokensToDrop - dropPrefix)
				allowedPrefixTokens := int(math.Max(0, float64(prefixTokenCount)-dropPrefix))
				allowedSuffixTokens := int(math.Max(0, float64(suffixTokenCount)-dropSuffix))
				prefix = llm.PruneLinesFromTop(prefix, allowedPrefixTokens, params.Helper.ModelName)
				suffix = llm.PruneLinesFromBottom(suffix, allowedSuffixTokens, params.Helper.ModelName)
			}
			prompt, compiledPrefix, compiledSuffix = buildPrompt(
				promptCtx.template, prefix, suffix, params.Helper, promptCtx.snippets, params.WorkspaceDirs, promptCtx.reponame,
			)
		}
	}

	stopTokens := GetStopTokens(promptCtx.template.CompletionOptions, params.Helper.Lang, params.Helper.ModelName)

	return RenderPromptResult{
		Prompt:            prompt,
		Prefix:            compiledPrefix,
		Suffix:            compiledSuffix,
		CompletionOptions: mergeCompletionOptions(promptCtx.template.CompletionOptions, stopTokens),
	}, nil
}
