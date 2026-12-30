// 查看某个子目录的仓库地图（不含符号签名）。
// 来源：core/tools/implementations/viewSubdirectory.ts
package implementations

import (
	"context"
	"fmt"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// ViewSubdirectoryImpl 是 view_subdirectory 工具的实现。
func ViewSubdirectoryImpl(ctx context.Context, args map[string]any, extras core.ToolExtras) ([]core.ContextItem, error) {
	directoryPath, err := implGetStringArg(args, "directory_path", false)
	if err != nil {
		return nil, err
	}

	resolvedPath, err := util.ResolveInputPath(ctx, extras.IDE, directoryPath)
	if err != nil {
		return nil, err
	}
	if resolvedPath == nil {
		return nil, directoryNotFoundError(directoryPath)
	}

	// 确认解析后的路径确实存在。
	exists, err := extras.IDE.FileExists(ctx, resolvedPath.URI)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, directoryNotFoundError(directoryPath)
	}

	repoMap, err := util.GenerateRepoMap(ctx, repoMapLLMAdapter{llm: extras.LLM}, extras.IDE, util.RepoMapOptions{
		DirURIs:                []string{resolvedPath.URI},
		OutputRelativeURIPaths: true,
		IncludeSignatures:      false,
	})
	if err != nil {
		return nil, err
	}
	return []core.ContextItem{{
		Name:        "Repo map",
		Description: fmt.Sprintf("Map of %s", resolvedPath.DisplayPath),
		Content:     repoMap,
	}}, nil
}

func directoryNotFoundError(directoryPath string) error {
	return util.NewTntError(
		util.TntErrorReasonDirectoryNotFound,
		implFormatToolError(
			fmt.Sprintf("Directory path \"%s\" does not exist or is not accessible.", directoryPath),
			"there is no directory to map at that path",
			"check the path with Glob or List, or pass a directory that exists inside the workspace",
		),
	)
}
