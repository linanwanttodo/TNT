// 文件上下文提供者：按文件 URI 读取内容，并在子菜单中列出工作区文件。
//
// 来源：core/context/providers/FileContextProvider.ts
package providers

import (
	"context"
	"fmt"

	"github.com/linanwanttodo/TNT/internal/core"
	ctxpkg "github.com/linanwanttodo/TNT/internal/core/context"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

const maxFileSubmenuItems = 10_000

// FileContextProvider 提供单个文件内容。
type FileContextProvider struct {
	*ctxpkg.BaseContextProvider
}

var fileDescription = core.ContextProviderDescription{
	Title:        "file",
	DisplayTitle: "Files",
	Description:  "Type to search",
	Type:         core.ContextProviderTypeSubmenu,
}

// NewFileContextProvider 创建 file 提供者。
func NewFileContextProvider(options map[string]any) *FileContextProvider {
	return &FileContextProvider{
		BaseContextProvider: ctxpkg.NewBaseContextProvider(options, fileDescription),
	}
}

// GetContextItems 把 query 当文件路径读取；敏感路径在读取前拒绝。
func (p *FileContextProvider) GetContextItems(ctx context.Context, query string, extras core.ContextProviderExtras) ([]core.ContextItem, error) {
	fileURI := providerTrimSpace(query)
	workspaceDirs, err := extras.IDE.GetWorkspaceDirs(ctx)
	if err != nil {
		return nil, err
	}
	description := util.GetURIDescription(fileURI, workspaceDirs)
	if redacted := p.RedactSecurityConcern(fileURI, description.Last2Parts, description.BaseName); redacted != nil {
		return []core.ContextItem{*redacted}, nil
	}
	content, err := extras.IDE.ReadFile(ctx, fileURI)
	if err != nil {
		return nil, err
	}
	return []core.ContextItem{{
		Name:        description.BaseName,
		Description: description.Last2Parts,
		Content:     fmt.Sprintf("```%s\n%s\n```", description.RelativePathOrBasename, content),
		URI:         &core.ContextItemUri{Type: "file", Value: fileURI},
	}}, nil
}

// LoadSubmenuItems 列出工作区文件（最多取最后 maxFileSubmenuItems 个）。
func (p *FileContextProvider) LoadSubmenuItems(ctx context.Context, args core.LoadSubmenuItemsArgs) ([]core.ContextSubmenuItem, error) {
	workspaceDirs, err := args.IDE.GetWorkspaceDirs(ctx)
	if err != nil {
		return nil, err
	}
	files, err := walkDirs(ctx, args.IDE, &walkOptions{source: "load submenu items - file"}, workspaceDirs)
	if err != nil {
		return nil, err
	}
	if len(files) > maxFileSubmenuItems {
		files = files[len(files)-maxFileSubmenuItems:]
	}
	withUniquePaths := util.GetShortestUniqueRelativeURIPaths(files, workspaceDirs)
	items := make([]core.ContextSubmenuItem, 0, len(withUniquePaths))
	for _, file := range withUniquePaths {
		items = append(items, core.ContextSubmenuItem{
			ID:          file.URI,
			Title:       util.GetURIPathBasename(file.URI),
			Description: file.UniquePath,
		})
	}
	return items, nil
}
