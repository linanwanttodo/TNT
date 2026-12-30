// 文件用途：CodebaseSearch 工具：在工作区代码索引上做全文检索（子串匹配、按块返回）。
//
// 来源：core/tools/codebaseSearch.ts
package tools

import (
	"context"
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/graph"
	"github.com/linanwanttodo/TNT/internal/core/retrieval"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

const (
	codebaseSearchDefaultCount = 8
	codebaseSearchMaxCharsHit  = 1500
	codebaseSearchMaxTotal     = 12000
)

// CodebaseSearchTool 是 CodebaseSearch 工具定义。
var CodebaseSearchTool = &Tool{
	Name:        "CodebaseSearch",
	DisplayName: "Codebase Search",
	Description: "Full-text search over the workspace's code index. Matches on substrings, so it finds code by partial names and comments where exact patterns are unknown; results are chunked with file paths and line ranges. The index is built on first use. Use Search for exact patterns and regular expressions instead.",
	Parameters: ToolParametersSchema{
		Type:     "object",
		Required: []string{"query"},
		Properties: map[string]ParameterSchema{
			"query": {
				Type:        "string",
				Description: "Text to look for across the workspace, such as a symbol fragment or a phrase from a comment",
			},
			"n": {
				Type:        "number",
				Description: "Maximum number of chunks to return (default 8)",
			},
		},
	},
	Readonly:      true,
	IsBuiltIn:     true,
	Interruptible: ToolInterruptibilitySignal,
	Preprocess: func(args map[string]any) (PreprocessToolCallResult, error) {
		query := strings.TrimSpace(fmt.Sprint(valueOrEmpty(args["query"])))
		if query == "" {
			return PreprocessToolCallResult{}, util.NewTntError(util.TntErrorReasonUnspecified, "query is required")
		}
		shown := query
		if runes := []rune(query); len(runes) > 50 {
			shown = string(runes[:50]) + "..."
		}
		return PreprocessToolCallResult{
			Args:    args,
			Preview: []ToolCallPreview{{Type: "text", Content: fmt.Sprintf(`Will search the codebase for: "%s"`, shown)}},
		}, nil
	},
	Run: func(args map[string]any, runCtx *ToolRunContext) (ToolRunResult, error) {
		if runCtx != nil {
			if err := ThrowIfAborted(runCtx.Signal); err != nil {
				return nil, err
			}
		}
		query := strings.TrimSpace(fmt.Sprint(valueOrEmpty(args["query"])))
		if query == "" {
			return nil, util.NewTntError(util.TntErrorReasonUnspecified, "query is required")
		}
		n := codebaseSearchDefaultCount
		if requested, ok := asFloat(args["n"]); ok && !math.IsNaN(requested) && !math.IsInf(requested, 0) && requested > 0 {
			n = int(math.Floor(requested))
		}
		ctx := context.Background()
		if runCtx != nil && runCtx.Signal != nil {
			ctx = runCtx.Signal
		}
		service := retrieval.GetRetrievalService(ctx, workspaceRoot())
		service.EnsureIndexed(ctx)
		result := service.SearchWithMeta(ctx, query, n)
		hits := result.Hits
		degradedNote := ""
		if result.FTSOnly {
			degradedNote = fmt.Sprintf("\n[semantic search unavailable: %s; results are full-text only]", result.DegradedReason)
		}
		if len(hits) == 0 {
			return fmt.Sprintf(`No matches for "%s".`, query) + degradedNote, nil
		}
		parallel := 1
		var contextWindow *int
		if runCtx != nil {
			if runCtx.ParallelToolCallCount > 0 {
				parallel = runCtx.ParallelToolCallCount
			}
			contextWindow = runCtx.ContextWindow
		}
		limit := int(math.Floor(float64(util.ScaledOutputChars(codebaseSearchMaxTotal, contextWindow)) / float64(parallel)))
		if limit < 1000 {
			limit = 1000
		}
		sections := make([]string, 0, len(hits))
		used := 0
		for _, hit := range hits {
			filepath := util.LocalPathOrUriToPath(hit.Filepath)
			content := hit.Content
			if len([]rune(content)) > codebaseSearchMaxCharsHit {
				content = string([]rune(content)[:codebaseSearchMaxCharsHit]) + "\n[chunk truncated]"
			}
			section := fmt.Sprintf("%s:%d:%d\n%s", filepath, hit.StartLine, hit.EndLine, content)
			if used+len([]rune(section)) > limit {
				sections = append(sections, "[more matches omitted]")
				break
			}
			sections = append(sections, section)
			used += len([]rune(section))
		}
		header := fmt.Sprintf("%d matches, best first:", len(hits))
		if len(hits) == 1 {
			header = "1 match:"
		}
		output := header + degradedNote + "\n\n" + strings.Join(sections, "\n\n")
		// 只追加图里 1 跳相关文件，不改原有命中顺序。
		if related := relatedFilesSection(ctx, workspaceRoot(), hits); related != "" {
			output += related
		}
		return output, nil
	},
}

func valueOrEmpty(value any) any {
	if value == nil {
		return ""
	}
	if text, ok := value.(string); ok {
		return text
	}
	return fmt.Sprint(value)
}

func asFloat(value any) (float64, bool) {
	switch v := value.(type) {
	case float64:
		return v, true
	case float32:
		return float64(v), true
	case int:
		return float64(v), true
	case int64:
		return float64(v), true
	}
	return 0, false
}

// codeGraphCache 缓存工作区代码图，避免每次检索都重建。
// shortcut: 15 秒 TTL，改文件后最多滞后一个窗口；需要实时关系时用 `tnt graph --json`。
type codeGraphCacheEntry struct {
	graph *graph.Graph
	at    time.Time
}

var (
	codeGraphMu    sync.Mutex
	codeGraphCache = map[string]codeGraphCacheEntry{}
)

const codeGraphCacheTTL = 15 * time.Second

func loadCodeGraph(ctx context.Context, root string) *graph.Graph {
	if root == "" {
		return nil
	}
	codeGraphMu.Lock()
	defer codeGraphMu.Unlock()
	if entry, ok := codeGraphCache[root]; ok && time.Since(entry.at) < codeGraphCacheTTL {
		return entry.graph
	}
	buildCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	g, err := graph.Build(buildCtx, root, graph.Options{MaxFiles: 3000})
	if g == nil {
		util.SessionLog.Debug("CodebaseSearch graph build failed", map[string]any{"error": fmt.Sprint(err)})
		return nil
	}
	codeGraphCache[root] = codeGraphCacheEntry{graph: g, at: time.Now()}
	return g
}

// relatedFilesSection 按导入/测试/共改边补 1 跳相关文件，最多 10 条。
func relatedFilesSection(ctx context.Context, root string, hits []retrieval.RetrievalHit) string {
	if root == "" || len(hits) == 0 {
		return ""
	}
	g := loadCodeGraph(ctx, root)
	if g == nil {
		return ""
	}
	seen := map[string]bool{}
	toRel := func(raw string) string {
		file := util.LocalPathOrUriToPath(raw)
		rel, err := filepath.Rel(root, file)
		if err != nil {
			return ""
		}
		return filepath.ToSlash(rel)
	}
	for _, hit := range hits {
		if rel := toRel(hit.Filepath); rel != "" {
			seen[rel] = true
		}
	}
	related := []string{}
	for _, hit := range hits {
		if len(related) >= 10 {
			break
		}
		rel := toRel(hit.Filepath)
		if rel == "" {
			continue
		}
		for _, r := range g.RelatedFiles(rel, 1) {
			if seen[r.Path] || len(related) >= 10 {
				continue
			}
			seen[r.Path] = true
			related = append(related, fmt.Sprintf("- %s (%s)", r.Path, r.Via))
			// 已存在的命中文件不重复列出，但仍标记避免多次遍历。
		}
	}
	if len(related) == 0 {
		return ""
	}
	return "\n\nRelated files (code graph, 1 hop):\n" + strings.Join(related, "\n")
}
