// List 工具：列出单个目录的条目（名称、类型与文件大小）；不递归也不接受 pattern。
//
// 来源：core/tools/listFiles.ts
package tools

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

// listFilesTool 是 List 工具。
var listFilesTool = &Tool{
	Name:        "List",
	DisplayName: "List",
	Description: "List the entries in one directory: each name, whether it is a file or a directory, and a file's size. It does not recurse and accepts no pattern, so finding a name anywhere in the project belongs in Bash ('find' or 'rg --files') and finding text inside files belongs in Search.",
	Parameters: ToolParametersSchema{
		Type: "object",
		Properties: map[string]ParameterSchema{
			"dirpath": {
				Type:        "string",
				Description: "The path to the directory to list. Defaults to the current working directory",
			},
		},
	},
	Readonly:      true,
	IsBuiltIn:     true,
	Interruptible: ToolInterruptibilitySignal,
	Preprocess: func(args map[string]any) (PreprocessToolCallResult, error) {
		// 不带路径的调用列出当前项目目录：旧实现会把缺失路径直接交给 path.normalize 报 TypeError。
		requested, _ := args["dirpath"].(string)
		if requested == "" {
			requested = "."
		}
		dirPath := resolveToolPath(workspaceRoot(), filepath.Clean(requested))

		if _, err := os.Stat(dirPath); err != nil {
			return PreprocessToolCallResult{}, util.NewTntError(
				util.TntErrorReasonDirectoryNotFound,
				formatToolError(
					"Directory does not exist: "+util.ToDisplayPath(dirPath),
					"there is nothing to list at that path",
					"confirm the path with Glob, or omit dirpath to list the workspace root",
				),
			)
		}
		info, err := os.Stat(dirPath)
		if err != nil || !info.IsDir() {
			return PreprocessToolCallResult{}, util.NewTntError(
				util.TntErrorReasonUnspecified,
				formatToolError(
					"Path is not a directory: "+dirPath,
					"List lists the entries of one directory, and this path is a file",
					"pass a directory path, or use Read to read the file and Glob to find files by name",
				),
			)
		}

		return PreprocessToolCallResult{
			Args: map[string]any{"dirpath": dirPath},
			Preview: []ToolCallPreview{
				{Type: "text", Content: "Will list files in: " + FormatToolArgument(dirPath)},
			},
		}, nil
	},
	Run: func(args map[string]any, runCtx *ToolRunContext) (ToolRunResult, error) {
		ctx := context.Background()
		if runCtx != nil && runCtx.Signal != nil {
			ctx = runCtx.Signal
		}
		if err := ThrowIfAborted(ctx); err != nil {
			return nil, err
		}
		dirPath, _ := args["dirpath"].(string)
		entries, err := os.ReadDir(dirPath)
		if err != nil {
			return nil, fmt.Errorf("%s", formatToolError(
				"listing files failed: "+dirPath,
				err.Error(),
				"check that the directory exists and is readable, or list its parent directory instead",
			))
		}
		details := make([]string, 0, len(entries))
		for _, entry := range entries {
			fullPath := filepath.Join(dirPath, entry.Name())
			info, statErr := os.Stat(fullPath)
			if statErr != nil {
				return nil, fmt.Errorf("%s", formatToolError(
					"listing files failed: "+dirPath,
					statErr.Error(),
					"check that the directory exists and is readable, or list its parent directory instead",
				))
			}
			kind := "file"
			if info.IsDir() {
				kind = "directory"
			}
			size := ""
			if info.Mode().IsRegular() {
				size = fmt.Sprintf(", %d bytes", info.Size())
			}
			details = append(details, fmt.Sprintf("%s (%s%s)", entry.Name(), kind, size))
		}

		return fmt.Sprintf("Files in %s:\n%s", dirPath, strings.Join(details, "\n")), nil
	},
}

// ListFilesTool 是 listFilesTool 的导出别名（沿 TS 导出面）。
var ListFilesTool = listFilesTool
