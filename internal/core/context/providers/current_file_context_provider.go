// 当前文件上下文提供者：引用当前打开文件的内容。
//
// 来源：core/context/providers/CurrentFileContextProvider.ts
package providers

import (
	"context"

	"github.com/linanwanttodo/TNT/internal/core"
	ctxpkg "github.com/linanwanttodo/TNT/internal/core/context"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// CurrentFileContextProvider 提供当前打开文件。
type CurrentFileContextProvider struct {
	*ctxpkg.BaseContextProvider
}

var currentFileDescription = core.ContextProviderDescription{
	Title:        "currentFile",
	DisplayTitle: "Current File",
	Description:  "Reference the currently open file",
	Type:         core.ContextProviderTypeNormal,
}

// NewCurrentFileContextProvider 创建当前文件提供者。
func NewCurrentFileContextProvider(options map[string]any) *CurrentFileContextProvider {
	return &CurrentFileContextProvider{
		BaseContextProvider: ctxpkg.NewBaseContextProvider(options, currentFileDescription),
	}
}

// GetContextItems 返回当前打开文件作为上下文条目。
func (p *CurrentFileContextProvider) GetContextItems(ctx context.Context, query string, extras core.ContextProviderExtras) ([]core.ContextItem, error) {
	currentFile, err := extras.IDE.GetCurrentFile(ctx)
	if err != nil {
		return nil, err
	}
	if currentFile == nil {
		return []core.ContextItem{}, nil
	}
	workspaceDirs, err := extras.IDE.GetWorkspaceDirs(ctx)
	if err != nil {
		return nil, err
	}
	description := util.GetURIDescription(currentFile.Path, workspaceDirs)

	prefix := "This is the currently open file:"
	name := description.BaseName
	// 前端默认上下文（alt+enter）用略微不同的文案。
	if query == "non-mention-usage" {
		prefix = "The following file is currently open. Don't reference it if it's not relevant to the user's message:"
		name = "Active file: " + description.BaseName
	}
	return []core.ContextItem{{
		Description: description.Last2Parts,
		Content:     prefix + "\n\n```" + description.RelativePathOrBasename + "\n" + currentFile.Contents + "\n```",
		Name:        name,
		URI:         &core.ContextItemUri{Type: "file", Value: currentFile.Path},
	}}, nil
}
