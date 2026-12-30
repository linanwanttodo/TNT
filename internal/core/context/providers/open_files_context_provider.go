// 打开文件上下文提供者：引用 IDE 当前打开（或固定）的文件内容。
//
// 来源：core/context/providers/OpenFilesContextProvider.ts
package providers

import (
	"context"
	"fmt"

	"github.com/linanwanttodo/TNT/internal/core"
	ctxpkg "github.com/linanwanttodo/TNT/internal/core/context"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// OpenFilesContextProvider 提供打开文件内容。
type OpenFilesContextProvider struct {
	*ctxpkg.BaseContextProvider
}

var openFilesDescription = core.ContextProviderDescription{
	Title:          "open",
	DisplayTitle:   "Open Files",
	Description:    "Reference the current open files",
	Type:           core.ContextProviderTypeNormal,
	RenderInlineAs: "",
}

// NewOpenFilesContextProvider 创建 open 提供者。
func NewOpenFilesContextProvider(options map[string]any) *OpenFilesContextProvider {
	return &OpenFilesContextProvider{
		BaseContextProvider: ctxpkg.NewBaseContextProvider(options, openFilesDescription),
	}
}

// GetContextItems 读取所有打开（或固定）文件；命中敏感路径时拒绝并脱敏。
func (p *OpenFilesContextProvider) GetContextItems(ctx context.Context, query string, extras core.ContextProviderExtras) ([]core.ContextItem, error) {
	var openFiles []string
	var err error
	if onlyPinned, _ := p.Options["onlyPinned"].(bool); onlyPinned {
		openFiles, err = extras.IDE.GetPinnedFiles(ctx)
	} else {
		openFiles, err = extras.IDE.GetOpenFiles(ctx)
	}
	if err != nil {
		return nil, err
	}
	workspaceDirs, err := extras.IDE.GetWorkspaceDirs(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]core.ContextItem, 0, len(openFiles))
	for _, filepath := range openFiles {
		description := util.GetURIDescription(filepath, workspaceDirs)
		if redacted := p.RedactSecurityConcern(filepath, description.Last2Parts, description.BaseName); redacted != nil {
			items = append(items, *redacted)
			continue
		}
		content, err := extras.IDE.ReadFile(ctx, filepath)
		if err != nil {
			return nil, err
		}
		items = append(items, core.ContextItem{
			Description: description.Last2Parts,
			Content:     fmt.Sprintf("```%s\n%s\n```", description.RelativePathOrBasename, content),
			Name:        description.BaseName,
			URI:         &core.ContextItemUri{Type: "file", Value: filepath},
		})
	}
	return items, nil
}
