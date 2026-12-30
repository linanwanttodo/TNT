// 查看当前 git diff，超过行数上限时截断并附截断警告。
// 来源：core/tools/implementations/viewDiff.ts
package implementations

import (
	"context"
	"fmt"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
)

// DefaultGitDiffLineLimit 是 diff 输出保留的最大行数。
const DefaultGitDiffLineLimit = 5000

// getDiffsFromCache 读取当前 git diff。
// shortcut: core/diff/gitDiffCache.ts（batch 12）未落盘，先直接调用 IDE.GetDiff；
// 落盘后改为调用 diff.GetDiffsFromCache（带 60 秒缓存）。
var getDiffsFromCache = func(ctx context.Context, ide core.IDE) ([]string, error) {
	return ide.GetDiff(ctx, true)
}

// ViewDiffImpl 是 view_diff 工具的实现。
func ViewDiffImpl(ctx context.Context, _ map[string]any, extras core.ToolExtras) ([]core.ContextItem, error) {
	diffs, err := getDiffsFromCache(ctx, extras.IDE)
	if err != nil {
		return nil, err
	}

	combinedDiff := strings.Join(diffs, "\n")
	if strings.TrimSpace(combinedDiff) == "" {
		return []core.ContextItem{{
			Name:        "Diff",
			Description: "current Git diff",
			Content:     "The current diff is empty",
		}}, nil
	}

	diffLines := strings.Split(combinedDiff, "\n")
	truncated := false
	processedDiff := combinedDiff
	if len(diffLines) > DefaultGitDiffLineLimit {
		truncated = true
		processedDiff = strings.Join(diffLines[:DefaultGitDiffLineLimit], "\n")
	}

	contextItems := []core.ContextItem{{
		Name:        "Diff",
		Description: "The current git diff",
		Content:     processedDiff,
	}}
	if truncated {
		contextItems = append(contextItems, core.ContextItem{
			Name:        "Truncation warning",
			Description: "",
			Content: fmt.Sprintf("The git diff was truncated because it exceeded %d lines. Consider viewing specific files or focusing on smaller changes.",
				DefaultGitDiffLineLimit),
		})
	}
	return contextItems, nil
}
