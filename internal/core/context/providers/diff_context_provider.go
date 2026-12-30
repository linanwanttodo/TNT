// Git Diff 上下文提供者：把当前工作区 diff 作为上下文条目。
//
// 来源：core/context/providers/DiffContextProvider.ts
package providers

import (
	"context"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	ctxpkg "github.com/linanwanttodo/TNT/internal/core/context"
)

// DiffContextProvider 提供当前 git diff。
type DiffContextProvider struct {
	*ctxpkg.BaseContextProvider
}

var diffDescription = core.ContextProviderDescription{
	Title:        "diff",
	DisplayTitle: "Git Diff",
	Description:  "Reference the current git diff",
	Type:         core.ContextProviderTypeNormal,
}

// NewDiffContextProvider 创建 diff 提供者。
func NewDiffContextProvider(options map[string]any) *DiffContextProvider {
	return &DiffContextProvider{
		BaseContextProvider: ctxpkg.NewBaseContextProvider(options, diffDescription),
	}
}

// GetContextItems 读取当前 diff（includeUnstaged 默认 true）。
func (p *DiffContextProvider) GetContextItems(ctx context.Context, query string, extras core.ContextProviderExtras) ([]core.ContextItem, error) {
	includeUnstaged := true
	if value, ok := p.Options["includeUnstaged"].(bool); ok {
		includeUnstaged = value
	}
	diffs, err := extras.IDE.GetDiff(ctx, includeUnstaged)
	if err != nil {
		return nil, err
	}
	content := "Git shows no current changes."
	if len(diffs) > 0 {
		content = "```git diff\n" + strings.Join(diffs, "\n") + "\n```"
	}
	return []core.ContextItem{{
		Description: "The current git diff",
		Content:     content,
		Name:        "Git Diff",
	}}, nil
}
