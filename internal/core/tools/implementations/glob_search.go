// Glob 文件搜索实现：调用 IDE 的 glob 搜索并附带截断警告。
// 来源：core/tools/implementations/globSearch.ts
package implementations

import (
	"context"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
)

const maxAgentGlobResults = 100

// FileGlobSearchImpl 对应 TS 的 fileGlobSearchImpl。
func FileGlobSearchImpl(ctx context.Context, args map[string]any, extras core.ToolExtras) ([]core.ContextItem, error) {
	pattern, err := implGetStringArg(args, "pattern", false)
	if err != nil {
		return nil, err
	}
	results, err := extras.IDE.GetFileResults(ctx, pattern, maxAgentGlobResults)
	if err != nil {
		return nil, err
	}

	if len(results) == 0 {
		return []core.ContextItem{{
			Name:        "File results",
			Description: "glob search",
			Content:     "The glob search returned no results.",
		}}, nil
	}

	contextItems := []core.ContextItem{{
		Name:        "File results",
		Description: "glob search",
		Content:     strings.Join(results, "\n"),
	}}

	if len(results) == maxAgentGlobResults {
		contextItems = append(contextItems, core.ContextItem{
			Name:        "Truncation warning",
			Description: "",
			Content:     "Warning: the results above were truncated to the first " + implItoa(maxAgentGlobResults) + " files. If the results are not satisfactory, refine your search pattern",
		})
	}

	return contextItems, nil
}
