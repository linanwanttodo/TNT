// 读取当前打开文件实现。
// 来源：core/tools/implementations/readCurrentlyOpenFile.ts
package implementations

import (
	"context"
	"fmt"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// ReadCurrentlyOpenFileImpl 对应 TS 的 readCurrentlyOpenFileImpl。
func ReadCurrentlyOpenFileImpl(ctx context.Context, _ map[string]any, extras core.ToolExtras) ([]core.ContextItem, error) {
	result, err := extras.IDE.GetCurrentFile(ctx)
	if err != nil {
		return nil, err
	}

	if result != nil {
		if err := throwIfFileIsSecurityConcern(result.Path); err != nil {
			return nil, err
		}
		if err := ThrowIfFileExceedsHalfOfContext(ctx, result.Path, result.Contents, extras.Config.SelectedModelByRole["chat"]); err != nil {
			return nil, err
		}
		workspaceDirs, err := extras.IDE.GetWorkspaceDirs(ctx)
		if err != nil {
			return nil, err
		}
		description := util.GetURIDescription(result.Path, workspaceDirs)
		return []core.ContextItem{{
			Name:        fmt.Sprintf("Current file: %s", description.BaseName),
			Description: description.Last2Parts,
			Content:     "```" + description.RelativePathOrBasename + "\n" + result.Contents + "\n```",
			URI: &core.ContextItemUri{
				Type:  "file",
				Value: result.Path,
			},
		}}, nil
	}

	return []core.ContextItem{{
		Name:        "No Current File",
		Description: "",
		Content:     "There are no files currently open.",
	}}, nil
}
