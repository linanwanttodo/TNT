// 目录列举实现：解析目标目录、遍历条目并限制输出行数。
// 来源：core/tools/implementations/lsTool.ts
package implementations

import (
	"context"
	"fmt"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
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
// shortcut: core/indexing/walkDir.ts（batch 12）尚未落盘，先本地最小遍历（不解析 .gitignore 等）；落盘后改为调用 indexing.WalkDir。
var lsWalkDirFn = walkDirForLs

func lsEntryIsDir(value any) bool {
	switch typed := value.(type) {
	case core.FileType:
		return typed == core.FileTypeDirectory
	case int:
		return typed == int(core.FileTypeDirectory)
	case int64:
		return int(typed) == int(core.FileTypeDirectory)
	case float64:
		return int(typed) == int(core.FileTypeDirectory)
	default:
		return false
	}
}

func walkDirForLs(ctx context.Context, ide core.IDE, dirURI string, recursive bool) ([]string, error) {
	var out []string
	var visit func(currentURI, relPrefix string) error
	visit = func(currentURI, relPrefix string) error {
		entries, err := ide.ListDir(ctx, currentURI)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if len(entry) < 2 {
				continue
			}
			name, ok := entry[0].(string)
			if !ok {
				continue
			}
			rel := name
			if relPrefix != "" {
				rel = relPrefix + "/" + name
			}
			out = append(out, rel)
			if lsEntryIsDir(entry[1]) && recursive {
				if err := visit(util.JoinPathsToURI(currentURI, name), rel); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if err := visit(dirURI, ""); err != nil {
		return nil, err
	}
	return out, nil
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
