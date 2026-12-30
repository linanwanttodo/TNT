// Glob 文件搜索工具定义。
// 来源：core/tools/definitions/globSearch.ts
package definitions

import (
	"fmt"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/packages/terminal_security"
)

// GlobSearchTool 对应 TS 的 globSearchTool。
var GlobSearchTool = core.Tool{
	Type:         "function",
	DisplayTitle: "Glob File Search",
	WouldLikeTo:  `search for files like "{{{ pattern }}}"`,
	IsCurrently:  `searching for files like "{{{ pattern }}}"`,
	HasAlready:   `searched for files like "{{{ pattern }}}"`,
	Readonly:     true,
	IsInstant:    true,
	Group:        BuiltInGroupName,
	Function: core.ToolFunction{
		Name:        BuiltInToolNames.FileGlobSearch,
		Description: "Search for files recursively in the project using glob patterns, when you know the shape of a file name but not its location. Supports ** for recursive directory search. Will not show many build, cache, secrets dirs/files (can use ls tool instead), so no matches does not prove a file does not exist. Output may be truncated; use targeted patterns and treat a truncated list as incomplete.",
		Parameters: map[string]any{
			"type":     "object",
			"required": []any{"pattern"},
			"properties": map[string]any{
				"pattern": map[string]any{
					"type":        "string",
					"description": "Glob pattern for file path matching",
				},
			},
		},
	},
	DefaultToolPolicy: terminal_security.ToolPolicyAllowedWithoutPermission,
	SystemMessageDescription: &core.ToolSystemMessageDescription{
		Prefix: fmt.Sprintf("To return a list of files based on a glob search pattern, use the %s tool", BuiltInToolNames.FileGlobSearch),
		ExampleArgs: []any{
			[]any{"pattern", "*.py"},
		},
	},
	ToolCallIcon: "MagnifyingGlassIcon",
}
