// Hover 工具：读取语言服务器对某个位置的说明（类型签名、文档注释或两者），
// 与 FindSymbol 配对，闭合“在哪声明”到“要什么参数”的回路。
//
// 来源：core/tools/hover.ts
package tools

import (
	"fmt"
	"os"
)

// lspHoverPort 是 hover 能力的可选扩展接口。
type lspHoverPort interface {
	HoverAt(file string, line, character int) (string, error)
}

// HoverTool 是 Hover 工具定义。
var HoverTool = &Tool{
	Name:        "Hover",
	DisplayName: "Hover",
	Description: `Read the type signature or documentation a language server reports for a position in a file.
Use it after FindSymbol to see what a symbol expects. Positions are counted from 1, as they appear in an editor.
Returns nothing when the project has no language server configured.`,
	Parameters: ToolParametersSchema{
		Type:     "object",
		Required: []string{"file_path", "line", "character"},
		Properties: map[string]ParameterSchema{
			"file_path": {
				Type:        "string",
				Description: "Path to the file, absolute or relative to the project",
			},
			"line": {
				Type:        "number",
				Description: "Line number, counting from 1",
			},
			"character": {
				Type:        "number",
				Description: "Column number, counting from 1",
			},
		},
	},
	Readonly:      true,
	IsBuiltIn:     true,
	Interruptible: ToolInterruptibilityNever,
	Run: func(args map[string]any, runCtx *ToolRunContext) (ToolRunResult, error) {
		filePath, _ := args["file_path"].(string)
		if filePath == "" || isBlank(filePath) {
			return formatToolError(
				"Hover needs a file_path argument.",
				"the hover is looked up in one file",
				"pass file_path as a string relative to the workspace root",
			), nil
		}
		line, lineOK := asInt(args["line"])
		character, characterOK := asInt(args["character"])
		if !lineOK || !characterOK || line < 1 || character < 1 {
			return formatToolError(
				"Hover needs a line and a character, both counting from 1.",
				"hover is looked up at one position",
				"pass line and character as whole numbers starting at 1",
			), nil
		}
		root := workspaceRoot()
		absolute := resolveToolPath(root, filePath)
		if _, err := os.Stat(absolute); err != nil {
			return formatToolError(
				"No such file: "+filePath,
				"there is no file at that path to hover over",
				"check the path with Glob or List and pass the path it returns",
			), nil
		}

		manager := getLspManager()
		running := 0
		if manager != nil {
			started, err := manager.EnsureStarted(root, absolute)
			if err != nil {
				return formatToolError(
					"The language server could not be started.",
					err.Error(),
					"check the lspServers configuration and retry",
				), nil
			}
			running = started
		}
		if running == 0 {
			return noLanguageServerGuidance, nil
		}

		port, ok := manager.(lspHoverPort)
		if !ok {
			return noLanguageServerGuidance, nil
		}
		description, err := port.HoverAt(absolute, line, character)
		if err != nil {
			return formatToolError(
				"The language server did not answer the request.",
				err.Error(),
				"retry once, or read the file directly",
			), nil
		}
		if description == "" {
			return fmt.Sprintf("Nothing to show at %s:%d:%d.", filePath, line, character), nil
		}
		return fmt.Sprintf("%s:%d:%d\n%s", filePath, line, character, description), nil
	},
}
