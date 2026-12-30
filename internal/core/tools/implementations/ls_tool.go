// 目录列举实现：解析目标目录、遍历条目并限制输出行数。
// 来源：core/tools/implementations/lsTool.ts
package implementations

import (
	"context"
	"fmt"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/indexing"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// ResolveLsToolDirPath 对应 TS 的 resolveLsToolDirPath（nil/空串与 "." 都归一为 "."）。
func ResolveLsToolDirPath(dirPath string) string {
	if dirPath == "" || dirPath == "." {
		return "."
	}
	return strings.ReplaceAll(dirPath, `\`, "/")
}

const maxLsToolLines = 200

// lsWalkDirFn 允许测试替换目录遍历（对应 TS 测试 mock walkDir）。
var lsWalkDirFn = walkDirForLs

// walkDirForLs 用 indexing.WalkDir 遍历目录：空 ignore 覆盖默认忽略，连 dist/、build/ 也列出。
func walkDirForLs(ctx context.Context, ide core.IDE, dirURI string, recursive bool) ([]string, error) {
	recursiveValue := recursive
	return indexing.WalkDir(ctx, dirURI, ide, &indexing.WalkerOptions{
		ReturnRelativeUrisPaths: true,
		Include:                 "both",
		Recursive:               &recursiveValue,
		OverrideDefaultIgnores:  indexing.NewIgnore(),
	})
}

// LSToolImpl 对应 TS 的 lsToolImpl。
func LSToolImpl(ctx context.Context, args map[string]any, extras core.ToolExtras) ([]core.ContextItem, error) {
	rawDirPath, _ := args["dirPath"].(string)
	dirPath := ResolveLsToolDirPath(rawDirPath)
	resolvedPath, err := util.ResolveInputPath(ctx, extras.IDE, dirPath)
	if err != nil {
		return nil, err
	}
	if resolvedPath == nil {
		displayDirPath := rawDirPath
		if value, ok := args["dirPath"]; ok && rawDirPath == "" {
			displayDirPath = fmt.Sprint(value)
		}
		return nil, util.NewTntError(
			util.TntErrorReasonDirectoryNotFound,
			implFormatToolError(
				fmt.Sprintf("Directory %s not found or is not accessible.", displayDirPath),
				"there is no directory to list at that path",
				"check the path with Glob, or omit dirPath to list the workspace root",
			),
		)
	}

	recursive, _ := args["recursive"].(bool)
	entries, err := lsWalkDirFn(ctx, extras.IDE, resolvedPath.URI, recursive)
	if err != nil {
		return nil, err
	}

	lines := entries
	if len(lines) > maxLsToolLines {
		lines = lines[:maxLsToolLines]
	}
	content := strings.Join(lines, "\n")
	if len(lines) == 0 {
		content = fmt.Sprintf("No files/folders found in %s", resolvedPath.DisplayPath)
	}

	contextItems := []core.ContextItem{{
		Name:        "File/folder list",
		Description: "Files/folders in " + resolvedPath.DisplayPath,
		Content:     content,
	}}

	if len(entries) > maxLsToolLines {
		warningContent := fmt.Sprintf("%d ls entries were truncated", len(entries)-maxLsToolLines)
		if recursive {
			warningContent += ". Try using a non-recursive search"
		}
		contextItems = append(contextItems, core.ContextItem{
			Name:        "Truncation warning",
			Description: "",
			Content:     warningContent,
		})
	}

	return contextItems, nil
}
