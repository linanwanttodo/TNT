// 编辑文件工具定义：展示修改片段并替换到已有文件。
// 来源：core/tools/definitions/editFile.ts
package definitions

import (
	"fmt"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/llm"
	"github.com/linanwanttodo/TNT/internal/packages/terminal_security"
)

// EditToolArgs 是编辑工具的参数。
type EditToolArgs struct {
	Filepath string `json:"filepath"`
	Changes  string `json:"changes"`
}

// NoParallelToolCallingInstruction 对应 TS 常量 NO_PARALLEL_TOOL_CALLING_INSTRUCTION。
const NoParallelToolCallingInstruction = "This tool CANNOT be called in parallel with any other tools, including itself"

const changesDescription = "Any modifications to the file, showing only needed changes. Do NOT wrap this in a codeblock or write anything besides the code changes. In larger files, use brief language-appropriate placeholders for large unmodified sections, e.g. '// ... existing code ...'"

// EditFileTool 对应 TS 的 editFileTool。
var EditFileTool = core.Tool{
	Type:         "function",
	DisplayTitle: "Edit File",
	WouldLikeTo:  "edit {{{ filepath }}}",
	IsCurrently:  "editing {{{ filepath }}}",
	HasAlready:   "edited {{{ filepath }}}",
	Group:        BuiltInGroupName,
	Readonly:     false,
	IsInstant:    false,
	Function: core.ToolFunction{
		Name: BuiltInToolNames.EditExistingFile,
		Description: fmt.Sprintf("Use this tool to edit an existing file. If you don't know the contents of the file, read it first.\n%s\n%s",
			llm.EditCodeInstructions, NoParallelToolCallingInstruction),
		Parameters: map[string]any{
			"type":     "object",
			"required": []any{"filepath", "changes"},
			"properties": map[string]any{
				"filepath": map[string]any{
					"type":        "string",
					"description": "The path of the file to edit, relative to the root of the workspace.",
				},
				"changes": map[string]any{
					"type":        "string",
					"description": changesDescription,
				},
			},
		},
	},
	DefaultToolPolicy: terminal_security.ToolPolicyAllowedWithPermission,
	SystemMessageDescription: &core.ToolSystemMessageDescription{
		Prefix: fmt.Sprintf(`To edit an EXISTING file, use the %s tool with
- filepath: the relative filepath to the file.
- changes: %s
Only use this tool if you already know the contents of the file. Otherwise, use the %s or %s tool to read it first.
For example:`, BuiltInToolNames.EditExistingFile, changesDescription, BuiltInToolNames.ReadFile, BuiltInToolNames.ReadCurrentlyOpenFile),
		ExampleArgs: []any{
			[]any{"filepath", "path/to/the_file.ts"},
			[]any{"changes", "// ... existing code ...\nfunction subtract(a: number, b: number): number {\n  return a - b;\n}\n// ... rest of code ..."},
		},
	},
}
