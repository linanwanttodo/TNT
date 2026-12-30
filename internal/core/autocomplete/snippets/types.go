// 补全上下文片段类型：为避免 Go 包循环（snippets 需要 import util 取 HelperVars），
// 类型定义位于 internal/core/autocomplete/util/types.go，此处以别名转出保持 TS 的导入路径语义。
// 来源：core/autocomplete/snippets/types.ts
package snippets

import autocompleteutil "github.com/linanwanttodo/TNT/internal/core/autocomplete/util"

// AutocompleteSnippetType 是片段来源类型。
type AutocompleteSnippetType = autocompleteutil.AutocompleteSnippetType

const (
	AutocompleteSnippetTypeCode      = autocompleteutil.AutocompleteSnippetTypeCode
	AutocompleteSnippetTypeDiff      = autocompleteutil.AutocompleteSnippetTypeDiff
	AutocompleteSnippetTypeClipboard = autocompleteutil.AutocompleteSnippetTypeClipboard
	AutocompleteSnippetTypeStatic    = autocompleteutil.AutocompleteSnippetTypeStatic
)

// AutocompleteCodeSnippet 是代码片段。
type AutocompleteCodeSnippet = autocompleteutil.AutocompleteCodeSnippet

// AutocompleteDiffSnippet 是 diff 片段。
type AutocompleteDiffSnippet = autocompleteutil.AutocompleteDiffSnippet

// AutocompleteClipboardSnippet 是剪贴板片段。
type AutocompleteClipboardSnippet = autocompleteutil.AutocompleteClipboardSnippet

// AutocompleteStaticSnippet 是静态上下文片段。
type AutocompleteStaticSnippet = autocompleteutil.AutocompleteStaticSnippet

// AutocompleteSnippet 是四类片段的联合展平体（对应 TS 的 AutocompleteSnippet 联合类型）。
// 调用方按 Type 字段区分，缺省字段为空。
type AutocompleteSnippet struct {
	Content  string                  `json:"content"`
	Type     AutocompleteSnippetType `json:"type"`
	Filepath string                  `json:"filepath,omitempty"`
	CopiedAt string                  `json:"copiedAt,omitempty"`
}
