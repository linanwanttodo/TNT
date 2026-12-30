// 文件用途：Mercury Coder 模型的 next-edit provider：拼装 Mercury 提示词、抽取 ``` 代码块中的补全。
// 来源：core/nextEdit/providers/MercuryCoderNextEditProvider.ts
package providers

import (
	"context"
	"strings"

	autocompleteutil "github.com/linanwanttodo/TNT/internal/core/autocomplete/util"
	"github.com/linanwanttodo/TNT/internal/core/llm"
	nextedit "github.com/linanwanttodo/TNT/internal/core/nextedit"
	"github.com/linanwanttodo/TNT/internal/core/nextedit/templating"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// MercuryCoderProvider 是 Mercury Coder 模型的 provider。
type MercuryCoderProvider struct {
	*BaseNextEditModelProvider
	templateRenderer *templating.PromptTemplateRenderer
}

// NewMercuryCoderProvider 创建并注册 Mercury Coder provider。
func NewMercuryCoderProvider() *MercuryCoderProvider {
	template := templating.NextEditModelTemplates[llm.NextEditModelMercuryCoder]
	return &MercuryCoderProvider{
		BaseNextEditModelProvider: NewBaseNextEditModelProvider(llm.NextEditModelMercuryCoder),
		templateRenderer:          templating.NewPromptTemplateRenderer(template.Template),
	}
}

func init() {
	nextedit.RegisterNextEditProviderFactory(llm.NextEditModelMercuryCoder, func() nextedit.NextEditModelProvider {
		return NewMercuryCoderProvider()
	})
}

// GetSystemPrompt 返回 Mercury 的系统提示词。
func (p *MercuryCoderProvider) GetSystemPrompt() string {
	return nextedit.MercurySystemPrompt
}

// GetWindowSize 返回 Mercury 的窗口边距。
func (p *MercuryCoderProvider) GetWindowSize() nextedit.ModelWindowSize {
	return nextedit.ModelWindowSize{TopMargin: 0, BottomMargin: 5}
}

// ShouldInjectUniqueToken Mercury 需要注入唯一 token。
func (p *MercuryCoderProvider) ShouldInjectUniqueToken() bool { return true }

// GetUniqueToken 返回注入用的唯一 token。
func (p *MercuryCoderProvider) GetUniqueToken() *string {
	token := nextedit.UniqueToken
	return &token
}

// ExtractCompletion 取消息中第一个 ``` 代码围栏之后、最后一个 ``` 之前的内容；找不到围栏返回空串。
func (p *MercuryCoderProvider) ExtractCompletion(message string) string {
	start := strings.Index(message, "```\n")
	end := strings.LastIndex(message, "\n```")
	if start == -1 || end == -1 || end <= start {
		return ""
	}
	return message[start+len("```\n") : end]
}

type mercuryPromptContext struct {
	RecentlyViewedCodeSnippets []templating.MercuryCodeSnippet
	CurrentFileContent         string
	EditableRegionStartLine    int
	EditableRegionEndLine      int
	EditDiffHistory            []string
	CurrentFilePath            string
}

// buildPromptContext 收集最近浏览片段、当前文件与编辑历史。
func (p *MercuryCoderProvider) buildPromptContext(modelContext *nextedit.ModelSpecificContext) mercuryPromptContext {
	helper := modelContext.Helper
	snippets := make([]templating.MercuryCodeSnippet, 0)
	if modelContext.SnippetPayload != nil {
		for _, snippet := range modelContext.SnippetPayload.RecentlyVisitedRangesSnippets {
			snippets = append(snippets, templating.MercuryCodeSnippet{Filepath: snippet.Filepath, Content: snippet.Content})
		}
	}
	return mercuryPromptContext{
		RecentlyViewedCodeSnippets: snippets,
		CurrentFileContent:         helper.FileContents,
		EditableRegionStartLine:    modelContext.EditableRegionStartLine,
		EditableRegionEndLine:      modelContext.EditableRegionEndLine,
		EditDiffHistory:            modelContext.DiffContext,
		CurrentFilePath:            util.GetURIPathBasename(helper.Filepath),
	}
}

// BuildPromptContext 对外暴露提示词上下文。
func (p *MercuryCoderProvider) BuildPromptContext(modelContext *nextedit.ModelSpecificContext) any {
	return p.buildPromptContext(modelContext)
}

func (p *MercuryCoderProvider) renderUserPrompt(modelContext *nextedit.ModelSpecificContext) string {
	promptCtx := p.buildPromptContext(modelContext)
	templateVars := map[string]string{
		"recentlyViewedCodeSnippets": templating.RecentlyViewedCodeSnippetsBlock(promptCtx.RecentlyViewedCodeSnippets),
		"currentFileContent": templating.MercuryCurrentFileContentBlock(
			promptCtx.CurrentFileContent,
			promptCtx.EditableRegionStartLine,
			promptCtx.EditableRegionEndLine,
			modelContext.Helper.Pos,
		),
		"editDiffHistory": templating.MercuryEditHistoryBlock(promptCtx.EditDiffHistory),
		"currentFilePath": promptCtx.CurrentFilePath,
	}
	return p.templateRenderer.Render(templateVars)
}

// GeneratePrompts 生成 system + user 两条提示词。
func (p *MercuryCoderProvider) GeneratePrompts(
	_ context.Context,
	modelContext *nextedit.ModelSpecificContext,
) ([]nextedit.Prompt, error) {
	userPromptContent := p.renderUserPrompt(modelContext)
	return []nextedit.Prompt{
		{Role: "system", Content: p.GetSystemPrompt()},
		{Role: "user", Content: userPromptContent},
	}, nil
}

// BuildPromptMetadata 生成用于日志的提示词元信息。
func (p *MercuryCoderProvider) BuildPromptMetadata(modelContext *nextedit.ModelSpecificContext) nextedit.PromptMetadata {
	promptCtx := p.buildPromptContext(modelContext)
	userPromptContent := p.renderUserPrompt(modelContext)
	currentFileContent := templating.MercuryCurrentFileContentBlock(
		promptCtx.CurrentFileContent,
		promptCtx.EditableRegionStartLine,
		promptCtx.EditableRegionEndLine,
		modelContext.Helper.Pos,
	)
	return nextedit.PromptMetadata{
		Prompt:       nextedit.Prompt{Role: "user", Content: userPromptContent},
		UserEdits:    strings.Join(promptCtx.EditDiffHistory, "\n"),
		UserExcerpts: currentFileContent,
	}
}

// CalculateEditableRegion 按 token 预算（512）算可编辑区，或用窗口边距。
func (p *MercuryCoderProvider) CalculateEditableRegion(
	helper *autocompleteutil.HelperVars,
	usingFullFileDiff bool,
) nextedit.EditableRegion {
	if usingFullFileDiff {
		return p.CalculateOptimalEditableRegion(helper, 512, "tokenizer")
	}
	window := p.GetWindowSize()
	return nextedit.EditableRegion{
		EditableRegionStartLine: maxIntValue(helper.Pos.Line-window.TopMargin, 0),
		EditableRegionEndLine:   minIntValue(helper.Pos.Line+window.BottomMargin, len(helper.FileLines)-1),
	}
}
