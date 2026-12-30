// 查看仓库结构图工具定义。
// 来源：core/tools/definitions/viewRepoMap.ts
package definitions

import (
	"fmt"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/packages/terminal_security"
)

// ViewRepoMapTool 对应 TS 的 viewRepoMapTool。
var ViewRepoMapTool = core.Tool{
	Type:         "function",
	DisplayTitle: "View Repo Map",
	WouldLikeTo:  "view the repository map",
	IsCurrently:  "getting the repository map",
	HasAlready:   "viewed the repository map",
	Readonly:     true,
	IsInstant:    true,
	Group:        BuiltInGroupName,
	Function: core.ToolFunction{
		Name:        BuiltInToolNames.ViewRepoMap,
		Description: "View the repository map",
		Parameters: map[string]any{
			"type":       "object",
			"properties": map[string]any{},
		},
	},
	SystemMessageDescription: &core.ToolSystemMessageDescription{
		Prefix: fmt.Sprintf("To view the repository map, use the %s tool. This will provide a visual representation of the project's structure and organization.", BuiltInToolNames.ViewRepoMap),
	},
	DefaultToolPolicy: terminal_security.ToolPolicyAllowedWithPermission,
	ToolCallIcon:      "MapIcon",
}
