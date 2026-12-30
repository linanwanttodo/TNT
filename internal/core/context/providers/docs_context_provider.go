// Docs 上下文提供者：从已索引文档中检索片段（可按重排截断）并列出配置里的文档站点。
//
// 来源：core/context/providers/DocsContextProvider.ts
package providers

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	ctxpkg "github.com/linanwanttodo/TNT/internal/core/context"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

const (
	docsDefaultNRetrieve = 30
	docsDefaultNFinal    = 15
)

// DocsMetadata 是已索引文档站点的元数据（对应 docsService.listMetadata() 条目）。
type DocsMetadata struct {
	StartURL string
	Title    string
	Favicon  string
}

// DocsServiceLike 是文档索引服务的最小接口（core/indexing/docs/DocsService.ts，batch 12）。
type DocsServiceLike interface {
	SetGithubToken(token string)
	WaitInitialized(ctx context.Context) error
	RetrieveChunksFromQuery(ctx context.Context, fullInput, query string, nRetrieve int) ([]core.Chunk, error)
	GetFavicon(ctx context.Context, query string) (string, error)
	ListMetadata(ctx context.Context) ([]DocsMetadata, error)
}

// DocsServiceGetSingleton 获取文档服务单例；未落盘模块返回 nil。
//
// shortcut: core/indexing/docs/DocsService（batch 12）未落盘，用注入点代替；
// 落盘后在 init 时赋值为对应的 GetSingleton。
var DocsServiceGetSingleton = func() DocsServiceLike { return nil }

// DocsContextProvider 提供文档检索结果。
type DocsContextProvider struct {
	*ctxpkg.BaseContextProvider
}

var docsDescription = core.ContextProviderDescription{
	Title:          "docs",
	DisplayTitle:   "Docs",
	Description:    "Type to search docs",
	Type:           core.ContextProviderTypeSubmenu,
	RenderInlineAs: "",
}

// NewDocsContextProvider 创建 docs 提供者。
func NewDocsContextProvider(options map[string]any) *DocsContextProvider {
	provider := &DocsContextProvider{
		BaseContextProvider: ctxpkg.NewBaseContextProvider(options, docsDescription),
	}
	if docsService := DocsServiceGetSingleton(); docsService != nil {
		docsService.SetGithubToken(providerStringOption(options, "githubToken", ""))
	}
	return provider
}

func (p *DocsContextProvider) rerankChunks(
	ctx context.Context,
	chunks []core.Chunk,
	reranker core.ILLM,
	fullInput string,
	ide core.IDE,
) []core.Chunk {
	chunksCopy := append([]core.Chunk{}, chunks...)
	if reranker != nil {
		scores, err := reranker.Rerank(ctx, fullInput, chunksCopy)
		if err != nil {
			if ide != nil {
				_, _ = ide.ShowToast(ctx, "warning", fmt.Sprintf("Failed to rerank retrieval results\n%v", err))
			}
		} else if scores != nil {
			// 用索引表按分数降序重排（避免 JS 里 indexOf 的 O(n²) 查找）。
			indexes := make([]int, len(chunksCopy))
			for i := range indexes {
				indexes[i] = i
			}
			sort.SliceStable(indexes, func(i, j int) bool {
				return scores[indexes[i]] > scores[indexes[j]]
			})
			sorted := make([]core.Chunk, 0, len(indexes))
			for _, index := range indexes {
				sorted = append(sorted, chunksCopy[index])
			}
			chunksCopy = sorted
		}
	}
	nFinal := int(providerNumberOption(p.Options, "nFinal", docsDefaultNFinal))
	if nFinal < 0 {
		nFinal = 0
	}
	if len(chunksCopy) > nFinal {
		chunksCopy = chunksCopy[:nFinal]
	}
	return chunksCopy
}

func docsChunkName(chunk core.Chunk) string {
	if strings.Contains(chunk.Filepath, "/tree/main") {
		parts := strings.Split(chunk.Filepath, "/")
		if len(parts) > 1 {
			parts = parts[1:]
		}
		joined := strings.Join(parts, "/")
		segments := strings.Split(joined, "/tree/main/")
		if len(segments) > 1 {
			return strings.Join(segments[1:], "/")
		}
		return ""
	}
	if title, ok := chunk.OtherMetadata["title"].(string); ok && title != "" {
		return title
	}
	return chunk.Filepath
}

// GetContextItems 检索文档片段并按需重排，最后附加指令条目。
func (p *DocsContextProvider) GetContextItems(ctx context.Context, query string, extras core.ContextProviderExtras) ([]core.ContextItem, error) {
	nRetrieve := int(providerNumberOption(p.Options, "nRetrieve", docsDefaultNRetrieve))
	useReranking := providerBoolOption(p.Options, "useReranking", true)

	docsService := DocsServiceGetSingleton()
	if docsService == nil {
		util.Logger.Error(errors.New("DocsService has not been initialized"))
		return []core.ContextItem{}, nil
	}
	if err := docsService.WaitInitialized(ctx); err != nil {
		return nil, err
	}

	chunks, err := docsService.RetrieveChunksFromQuery(ctx, extras.FullInput, query, nRetrieve)
	if err != nil {
		return nil, err
	}
	if len(chunks) == 0 {
		return []core.ContextItem{}, nil
	}

	favicon, err := docsService.GetFavicon(ctx, query)
	if err != nil {
		return nil, err
	}

	if useReranking && extras.Reranker != nil {
		chunks = p.rerankChunks(ctx, chunks, extras.Reranker, extras.FullInput, extras.IDE)
	}

	items := make([]core.ContextItem, 0, len(chunks)+1)
	for _, chunk := range chunks {
		items = append(items, core.ContextItem{
			Icon:        favicon,
			Name:        docsChunkName(chunk),
			Description: chunk.Filepath,
			Content:     chunk.Content,
			URI:         &core.ContextItemUri{Type: "url", Value: chunk.Filepath},
		})
	}
	// TS 里对 chunks 先 map 再 reverse，因此这里逆序追加。
	for i, j := 0, len(items)-1; i < j; i, j = i+1, j-1 {
		items[i], items[j] = items[j], items[i]
	}
	instruction := InstructionsBaseItem
	instruction.Content = "Use the above documentation to answer the following question. You should not reference " +
		"anything outside of what is shown, unless it is a commonly known concept. Reference URLs " +
		"whenever possible using markdown formatting. If there isn't enough information to answer " +
		"the question, suggest where the user might look to learn more."
	items = append(items, instruction)
	return items, nil
}

// LoadSubmenuItems 列出配置中声明过的已索引文档站点，按标题排序。
func (p *DocsContextProvider) LoadSubmenuItems(ctx context.Context, args core.LoadSubmenuItemsArgs) ([]core.ContextSubmenuItem, error) {
	configDocsSet := map[string]struct{}{}
	for _, doc := range args.Config.Docs {
		configDocsSet[doc.StartURL] = struct{}{}
	}
	docsService := DocsServiceGetSingleton()
	if docsService == nil {
		util.Logger.Error(errors.New("DocsService has not been initialized"))
		return []core.ContextSubmenuItem{}, nil
	}
	if err := docsService.WaitInitialized(ctx); err != nil {
		return nil, err
	}
	docs, err := docsService.ListMetadata(ctx)
	if err != nil {
		return nil, err
	}
	submenuItems := make([]core.ContextSubmenuItem, 0, len(docs))
	for _, metadata := range docs {
		if _, ok := configDocsSet[metadata.StartURL]; !ok {
			continue
		}
		parsed, err := url.Parse(metadata.StartURL)
		if err != nil {
			return nil, err
		}
		submenuItems = append(submenuItems, core.ContextSubmenuItem{
			Title:       metadata.Title,
			ID:          metadata.StartURL,
			Description: parsed.Hostname(),
			Icon:        metadata.Favicon,
		})
	}
	sort.SliceStable(submenuItems, func(i, j int) bool {
		return submenuItems[i].Title < submenuItems[j].Title
	})
	return submenuItems, nil
}
