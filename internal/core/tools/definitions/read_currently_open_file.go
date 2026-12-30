// 读取当前打开文件工具定义。
// 来源：core/tools/definitions/readCurrentlyOpenFile.ts
package definitions

import (
	"fmt"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/packages/terminal_security"
)

// ReadCurrentlyOpenFileTool 对应 TS 的 readCurrentlyOpenFileTool。
var ReadCurrentlyOpenFileTool = core.Tool{
	Type:         "function",
	DisplayTitle: "Read Currently Open File",
	WouldLikeTo:  "read the current file",
	IsCurrently:  "reading the current file",
	HasAlready:   "read the current file",
	Readonly:     true,
	IsInstant:    true,
	Group:        BuiltInGroupName,
	Function: core.ToolFunction{
		Name:        BuiltInToolNames.ReadCurrentlyOpenFile,
		Description: "Read the currently open file in the IDE. If the user seems to be referring to a file that you can't see, or is requesting an action on content that seems missing, try using this tool.",
		Parameters: map[string]any{
			"type":       "object",
			"properties": map[string]any{},
		},
	},
	DefaultToolPolicy: terminal_security.ToolPolicyAllowedWithPermission,
	SystemMessageDescription: &core.ToolSystemMessageDescription{
		Prefix: fmt.Sprintf(`To view the user's currently open file, use the %s tool.
If the user is asking about a file and you don't see any code, use this to check the current file`, BuiltInToolNames.ReadCurrentlyOpenFile),
	},
	ToolCallIcon: "DocumentTextIcon",
}
