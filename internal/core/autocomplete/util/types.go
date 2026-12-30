// 文件用途：自动补全的输入/结果类型（含最近编辑区间的类型定义）。
// 来源：core/autocomplete/util/types.ts
package util

import (
	"github.com/linanwanttodo/TNT/internal/core"
)

// AutocompleteSnippetType 是补全上下文片段的来源类型。
// 说明：TS 把片段类型定义在 autocomplete/snippets/types.ts，但 Go 侧 snippets 包要 import util（HelperVars），
// 若 util 再 import snippets 会形成包循环，因此片段类型定义在 util 侧，snippets 包用类型别名转出。
type AutocompleteSnippetType string

const (
	// AutocompleteSnippetTypeCode 是代码片段。
	AutocompleteSnippetTypeCode AutocompleteSnippetType = "code"
	// AutocompleteSnippetTypeDiff 是 diff 片段。
	AutocompleteSnippetTypeDiff AutocompleteSnippetType = "diff"
	// AutocompleteSnippetTypeClipboard 是剪贴板片段。
	AutocompleteSnippetTypeClipboard AutocompleteSnippetType = "clipboard"
	// AutocompleteSnippetTypeStatic 是静态上下文片段。
	AutocompleteSnippetTypeStatic AutocompleteSnippetType = "static"
)

// AutocompleteCodeSnippet 是代码片段（snippets/types.ts 的 AutocompleteCodeSnippet）。
type AutocompleteCodeSnippet struct {
	Content  string                  `json:"content"`
	Type     AutocompleteSnippetType `json:"type"`
	Filepath string                  `json:"filepath"`
}

// AutocompleteDiffSnippet 是 diff 片段。
type AutocompleteDiffSnippet struct {
	Content string                  `json:"content"`
	Type    AutocompleteSnippetType `json:"type"`
}

// AutocompleteClipboardSnippet 是剪贴板片段。
type AutocompleteClipboardSnippet struct {
	Content  string                  `json:"content"`
	Type     AutocompleteSnippetType `json:"type"`
	CopiedAt string                  `json:"copiedAt"`
}

// AutocompleteStaticSnippet 是静态上下文片段。
type AutocompleteStaticSnippet struct {
	Content  string                  `json:"content"`
	Type     AutocompleteSnippetType `json:"type"`
	Filepath string                  `json:"filepath"`
}

// RecentlyEditedRange 是带时间戳、行内容与符号集合的最近编辑区间。
type RecentlyEditedRange struct {
	core.RangeInFile
	Timestamp int64               `json:"timestamp"`
	Lines     []string            `json:"lines"`
	Symbols   map[string]struct{} `json:"-"`
}

// SelectedCompletionInfo 是编辑器里已选中的补全片段（如 Copilot 的 ghost text）。
type SelectedCompletionInfo struct {
	Text  string     `json:"text"`
	Range core.Range `json:"range"`
}

// AutocompleteInput 是一次自动补全请求的输入。
type AutocompleteInput struct {
	IsUntitledFile        bool                      `json:"isUntitledFile"`
	CompletionID          string                    `json:"completionId"`
	Filepath              string                    `json:"filepath"`
	Pos                   core.Position             `json:"pos"`
	RecentlyVisitedRanges []AutocompleteCodeSnippet `json:"recentlyVisitedRanges"`
	RecentlyEditedRanges  []RecentlyEditedRange     `json:"recentlyEditedRanges"`
	// ManuallyPassFileContents 用于 notebook 文件，调用方直接传内容而不读盘。
	ManuallyPassFileContents *string `json:"manuallyPassFileContents,omitempty"`
	// ManuallyPassPrefix 用于 VS Code 的 git commit 输入框。
	ManuallyPassPrefix     *string                 `json:"manuallyPassPrefix,omitempty"`
	SelectedCompletionInfo *SelectedCompletionInfo `json:"selectedCompletionInfo,omitempty"`
	InjectDetails          *string                 `json:"injectDetails,omitempty"`
}

// AutocompleteOutcome 是一次自动补全的完整结果与统计信息。
// 内嵌 TabAutocompleteOptions：TS 侧 extend 了该选项接口，JSON 字段随之平铺。
type AutocompleteOutcome struct {
	core.TabAutocompleteOptions
	Accepted                       *bool  `json:"accepted,omitempty"`
	Time                           int64  `json:"time"`
	Prefix                         string `json:"prefix"`
	Suffix                         string `json:"suffix"`
	Prompt                         string `json:"prompt"`
	Completion                     string `json:"completion"`
	ModelProvider                  string `json:"modelProvider"`
	ModelName                      string `json:"modelName"`
	CompletionOptions              any    `json:"completionOptions"`
	CacheHit                       bool   `json:"cacheHit"`
	NumLines                       int    `json:"numLines"`
	Filepath                       string `json:"filepath"`
	GitRepo                        string `json:"gitRepo,omitempty"`
	CompletionID                   string `json:"completionId"`
	UniqueID                       string `json:"uniqueId"`
	Timestamp                      string `json:"timestamp"`
	EnabledStaticContextualization *bool  `json:"enabledStaticContextualization,omitempty"`
}
