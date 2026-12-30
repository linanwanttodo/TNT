// 文件用途：CallHierarchy 工具：向语言服务器询问某符号的调用者（incoming）或被调用者（outgoing）。
//
// 来源：core/tools/callHierarchy.ts
package tools

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const maxCallHierarchyCalls = 50

// CallHierarchyTool 是 CallHierarchy 工具定义。
var CallHierarchyTool = &Tool{
	Name:        "CallHierarchy",
	DisplayName: "Call Hierarchy",
	Description: `Ask the project's language servers which functions call a symbol, or which functions it calls.
Use it after FindSymbol to walk the call graph in either direction. Positions are counted from 1, as they appear in an editor.
Returns nothing when the project has no language server configured or the server has no call-hierarchy support.`,
	Parameters: ToolParametersSchema{
		Type:     "object",
		Required: []string{"file_path", "line", "character", "direction"},
		Properties: map[string]ParameterSchema{
			"file_path": {Type: "string", Description: "Path to the file, absolute or relative to the project"},
			"line":      {Type: "number", Description: "Line number, counting from 1"},
			"character": {Type: "number", Description: "Column number, counting from 1"},
			"direction": {
				Type:        "string",
				Enum:        []string{"incoming", "outgoing"},
				Description: "incoming for callers of the symbol, outgoing for what it calls",
			},
		},
	},
	Readonly:      true,
	IsBuiltIn:     true,
	Interruptible: ToolInterruptibilityNever,
	Run: func(args map[string]any, runCtx *ToolRunContext) (ToolRunResult, error) {
		direction, _ := args["direction"].(string)
		if direction != "incoming" && direction != "outgoing" {
			return formatToolError(
				`CallHierarchy direction must be "incoming" or "outgoing".`,
				"direction selects which side of the call graph to list",
				`pass direction as "incoming" or "outgoing"`,
			), nil
		}
		filePath, _ := args["file_path"].(string)
		if strings.TrimSpace(filePath) == "" {
			return formatToolError(
				"CallHierarchy needs a file_path argument.",
				"the call site's file and position identify the symbol",
				"pass file_path as a string relative to the workspace root",
			), nil
		}
		line, lineOK := asInt(args["line"])
		character, characterOK := asInt(args["character"])
		if !lineOK || !characterOK || line < 1 || character < 1 {
			return formatToolError(
				"CallHierarchy needs a line and a character, both counting from 1.",
				"a call hierarchy is looked up at one position",
				"pass line and character as whole numbers starting at 1",
			), nil
		}
		root := workspaceRoot()
		absolute := filePath
		if !filepath.IsAbs(absolute) {
			absolute = filepath.Join(root, filePath)
		}
		if _, err := os.Stat(absolute); err != nil {
			return formatToolError(
				"No such file: "+filePath,
				"there is no file at that path to look up calls",
				"check the path with Glob or List and pass the path it returns",
			), nil
		}
		manager := getLspManager()
		running := 0
		if manager != nil {
			started, err := manager.EnsureStarted(root, absolute)
			if err != nil {
				return formatToolError("The language server could not be started.", err.Error(), "check the lspServers configuration and retry"), nil
			}
			running = started
		}
		if running == 0 {
			return noLanguageServerGuidance, nil
		}
		hierarchy, err := manager.CallHierarchyAt(absolute, line, character, direction)
		if err != nil {
			return formatToolError("The language server did not answer the request.", err.Error(), "retry once, or use FindSymbol instead"), nil
		}
		if hierarchy == nil {
			return fmt.Sprintf("The language server could not build a call hierarchy at %s:%d:%d. It may not support call hierarchies, or may not have indexed this file yet.", filePath, line, character), nil
		}
		if len(hierarchy.Sites) == 0 {
			suffix := "calls"
			if direction == "incoming" {
				suffix = "callers"
			}
			return fmt.Sprintf("%s (%s) has no %s.", hierarchy.Symbol, direction, suffix), nil
		}
		shown := hierarchy.Sites
		if len(shown) > maxCallHierarchyCalls {
			shown = shown[:maxCallHierarchyCalls]
		}
		lines := make([]string, 0, len(shown))
		for _, site := range shown {
			where := describeLspURI(site.URI)
			if site.Line != nil {
				character := 1
				if site.Character != nil {
					character = *site.Character
				}
				where = fmt.Sprintf("%s:%d:%d", describeLspURI(site.URI), *site.Line, character)
			}
			lines = append(lines, fmt.Sprintf("%s %s", where, site.Name))
		}
		cut := ""
		if len(hierarchy.Sites) > len(shown) {
			cut = fmt.Sprintf("\n[showing %d of %d]", len(shown), len(hierarchy.Sites))
		}
		return fmt.Sprintf("%s (%s):\n%s%s", hierarchy.Symbol, direction, strings.Join(lines, "\n"), cut), nil
	},
}
