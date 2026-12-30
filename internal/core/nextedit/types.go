// 文件用途：next-edit 结果与提示词相关类型（结果、提示词元信息、模型上下文、模板变量与配置）。
// 来源：core/nextEdit/types.ts
package nextedit

import (
	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/autocomplete/snippets"
	autocompleteutil "github.com/linanwanttodo/TNT/internal/core/autocomplete/util"
)

// RecentlyEditedRange 与 autocomplete 侧的最近编辑区间同义（TS 在两个文件里各写了一份）。
type RecentlyEditedRange = autocompleteutil.RecentlyEditedRange

// AutocompleteInput 与 autocomplete 侧的请求输入同义。
type AutocompleteInput = autocompleteutil.AutocompleteInput

// NextEditOutcome 是一次 next-edit 的结果与统计信息。
// 内嵌 TabAutocompleteOptions：TS 侧 extend 该接口，BaseNextEditProvider 会把 helper.options 展开进来。
type NextEditOutcome struct {
	core.TabAutocompleteOptions
	Elapsed                 int64           `json:"elapsed"`
	ModelProvider           string          `json:"modelProvider"`
	ModelName               string          `json:"modelName"`
	CompletionOptions       any             `json:"completionOptions"`
	CompletionID            string          `json:"completionId"`
	GitRepo                 string          `json:"gitRepo,omitempty"`
	UniqueID                string          `json:"uniqueId"`
	RequestID               string          `json:"requestId,omitempty"`
	Timestamp               int64           `json:"timestamp"`
	FileURI                 string          `json:"fileUri"`
	WorkspaceDirURI         string          `json:"workspaceDirUri"`
	Prompt                  string          `json:"prompt"`
	UserEdits               string          `json:"userEdits"`
	UserExcerpts            string          `json:"userExcerpts"`
	OriginalEditableRange   string          `json:"originalEditableRange"`
	Completion              string          `json:"completion"`
	CursorPosition          core.Position   `json:"cursorPosition"`
	FinalCursorPosition     core.Position   `json:"finalCursorPosition"`
	Accepted                *bool           `json:"accepted,omitempty"`
	Aborted                 *bool           `json:"aborted,omitempty"`
	EditableRegionStartLine int             `json:"editableRegionStartLine"`
	EditableRegionEndLine   int             `json:"editableRegionEndLine"`
	DiffLines               []core.DiffLine `json:"diffLines"`
}

// PromptMetadata 是用于日志的提示词元信息。
type PromptMetadata struct {
	Prompt       Prompt `json:"prompt"`
	UserEdits    string `json:"userEdits"`
	UserExcerpts string `json:"userExcerpts"`
}

// NextEditTemplate 是一个模型对应的提示词模板。
type NextEditTemplate struct {
	Template string `json:"template"`
}

// Prompt 是一条系统或用户提示词。
type Prompt struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// InstinctTemplateVars 是 Instinct 模板变量。
type InstinctTemplateVars struct {
	ContextSnippets    string `json:"contextSnippets"`
	CurrentFileContent string `json:"currentFileContent"`
	EditDiffHistory    string `json:"editDiffHistory"`
	CurrentFilePath    string `json:"currentFilePath"`
	LanguageShorthand  string `json:"languageShorthand"`
}

// MercuryTemplateVars 是 Mercury Coder 模板变量。
type MercuryTemplateVars struct {
	RecentlyViewedCodeSnippets string `json:"recentlyViewedCodeSnippets"`
	CurrentFileContent         string `json:"currentFileContent"`
	EditDiffHistory            string `json:"editDiffHistory"`
	CurrentFilePath            string `json:"currentFilePath"`
}

// ModelSpecificContext 是构造提示词所需的全部上下文。
type ModelSpecificContext struct {
	Helper                  *autocompleteutil.HelperVars `json:"-"`
	SnippetPayload          *snippets.SnippetPayload     `json:"-"`
	EditableRegionStartLine int                          `json:"editableRegionStartLine"`
	EditableRegionEndLine   int                          `json:"editableRegionEndLine"`
	DiffContext             []string                     `json:"diffContext"`
	AutocompleteContext     string                       `json:"autocompleteContext"`
	HistoryDiff             string                       `json:"historyDiff,omitempty"`
	WorkspaceDirs           []string                     `json:"workspaceDirs,omitempty"`
}

// EditableRegionConfig 是可编辑区计算配置。
type EditableRegionConfig struct {
	UsingFullFileDiff *bool `json:"usingFullFileDiff,omitempty"`
	MaxTokens         *int  `json:"maxTokens,omitempty"`
	TopMargin         *int  `json:"topMargin,omitempty"`
	BottomMargin      *int  `json:"bottomMargin,omitempty"`
}

// PromptConfig 是提示词生成配置。
type PromptConfig struct {
	IncludeHistory     *bool `json:"includeHistory,omitempty"`
	IncludeRecentEdits *bool `json:"includeRecentEdits,omitempty"`
	MaxContextSnippets *int  `json:"maxContextSnippets,omitempty"`
}
