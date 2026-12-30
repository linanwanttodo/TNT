// 新建文件实现：解析目标路径、检查安全关注与是否已存在，再写入并打开保存。
// 来源：core/tools/implementations/createNewFile.ts
package implementations

import (
	"context"
	"fmt"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// CreateNewFileImpl 对应 TS 的 createNewFileImpl。
func CreateNewFileImpl(ctx context.Context, args map[string]any, extras core.ToolExtras) ([]core.ContextItem, error) {
	restoredArgs, err := implRestoreWriteArgs(args)
	if err != nil {
		return nil, err
	}
	filepath, err := implGetStringArg(restoredArgs, "filepath", false)
	if err != nil {
		return nil, err
	}
	contents, err := implGetStringArg(restoredArgs, "contents", true)
	if err != nil {
		return nil, err
	}

	resolvedFileURI, err := util.InferResolvedURIFromRelativePath(ctx, filepath, extras.IDE)
	if err != nil {
		return nil, err
	}
	if resolvedFileURI != "" {
		if err := throwIfFileIsSecurityConcern(util.GetCleanURIPath(resolvedFileURI)); err != nil {
			return nil, err
		}
		exists, err := extras.IDE.FileExists(ctx, resolvedFileURI)
		if err != nil {
			return nil, err
		}
		if exists {
			return nil, util.NewTntError(
				util.TntErrorReasonFileAlreadyExists,
				implFormatToolError(
					fmt.Sprintf("File %s already exists. Use the edit tool to edit this file", filepath),
					"creating a file only writes a new path",
					"read the file and use Edit for part of it, or Write to replace the whole file",
				),
			)
		}
		if err := extras.IDE.WriteFile(ctx, resolvedFileURI, contents); err != nil {
			return nil, err
		}
		if err := extras.IDE.OpenFile(ctx, resolvedFileURI); err != nil {
			return nil, err
		}
		if err := extras.IDE.SaveFile(ctx, resolvedFileURI); err != nil {
			return nil, err
		}
		if indexer, ok := extras.CodeBaseIndexer.(interface{ RefreshCodebaseIndexFiles([]string) }); ok {
			go indexer.RefreshCodebaseIndexFiles([]string{resolvedFileURI})
		}
		return []core.ContextItem{{
			Name:        util.GetURIPathBasename(resolvedFileURI),
			Description: util.GetCleanURIPath(resolvedFileURI),
			Content:     "File created successfuly",
			URI: &core.ContextItemUri{
				Type:  "file",
				Value: resolvedFileURI,
			},
		}}, nil
	}

	return nil, util.NewTntError(
		util.TntErrorReasonPathResolutionFailed,
		implFormatToolError(
			"Failed to resolve path",
			fmt.Sprintf("the path %s could not be placed inside an open workspace", filepath),
			"pass a path relative to the workspace root, and check the parent directory with List or Glob",
		),
	)
}
