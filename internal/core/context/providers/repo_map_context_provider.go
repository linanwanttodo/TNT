// 仓库地图上下文提供者：生成指定目录（或整个项目）的仓库地图。
//
// 来源：core/context/providers/RepoMapContextProvider.ts
package providers

import (
	"context"

	"github.com/linanwanttodo/TNT/internal/core"
	ctxpkg "github.com/linanwanttodo/TNT/internal/core/context"
	"github.com/linanwanttodo/TNT/internal/core/context/retrieval"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

const entireProjectItemID = "entire-codebase"

var entireProjectItem = core.ContextSubmenuItem{
	ID:          entireProjectItemID,
	Title:       "Entire codebase",
	Description: "Search the entire codebase",
}

// RepoMapContextProvider 提供仓库地图。
type RepoMapContextProvider struct {
	*ctxpkg.BaseContextProvider
}

var repoMapDescription = core.ContextProviderDescription{
	Title:             "repo-map",
	DisplayTitle:      "Repository Map",
	Description:       "Select a folder",
	Type:              core.ContextProviderTypeSubmenu,
	DependsOnIndexing: []core.ContextIndexingType{"embeddings", "fullTextSearch", "chunk"},
}

// NewRepoMapContextProvider 创建 repo-map 提供者。
func NewRepoMapContextProvider(options map[string]any) *RepoMapContextProvider {
	return &RepoMapContextProvider{
		BaseContextProvider: ctxpkg.NewBaseContextProvider(options, repoMapDescription),
	}
}

// GetContextItems 生成仓库地图；query 为 entire-codebase 时覆盖整个项目。
func (p *RepoMapContextProvider) GetContextItems(ctx context.Context, query string, extras core.ContextProviderExtras) ([]core.ContextItem, error) {
	options := util.RepoMapOptions{OutputRelativeURIPaths: true}
	if query != entireProjectItemID {
		options.DirURIs = []string{query}
	}
	includeSignatures := providerBoolOption(p.Options, "includeSignatures", true)
	if extras.Config.DisableIndexing != nil && *extras.Config.DisableIndexing {
		includeSignatures = false
	}
	options.IncludeSignatures = includeSignatures
	content, err := util.GenerateRepoMap(ctx, retrieval.RepoMapLLMFor(extras.LLM), extras.IDE, options)
	if err != nil {
		return nil, err
	}
	return []core.ContextItem{{
		Name:        "Repository Map",
		Description: "Overview of the repository structure",
		Content:     content,
	}}, nil
}

// LoadSubmenuItems 返回“整个代码库”加各子目录。
func (p *RepoMapContextProvider) LoadSubmenuItems(ctx context.Context, args core.LoadSubmenuItemsArgs) ([]core.ContextSubmenuItem, error) {
	workspaceDirs, err := args.IDE.GetWorkspaceDirs(ctx)
	if err != nil {
		return nil, err
	}
	folders, err := walkDirs(ctx, args.IDE, &walkOptions{include: "dirs", source: "load submenu items - repo map"}, workspaceDirs)
	if err != nil {
		return nil, err
	}
	withUniquePaths := util.GetShortestUniqueRelativeURIPaths(folders, workspaceDirs)
	items := make([]core.ContextSubmenuItem, 0, len(withUniquePaths)+1)
	items = append(items, entireProjectItem)
	for _, folder := range withUniquePaths {
		items = append(items, core.ContextSubmenuItem{
			ID:          folder.URI,
			Title:       util.GetURIPathBasename(folder.URI),
			Description: folder.UniquePath,
		})
	}
	return items, nil
}
