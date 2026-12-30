// 查看 git diff 工具定义。
// 来源：core/tools/definitions/viewDiff.ts
package definitions

import (
	"fmt"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/packages/terminal_security"
)

// ViewDiffTool 对应 TS 的 viewDiffTool。
var ViewDiffTool = core.Tool{
	Type:         "function",
	DisplayTitle: "View Diff",
	WouldLikeTo:  "view the git diff",
	IsCurrently:  "getting the git diff",
	HasAlready:   "viewed the git diff",
	Readonly:     true,
	IsInstant:    true,
	Group:        BuiltInGroupName,
	Function: core.ToolFunction{
		Name:        BuiltInToolNames.ViewDiff,
		Description: "View the current diff of working changes",
		Parameters: map[string]any{
			"type":       "object",
			"properties": map[string]any{},
		},
	},
	SystemMessageDescription: &core.ToolSystemMessageDescription{
		Prefix: fmt.Sprintf("To view the current git diff, use the %s tool. This will show you the changes made in the working directory compared to the last commit.", BuiltInToolNames.ViewDiff),
	},
	DefaultToolPolicy: terminal_security.ToolPolicyAllowedWithoutPermission,
	ToolCallIcon:      "CodeBracketIcon",
}
