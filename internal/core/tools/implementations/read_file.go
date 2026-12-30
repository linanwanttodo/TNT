// 读取文件实现：解析路径、做安全检查与上下文体积检查后返回文件内容。
// 来源：core/tools/implementations/readFile.ts
package implementations

import (
	"context"
	"fmt"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// ReadFileImpl 对应 TS 的 readFileImpl。
func ReadFileImpl(ctx context.Context, args map[string]any, extras core.ToolExtras) ([]core.ContextItem, error) {
	filepath, err := implGetStringArg(args, "filepath", false)
	if err != nil {
		return nil, err
	}

	// 先解析路径，拿到真实路径用于安全检查。
	resolvedPath, err := util.ResolveInputPath(ctx, extras.IDE, filepath)
	if err != nil {
		return nil, err
	}
	if resolvedPath == nil {
		return nil, util.NewTntError(
			util.TntErrorReasonFileNotFound,
			implFormatToolError(
				fmt.Sprintf(`File "%s" does not exist or is not accessible.`, filepath),
				"there is nothing to read at that path",
				"find the file with Glob or List and pass the path it returns",
			),
		)
	}

	if err := throwIfFileIsSecurityConcern(resolvedPath.DisplayPath); err != nil {
		return nil, err
	}

	content, err := extras.IDE.ReadFile(ctx, resolvedPath.URI)
	if err != nil {
		return nil, err
	}

	if err := ThrowIfFileExceedsHalfOfContext(ctx, resolvedPath.DisplayPath, content, extras.Config.SelectedModelByRole["chat"]); err != nil {
		return nil, err
	}

	return []core.ContextItem{{
		Name:        util.GetURIPathBasename(resolvedPath.URI),
		Description: resolvedPath.DisplayPath,
		Content:     content,
		URI: &core.ContextItemUri{
			Type:  "file",
			Value: resolvedPath.URI,
		},
	}}, nil
}
