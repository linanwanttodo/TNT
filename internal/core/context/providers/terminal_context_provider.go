// 终端上下文提供者：引用最近一次终端命令输出。
//
// 来源：core/context/providers/TerminalContextProvider.ts
package providers

import (
	"context"

	"github.com/linanwanttodo/TNT/internal/core"
	ctxpkg "github.com/linanwanttodo/TNT/internal/core/context"
)

// TerminalContextProvider 提供终端内容。
type TerminalContextProvider struct {
	*ctxpkg.BaseContextProvider
}

var terminalDescription = core.ContextProviderDescription{
	Title:        "terminal",
	DisplayTitle: "Terminal",
	Description:  "Reference the last terminal command",
	Type:         core.ContextProviderTypeNormal,
}

// NewTerminalContextProvider 创建 terminal 提供者。
func NewTerminalContextProvider(options map[string]any) *TerminalContextProvider {
	return &TerminalContextProvider{
		BaseContextProvider: ctxpkg.NewBaseContextProvider(options, terminalDescription),
	}
}

// GetContextItems 读取终端内容作为上下文。
func (p *TerminalContextProvider) GetContextItems(ctx context.Context, query string, extras core.ContextProviderExtras) ([]core.ContextItem, error) {
	content, err := extras.IDE.GetTerminalContents(ctx)
	if err != nil {
		return nil, err
	}
	if content == "" {
		content = "The terminal is empty."
	}
	return []core.ContextItem{{
		Description: "The contents of the terminal",
		Content:     "Current terminal contents:\n\n" + content,
		Name:        "Terminal",
	}}, nil
}
