// 新建文件工具定义：创建工作区新文件，并按解析后的路径评估文件访问策略。
// 来源：core/tools/definitions/createNewFile.ts
package definitions

import (
	"context"
	"fmt"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/tools/policies"
	"github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/packages/terminal_security"
)

// CreateNewFileTool 对应 TS 的 createNewFileTool。
var CreateNewFileTool = core.Tool{
	Type:         "function",
	DisplayTitle: "Create New File",
	WouldLikeTo:  "create {{{ filepath }}}",
	IsCurrently:  "creating {{{ filepath }}}",
	HasAlready:   "created {{{ filepath }}}",
	Group:        BuiltInGroupName,
	Readonly:     false,
	IsInstant:    true,
	Function: core.ToolFunction{
		Name:        BuiltInToolNames.CreateNewFile,
		Description: "Create a new file with the given contents. Only use this when the file does not exist yet; check first when unsure, and use the edit tools for existing files so unrelated content is preserved.",
		Parameters: map[string]any{
			"type":     "object",
			"required": []any{"filepath", "contents"},
			"properties": map[string]any{
				"filepath": map[string]any{
					"type":        "string",
					"description": "The path where the new file should be created. Can be a relative path (from workspace root), absolute path, tilde path (~/...), or file:// URI.",
				},
				"contents": map[string]any{
					"type":        "string",
					"description": "The contents to write to the new file",
				},
			},
		},
	},
	DefaultToolPolicy: terminal_security.ToolPolicyAllowedWithPermission,
	SystemMessageDescription: &core.ToolSystemMessageDescription{
		Prefix: fmt.Sprintf(`To create a NEW file, use the %s tool with the relative filepath and new contents. For example, to create a file located at 'path/to/file.txt', you would respond with:`, BuiltInToolNames.CreateNewFile),
		ExampleArgs: []any{
			[]any{"filepath", "path/to/the_file.txt"},
			[]any{"contents", "Contents of the file"},
		},
	},
	PreprocessArgs: func(ctx context.Context, args map[string]any, ide core.IDE) (map[string]any, error) {
		restored, err := util.RestoreRedactedSecretsForWrite(args)
		if err != nil {
			return nil, err
		}
		restoredArgs, _ := restored.(map[string]any)
		filepath, _ := restoredArgs["filepath"].(string)
		resolvedPath, err := util.ResolveInputPath(ctx, ide, filepath)
		if err != nil {
			return nil, err
		}
		// 把解析结果放进参数，供 evaluateToolCallPolicy 判断是否在工作区内。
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
