// 搜索上下文提供者：用 ripgrep 精确搜索工作区并把格式化结果交给模型。
//
// 来源：core/context/providers/SearchContextProvider.ts
package providers

import (
	"context"
	"fmt"

	"github.com/linanwanttodo/TNT/internal/core"
	ctxpkg "github.com/linanwanttodo/TNT/internal/core/context"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

const defaultMaxSearchContextResults = 200

// SearchContextProvider 提供工作区搜索结果。
type SearchContextProvider struct {
	*ctxpkg.BaseContextProvider
}

var searchDescription = core.ContextProviderDescription{
	Title:          "search",
	DisplayTitle:   "Search",
	Description:    "Use ripgrep to exact search the workspace",
	Type:           core.ContextProviderTypeQuery,
	RenderInlineAs: "",
}

// NewSearchContextProvider 创建 search 提供者。
func NewSearchContextProvider(options map[string]any) *SearchContextProvider {
	return &SearchContextProvider{
		BaseContextProvider: ctxpkg.NewBaseContextProvider(options, searchDescription),
	}
}

// GetContextItems 执行搜索并返回格式化结果；只限制结果条数，不截断字符。
func (p *SearchContextProvider) GetContextItems(ctx context.Context, query string, extras core.ContextProviderExtras) ([]core.ContextItem, error) {
	maxResults := defaultMaxSearchContextResults
	if value, ok := p.Options["maxResults"]; ok {
		if parsed, ok := providerToInt(value); ok {
			maxResults = parsed
		}
	}
	results, err := extras.IDE.GetSearchResults(ctx, query, maxResults)
	if err != nil {
		return nil, err
	}
	formatted := util.FormatGrepSearchResults(results, 0).Formatted
	return []core.ContextItem{{
		Description: "Search results",
		Content:     fmt.Sprintf("Results of searching codebase for \"%s\":\n\n%s", query, formatted),
		Name:        "Search results",
	}}, nil
}
