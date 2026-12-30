// Code 上下文提供者：按 id 取代码片段，并按索引标签列出子菜单。
//
// 来源：core/context/providers/CodeContextProvider.ts
package providers

import (
	"context"
	"errors"
	"strconv"

	"github.com/linanwanttodo/TNT/internal/core"
	ctxpkg "github.com/linanwanttodo/TNT/internal/core/context"
)

const maxCodeSubmenuItems = 10_000

// shortcut: core/indexing/CodeSnippetsIndex（batch 12）未落盘，两个索引读写经钩子注入。
var GetCodeSnippetForID = func(ctx context.Context, id int, workspaceDirs []string) (core.ContextItem, error) {
	return core.ContextItem{}, errors.New("code snippets index is unavailable")
}

var GetAllCodeSnippetsForTag = func(ctx context.Context, tag core.IndexTag) ([]core.ContextSubmenuItem, error) {
	return []core.ContextSubmenuItem{}, nil
}

// CodeContextProvider 提供代码片段。
type CodeContextProvider struct {
	*ctxpkg.BaseContextProvider
}

var codeDescription = core.ContextProviderDescription{
	Title:             "code",
	DisplayTitle:      "Code",
	Description:       "Type to search",
	Type:              core.ContextProviderTypeSubmenu,
	DependsOnIndexing: []core.ContextIndexingType{"chunk", "codeSnippets"},
}

// NewCodeContextProvider 创建 code 提供者。
func NewCodeContextProvider(options map[string]any) *CodeContextProvider {
	return &CodeContextProvider{
		BaseContextProvider: ctxpkg.NewBaseContextProvider(options, codeDescription),
	}
}

// GetContextItems 按 query 中的 id 返回片段。
func (p *CodeContextProvider) GetContextItems(ctx context.Context, query string, extras core.ContextProviderExtras) ([]core.ContextItem, error) {
	workspaceDirs, err := extras.IDE.GetWorkspaceDirs(ctx)
	if err != nil {
		return nil, err
	}
	id, _ := strconv.Atoi(providerTrimSpace(query))
	item, err := GetCodeSnippetForID(ctx, id, workspaceDirs)
	if err != nil {
		return nil, err
	}
	return []core.ContextItem{item}, nil
}

// LoadSubmenuItems 列出所有代码片段（最多 maxCodeSubmenuItems 个标签的结果）。
func (p *CodeContextProvider) LoadSubmenuItems(ctx context.Context, args core.LoadSubmenuItemsArgs) ([]core.ContextSubmenuItem, error) {
	tags, err := args.IDE.GetTags(ctx, "codeSnippets")
	if err != nil {
		return nil, err
	}
	lists := make([][]core.ContextSubmenuItem, 0, len(tags))
	for _, tag := range tags {
		items, err := GetAllCodeSnippetsForTag(ctx, tag)
		if err != nil {
			return nil, err
		}
		lists = append(lists, items)
	}
	if len(lists) > maxCodeSubmenuItems {
		lists = lists[len(lists)-maxCodeSubmenuItems:]
	}
	submenuItems := []core.ContextSubmenuItem{}
	for _, list := range lists {
		submenuItems = append(submenuItems, list...)
	}
	return submenuItems, nil
}
