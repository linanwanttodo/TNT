// 读取文件工具定义；预处理时解析工作区路径并按是否在工作区内调整策略。
// 来源：core/tools/definitions/readFile.ts
package definitions

import (
	"context"
	"fmt"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/tools/policies"
	"github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/packages/terminal_security"
)

// ReadFileTool 对应 TS 的 readFileTool。
var ReadFileTool = core.Tool{
	Type:         "function",
	DisplayTitle: "Read File",
	WouldLikeTo:  "read {{{ filepath }}}",
	IsCurrently:  "reading {{{ filepath }}}",
	HasAlready:   "read {{{ filepath }}}",
	Readonly:     true,
	IsInstant:    true,
	Group:        BuiltInGroupName,
	Function: core.ToolFunction{
		Name:        BuiltInToolNames.ReadFile,
		Description: "View the contents of an existing file. Read a file before editing it or making claims about it; do not guess at contents from the file name or from similar files. Large files may be truncated, in which case read the missing range before concluding.",
		Parameters: map[string]any{
			"type":     "object",
			"required": []any{"filepath"},
			"properties": map[string]any{
				"filepath": map[string]any{
					"type":        "string",
					"description": "The path of the file to read. Can be a relative path (from workspace root), absolute path, tilde path (~/...), or file:// URI",
				},
			},
		},
	},
	SystemMessageDescription: &core.ToolSystemMessageDescription{
		Prefix: fmt.Sprintf("To read a file with a known filepath, use the %s tool. For example, to read a file located at 'path/to/file.txt', you would respond with this:", BuiltInToolNames.ReadFile),
		ExampleArgs: []any{
			[]any{"filepath", "path/to/the_file.txt"},
		},
	},
	DefaultToolPolicy: terminal_security.ToolPolicyAllowedWithoutPermission,
	ToolCallIcon:      "DocumentIcon",
	PreprocessArgs: func(ctx context.Context, args map[string]any, ide core.IDE) (map[string]any, error) {
		filepath, _ := args["filepath"].(string)
		resolvedPath, err := util.ResolveInputPath(ctx, ide, filepath)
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
