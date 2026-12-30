// Codebase 语义搜索工具定义。
// 来源：core/tools/definitions/codebaseTool.ts
package definitions

import (
	"fmt"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/packages/terminal_security"
)

// CodebaseTool 对应 TS 的 codebaseTool。
var CodebaseTool = core.Tool{
	Type:         "function",
	DisplayTitle: "Codebase Search",
	WouldLikeTo:  "search the codebase for: {{{ query }}}",
	IsCurrently:  "searching the codebase for: {{{ query }}}",
	HasAlready:   "searched the codebase for: {{{ query }}}",
	Readonly:     true,
	IsInstant:    false,
	Group:        BuiltInGroupName,
	Function: core.ToolFunction{
		Name:        BuiltInToolNames.CodebaseTool,
		Description: "Use this tool to semantically search through the codebase and retrieve relevant code snippets based on a natural language query. This helps find relevant code context for understanding or working with the codebase.",
		Parameters: map[string]any{
			"type":     "object",
			"required": []any{"query"},
			"properties": map[string]any{
				"query": map[string]any{
					"type":        "string",
					"description": "Natural language description of what you're looking for in the codebase (e.g., 'authentication logic', 'database connection setup', 'error handling')",
				},
			},
		},
	},
	DefaultToolPolicy: terminal_security.ToolPolicyAllowedWithPermission,
	SystemMessageDescription: &core.ToolSystemMessageDescription{
		Prefix: fmt.Sprintf(`To search the codebase, use the %s tool with a natural language query. For example, to find authentication logic, you might respond with:`, BuiltInToolNames.CodebaseTool),
		ExampleArgs: []any{
			[]any{"query", "How is user authentication handled in this codebase?"},
		},
	},
}
