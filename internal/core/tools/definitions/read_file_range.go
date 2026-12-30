// 读取文件指定行范围工具定义。
// 来源：core/tools/definitions/readFileRange.ts
package definitions

import (
	"context"
	"fmt"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/tools/policies"
	"github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/packages/terminal_security"
)

// ReadFileRangeTool 对应 TS 的 readFileRangeTool。
var ReadFileRangeTool = core.Tool{
	Type:         "function",
	DisplayTitle: "Read File Range",
	WouldLikeTo:  "read lines {{{ startLine }}}-{{{ endLine }}} of {{{ filepath }}}",
	IsCurrently:  "reading lines {{{ startLine }}}-{{{ endLine }}} of {{{ filepath }}}",
	HasAlready:   "read lines {{{ startLine }}}-{{{ endLine }}} of {{{ filepath }}}",
	Readonly:     true,
	IsInstant:    true,
	Group:        BuiltInGroupName,
	Function: core.ToolFunction{
		Name:        BuiltInToolNames.ReadFileRange,
		Description: "Use this tool to read a specific range of lines from an existing file. Only supports positive line numbers (1-based from start). For reading from the end of a file, use the terminal tool with 'tail' command instead.",
		Parameters: map[string]any{
			"type":     "object",
			"required": []any{"filepath", "startLine", "endLine"},
			"properties": map[string]any{
				"filepath": map[string]any{
					"type":        "string",
					"description": "The path of the file to read, relative to the root of the workspace (NOT uri or absolute path)",
				},
				"startLine": map[string]any{
					"type":        "number",
					"description": "The starting line number (1-based from start). Must be a positive integer. Example: 1 = first line, 10 = tenth line",
				},
				"endLine": map[string]any{
					"type":        "number",
					"description": "The ending line number (1-based from start). Must be a positive integer greater than or equal to startLine. Example: 10 = tenth line, 20 = twentieth line",
				},
			},
		},
	},
	SystemMessageDescription: &core.ToolSystemMessageDescription{
		Prefix: fmt.Sprintf("To read a specific range of lines from a file, use the %s tool. Only supports positive line numbers (1-based from start). For reading from the end of files, use the terminal tool with 'tail' command instead:", BuiltInToolNames.ReadFileRange),
		ExampleArgs: []any{
			[]any{"filepath", "path/to/the_file.txt"},
			[]any{"startLine", 10},
			[]any{"endLine", 20},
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
