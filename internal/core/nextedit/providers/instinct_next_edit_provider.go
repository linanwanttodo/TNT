// 文件用途：Instinct 模型的 next-edit provider：拼装 Instinct 提示词、计算可编辑区与窗口。
// 来源：core/nextEdit/providers/InstinctNextEditProvider.ts
package providers

import (
	"context"
	"strings"

	autocompleteutil "github.com/linanwanttodo/TNT/internal/core/autocomplete/util"
	"github.com/linanwanttodo/TNT/internal/core/llm"
	nextedit "github.com/linanwanttodo/TNT/internal/core/nextedit"
	"github.com/linanwanttodo/TNT/internal/core/nextedit/templating"
)

// InstinctProvider 是 Instinct 模型的 provider。
type InstinctProvider struct {
	*BaseNextEditModelProvider
	templateRenderer *templating.PromptTemplateRenderer
}

// NewInstinctProvider 创建并注册 Instinct provider。
func NewInstinctProvider() *InstinctProvider {
	template := templating.NextEditModelTemplates[llm.NextEditModelInstinct]
	return &InstinctProvider{
		BaseNextEditModelProvider: NewBaseNextEditModelProvider(llm.NextEditModelInstinct),
		templateRenderer:          templating.NewPromptTemplateRenderer(template.Template),
	}
}

func init() {
	nextedit.RegisterNextEditProviderFactory(llm.NextEditModelInstinct, func() nextedit.NextEditModelProvider {
		return NewInstinctProvider()
	})
}

// GetSystemPrompt 返回 Instinct 的系统提示词。
func (p *InstinctProvider) GetSystemPrompt() string {
	return nextedit.InstinctSystemPrompt
}

// GetWindowSize 返回 Instinct 的窗口边距。
func (p *InstinctProvider) GetWindowSize() nextedit.ModelWindowSize {
	return nextedit.ModelWindowSize{TopMargin: 1, BottomMargin: 5}
}

// ShouldInjectUniqueToken Instinct 不使用唯一 token。
func (p *InstinctProvider) ShouldInjectUniqueToken() bool { return false }

// ExtractCompletion Instinct 直接返回模型输出。
func (p *InstinctProvider) ExtractCompletion(message string) string { return message }

type instinctPromptContext struct {
	ContextSnippets         string
	CurrentFileContent      string
	WindowStart             int
	WindowEnd               int
	EditableRegionStartLine int
	EditableRegionEndLine   int
	EditDiffHistory         []string
	CurrentFilePath         string
	LanguageShorthand       string
}

// buildPromptContext 计算光标上下 25 行窗口，并把可编辑区夹在窗口内。
func (p *InstinctProvider) buildPromptContext(modelContext *nextedit.ModelSpecificContext) instinctPromptContext {
	helper := modelContext.Helper
	windowStart := maxIntValue(0, helper.Pos.Line-25)
	windowEnd := minIntValue(len(helper.FileLines)-1, helper.Pos.Line+25)

	adjustedEditableStart := maxIntValue(windowStart, modelContext.EditableRegionStartLine)
	adjustedEditableEnd := minIntValue(windowEnd, modelContext.EditableRegionEndLine)

	return instinctPromptContext{
		ContextSnippets:         modelContext.AutocompleteContext,
		CurrentFileContent:      helper.FileContents,
		WindowStart:             windowStart,
		WindowEnd:               windowEnd,
		EditableRegionStartLine: adjustedEditableStart,
		EditableRegionEndLine:   adjustedEditableEnd,
		EditDiffHistory:         modelContext.DiffContext,
		CurrentFilePath:         helper.Filepath,
		LanguageShorthand:       helper.Lang.Name,
	}
}

// BuildPromptContext 对外暴露提示词上下文（对应 TS 的 any 返回值）。
func (p *InstinctProvider) BuildPromptContext(modelContext *nextedit.ModelSpecificContext) any {
	return p.buildPromptContext(modelContext)
}

func (p *InstinctProvider) renderUserPrompt(modelContext *nextedit.ModelSpecificContext) string {
	promptCtx := p.buildPromptContext(modelContext)
	templateVars := map[string]string{
		"contextSnippets": templating.ContextSnippetsBlock(promptCtx.ContextSnippets),
		"currentFileContent": templating.InstinctCurrentFileContentBlock(
			promptCtx.CurrentFileContent,
			promptCtx.WindowStart,
			promptCtx.WindowEnd,
			promptCtx.EditableRegionStartLine,
			promptCtx.EditableRegionEndLine,
			modelContext.Helper.Pos,
		),
		"editDiffHistory":   templating.InstinctEditHistoryBlock(promptCtx.EditDiffHistory),
		"currentFilePath":   promptCtx.CurrentFilePath,
		"languageShorthand": promptCtx.LanguageShorthand,
	}
	return p.templateRenderer.Render(templateVars)
}

// GeneratePrompts 生成 system + user 两条提示词。
func (p *InstinctProvider) GeneratePrompts(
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
func (p *InstinctProvider) BuildPromptMetadata(modelContext *nextedit.ModelSpecificContext) nextedit.PromptMetadata {
	promptCtx := p.buildPromptContext(modelContext)
	userPromptContent := p.renderUserPrompt(modelContext)
	currentFileContent := templating.InstinctCurrentFileContentBlock(
		promptCtx.CurrentFileContent,
		promptCtx.WindowStart,
		promptCtx.WindowEnd,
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

// CalculateEditableRegion 按加密 token 预算（512）算可编辑区，或用窗口边距。
func (p *InstinctProvider) CalculateEditableRegion(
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

func maxIntValue(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func minIntValue(a, b int) int {
	if a < b {
		return a
	}
	return b
}
