// 目录上下文提供者：按目录做向量/全文检索，并在子菜单列出目录。
//
// 来源：core/context/providers/FolderContextProvider.ts
package providers

import (
	"context"

	"github.com/linanwanttodo/TNT/internal/core"
	ctxpkg "github.com/linanwanttodo/TNT/internal/core/context"
	"github.com/linanwanttodo/TNT/internal/core/context/retrieval"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// FolderContextProvider 提供目录级检索。
type FolderContextProvider struct {
	*ctxpkg.BaseContextProvider
}

var folderDescription = core.ContextProviderDescription{
	Title:             "folder",
	DisplayTitle:      "Folder",
	Description:       "Type to search",
	Type:              core.ContextProviderTypeSubmenu,
	DependsOnIndexing: []core.ContextIndexingType{"embeddings", "fullTextSearch", "chunk"},
}

// NewFolderContextProvider 创建 folder 提供者。
func NewFolderContextProvider(options map[string]any) *FolderContextProvider {
	return &FolderContextProvider{
		BaseContextProvider: ctxpkg.NewBaseContextProvider(options, folderDescription),
	}
}

// GetContextItems 用检索管线回答与目录相关的问题。
func (p *FolderContextProvider) GetContextItems(ctx context.Context, query string, extras core.ContextProviderExtras) ([]core.ContextItem, error) {
	return retrieval.RetrieveContextItemsFromEmbeddings(ctx, extras, p.Options, &query)
}

// LoadSubmenuItems 列出工作区目录。
func (p *FolderContextProvider) LoadSubmenuItems(ctx context.Context, args core.LoadSubmenuItemsArgs) ([]core.ContextSubmenuItem, error) {
	workspaceDirs, err := args.IDE.GetWorkspaceDirs(ctx)
	if err != nil {
		return nil, err
	}
	folders, err := walkDirs(ctx, args.IDE, &walkOptions{include: "dirs", source: "load submenu items - folder"}, workspaceDirs)
	if err != nil {
		return nil, err
	}
	withUniquePaths := util.GetShortestUniqueRelativeURIPaths(folders, workspaceDirs)
	items := make([]core.ContextSubmenuItem, 0, len(withUniquePaths))
	for _, folder := range withUniquePaths {
		items = append(items, core.ContextSubmenuItem{
			ID:          folder.URI,
			Title:       util.GetURIPathBasename(folder.URI),
			Description: folder.UniquePath,
		})
	}
	return items, nil
}
