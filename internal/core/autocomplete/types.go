// 自动补全的共享类型：过时片段类型与 LSP 定义查询回调签名。
// 来源：core/autocomplete/types.ts
package autocomplete

import (
	"context"

	"github.com/linanwanttodo/TNT/internal/core"
	autocompleteutil "github.com/linanwanttodo/TNT/internal/core/autocomplete/util"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// AutocompleteSnippetDeprecated 是带可选分数的文件区间片段。
//
// Deprecated: 应使用更通用的 AutocompleteSnippet。
type AutocompleteSnippetDeprecated struct {
	core.RangeInFileWithContents
	Score *float64 `json:"score,omitempty"`
}

// GetLspDefinitionsFunction 按光标位置查询 LSP 定义片段。
// TS 的 AbortSignal 参数在 Go 侧以 ctx 表达。
type GetLspDefinitionsFunction func(
	ctx context.Context,
	filepath string,
	contents string,
	cursorIndex int,
	ide core.IDE,
	lang util.LanguageInfo,
) ([]autocompleteutil.AutocompleteCodeSnippet, error)
