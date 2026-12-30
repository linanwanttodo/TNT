// Codebase 上下文提供者：通过向量检索自动找到相关文件。
//
// 来源：core/context/providers/CodebaseContextProvider.ts
package providers

import (
	"context"
	"errors"

	"github.com/linanwanttodo/TNT/internal/core"
	ctxpkg "github.com/linanwanttodo/TNT/internal/core/context"
)

// RetrieveContextItemsFromEmbeddings 接入 core/context/retrieval（batch 07 其他子批次）；
// 未落盘时返回不可用错误。
var RetrieveContextItemsFromEmbeddings = func(ctx context.Context, extras core.ContextProviderExtras, options map[string]any, query *string) ([]core.ContextItem, error) {
	return nil, errors.New("codebase retrieval is unavailable until context/retrieval is ported")
}

// CodebaseContextProvider 提供代码库检索结果。
type CodebaseContextProvider struct {
	*ctxpkg.BaseContextProvider
}

var codebaseDescription = core.ContextProviderDescription{
	Title:             "codebase",
	DisplayTitle:      "Codebase",
	Description:       "Automatically find relevant files",
	Type:              core.ContextProviderTypeNormal,
	RenderInlineAs:    "",
	DependsOnIndexing: []core.ContextIndexingType{"embeddings", "fullTextSearch", "chunk"},
}

// NewCodebaseContextProvider 创建 codebase 提供者。
func NewCodebaseContextProvider(options map[string]any) *CodebaseContextProvider {
	return &CodebaseContextProvider{
		BaseContextProvider: ctxpkg.NewBaseContextProvider(options, codebaseDescription),
	}
}

// GetContextItems 从向量检索结果生成上下文条目。
func (p *CodebaseContextProvider) GetContextItems(ctx context.Context, query string, extras core.ContextProviderExtras) ([]core.ContextItem, error) {
	return RetrieveContextItemsFromEmbeddings(ctx, extras, p.Options, nil)
}

// Load 预加载（当前无操作）。
func (p *CodebaseContextProvider) Load(ctx context.Context) error { return nil }
