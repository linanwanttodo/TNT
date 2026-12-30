// 文件用途：CodebaseSearch 工具：在工作区代码索引上做全文检索（子串匹配、按块返回）。
//
// 来源：core/tools/codebaseSearch.ts
package tools

import (
	"context"
	"fmt"
	"math"
	"strings"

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
		hits := service.Search(ctx, query, n)
		if len(hits) == 0 {
			return fmt.Sprintf(`No matches for "%s".`, query), nil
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
		return header + "\n\n" + strings.Join(sections, "\n\n"), nil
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
