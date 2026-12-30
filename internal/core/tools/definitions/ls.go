// 目录列举工具定义；未提供 dirPath 时默认当前目录。
// 来源：core/tools/definitions/ls.ts
package definitions

import (
	"context"
	"fmt"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/tools/policies"
	"github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/packages/terminal_security"
)

// LSTool 对应 TS 的 lsTool。
var LSTool = core.Tool{
	Type:         "function",
	DisplayTitle: "ls",
	WouldLikeTo:  "list files in {{{ dirPath }}}",
	IsCurrently:  "listing files in {{{ dirPath }}}",
	HasAlready:   "listed files in {{{ dirPath }}}",
	Readonly:     true,
	IsInstant:    true,
	Group:        BuiltInGroupName,
	Function: core.ToolFunction{
		Name:        BuiltInToolNames.LSTool,
		Description: "List files and folders in a given directory. Use to learn the layout of a directory you have not seen; prefer glob search to find files by name pattern across the project. A listing shows names only, not contents, and a non-recursive listing says nothing about deeper levels.",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"dirPath": map[string]any{
					"type":        "string",
					"description": "The directory path. Can be relative to project root, absolute path, tilde path (~/...), or file:// URI. Use forward slash paths",
				},
				"recursive": map[string]any{
					"type":        "boolean",
					"description": "If true, lists files and folders recursively. To prevent unexpected large results, use this sparingly",
				},
			},
		},
	},
	DefaultToolPolicy: terminal_security.ToolPolicyAllowedWithoutPermission,
	SystemMessageDescription: &core.ToolSystemMessageDescription{
		Prefix: fmt.Sprintf(`To list files and folders in a given directory, call the %s tool with "dirPath" and "recursive". For example:`, BuiltInToolNames.LSTool),
		ExampleArgs: []any{
			[]any{"dirPath", "path/to/dir"},
			[]any{"recursive", "false"},
		},
	},
	ToolCallIcon: "FolderIcon",
	PreprocessArgs: func(ctx context.Context, args map[string]any, ide core.IDE) (map[string]any, error) {
		dirPath, _ := args["dirPath"].(string)
		// 未提供路径时默认当前目录。
		pathToResolve := dirPath
		if pathToResolve == "" {
			pathToResolve = "."
		}
		resolvedPath, err := util.ResolveInputPath(ctx, ide, pathToResolve)
		if err != nil {
			return nil, err
		}
		return map[string]any{"resolvedPath": resolvedPath}, nil
	},
	EvaluateToolCallPolicy: func(basePolicy core.ToolPolicy, parsedArgs, processedArgs map[string]any) core.ToolPolicy {
		resolvedPath, _ := processedArgs["resolvedPath"].(*util.ResolvedPath)
		if resolvedPath == nil {
			return basePolicy
		}
		return policies.EvaluateFileAccessPolicy(toolPolicyFromCore(basePolicy), resolvedPath.IsWithinWorkspace)
	},
}
