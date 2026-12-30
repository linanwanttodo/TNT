// 查看子目录结构图工具定义。
// 来源：core/tools/definitions/viewSubdirectory.ts
package definitions

import (
	"context"
	"fmt"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/tools/policies"
	"github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/packages/terminal_security"
)

// ViewSubdirectoryTool 对应 TS 的 viewSubdirectoryTool。
var ViewSubdirectoryTool = core.Tool{
	Type:         "function",
	DisplayTitle: "View Subdirectory",
	WouldLikeTo:  `view a map of "{{{ directory_path }}}"`,
	IsCurrently:  `getting a map of "{{{ directory_path }}}"`,
	HasAlready:   `viewed a map of "{{{ directory_path }}}"`,
	Readonly:     true,
	Group:        BuiltInGroupName,
	IsInstant:    true,
	Function: core.ToolFunction{
		Name:        BuiltInToolNames.ViewSubdirectory,
		Description: "View the contents of a subdirectory",
		Parameters: map[string]any{
			"type":     "object",
			"required": []any{"directory_path"},
			"properties": map[string]any{
				"directory_path": map[string]any{
					"type":        "string",
					"description": "The path of the subdirectory to view, relative to the root of the workspace",
				},
			},
		},
	},
	SystemMessageDescription: &core.ToolSystemMessageDescription{
		Prefix: fmt.Sprintf("To view a map of a specific folder within the project, you can use the %s tool. This will provide a visual representation of the folder's structure and organization.", BuiltInToolNames.ViewSubdirectory),
		ExampleArgs: []any{
			[]any{"directory_path", "path/to/subdirectory"},
		},
	},
	DefaultToolPolicy: terminal_security.ToolPolicyAllowedWithPermission,
	ToolCallIcon:      "FolderOpenIcon",
	PreprocessArgs: func(ctx context.Context, args map[string]any, ide core.IDE) (map[string]any, error) {
		directoryPath, _ := args["directory_path"].(string)
		resolvedPath, err := util.ResolveInputPath(ctx, ide, directoryPath)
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
