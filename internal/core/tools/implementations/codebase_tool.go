// Codebase 语义搜索实现：调用嵌入检索管线并把结果作为上下文条目返回。
// 来源：core/tools/implementations/codebaseTool.ts
package implementations

import (
	"context"
	"fmt"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/context/providers"
)

// CodebaseToolImpl 对应 TS 的 codebaseToolImpl。
func CodebaseToolImpl(ctx context.Context, args map[string]any, extras core.ToolExtras) ([]core.ContextItem, error) {
	query, err := implGetStringArg(args, "query", false)
	if err != nil {
		return nil, err
	}

	contextExtras := core.ContextProviderExtras{
		Config:             extras.Config,
		FullInput:          query,
		EmbeddingsProvider: extras.Config.SelectedModelByRole["embed"],
		Reranker:           extras.Config.SelectedModelByRole["rerank"],
		LLM:                extras.LLM,
		IDE:                extras.IDE,
		SelectedCode:       []core.RangeInFile{},
		Fetch:              extras.Fetch,
		// 工具调用中始终视为 agent 模式。
		IsInAgentMode: true,
	}

	results, err := providers.RetrieveContextItemsFromEmbeddings(ctx, contextExtras, nil, nil)
	if err != nil {
		return []core.ContextItem{{
			Name:        "Error",
			Description: "Codebase search error",
			Content:     fmt.Sprintf("Failed to search codebase: %s", err.Error()),
		}}, nil
	}

	if len(results) == 0 {
		return []core.ContextItem{{
			Name:        "No Results",
			Description: "Codebase search",
			Content: fmt.Sprintf(`No relevant code found for query: "%s". This could mean:
- The codebase hasn't been indexed yet
- No code matches the search criteria
- Embeddings provider is not configured

Try re-indexing the codebase or using a more specific query.`, query),
		}}, nil
	}

	return results, nil
}
