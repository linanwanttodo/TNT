// Grep 内容搜索工具定义。
// 来源：core/tools/definitions/grepSearch.ts
package definitions

import (
	"fmt"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/packages/terminal_security"
)

// GrepSearchTool 对应 TS 的 grepSearchTool。
var GrepSearchTool = core.Tool{
	Type:         "function",
	DisplayTitle: "Grep Search",
	WouldLikeTo:  `search for "{{{ query }}}"`,
	IsCurrently:  `searching for "{{{ query }}}"`,
	HasAlready:   `searched for "{{{ query }}}"`,
	Readonly:     true,
	IsInstant:    true,
	Group:        BuiltInGroupName,
	Function: core.ToolFunction{
		Name:        BuiltInToolNames.GrepSearch,
		Description: "Performs a regular expression (regex) search over file contents in the repository using ripgrep. Use to find where a symbol, string or pattern is defined or used before reading or editing. Will not include results for many build, cache, secrets dirs/files, so no matches is not proof of absence; check the pattern, scope and naming before concluding. Output may be truncated, so use targeted queries and read the matching files for context.",
		Parameters: map[string]any{
			"type":     "object",
			"required": []any{"query"},
			"properties": map[string]any{
				"query": map[string]any{
					"type":        "string",
					"description": "The regex pattern to search for within file contents. Use regex with alternation (e.g., 'word1|word2|word3') or character classes to find multiple potential words in a single search.",
				},
			},
		},
	},
	DefaultToolPolicy: terminal_security.ToolPolicyAllowedWithoutPermission,
	SystemMessageDescription: &core.ToolSystemMessageDescription{
		Prefix: fmt.Sprintf("To perform a grep search within the project, call the %s tool with the query pattern to match. For example:", BuiltInToolNames.GrepSearch),
		ExampleArgs: []any{
			[]any{"query", ".*main_services.*"},
		},
	},
	ToolCallIcon: "MagnifyingGlassIcon",
}
