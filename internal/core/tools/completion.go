// 文件用途：Completion 工具：向语言服务器查询某位置可写的候选（对象成员、作用域内名字）。
//
// 来源：core/tools/completion.ts
package tools

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const completionDefaultLimit = 20

var completionKinds = map[int]string{
	1:  "text",
	2:  "method",
	3:  "function",
	4:  "constructor",
	5:  "field",
	6:  "variable",
	7:  "class",
	8:  "interface",
	9:  "module",
	10: "property",
	13: "enum",
	14: "keyword",
	15: "snippet",
	21: "constant",
	22: "struct",
}

// CompletionTool 是 Completion 工具定义。
var CompletionTool = &Tool{
	Name:        "Completion",
	DisplayName: "Completion",
	Description: `Ask the project's language servers what can be written at a position in a file.
Use it to see the members of an object or the names in scope before writing code that calls them.
Positions are counted from 1, as they appear in an editor.
Returns nothing when the project has no language server configured.`,
	Parameters: ToolParametersSchema{
		Type:     "object",
		Required: []string{"file_path", "line", "character"},
		Properties: map[string]ParameterSchema{
			"file_path": {Type: "string", Description: "Path to the file, absolute or relative to the project"},
			"line":      {Type: "number", Description: "Line number, counting from 1"},
			"character": {Type: "number", Description: "Column number, counting from 1"},
			"limit":     {Type: "number", Description: "How many candidates to return, at most (default 20)"},
		},
	},
	Readonly:      true,
	IsBuiltIn:     true,
	Interruptible: ToolInterruptibilityNever,
	Run: func(args map[string]any, runCtx *ToolRunContext) (ToolRunResult, error) {
		filePath, _ := args["file_path"].(string)
		if strings.TrimSpace(filePath) == "" {
			return "Completion needs a file_path argument.", nil
		}
		line, lineOK := asInt(args["line"])
		character, characterOK := asInt(args["character"])
		if !lineOK || !characterOK || line < 1 || character < 1 {
			return "Completion needs a line and a character, both counting from 1.", nil
		}
		root := workspaceRoot()
		absolute := filePath
		if !filepath.IsAbs(absolute) {
			absolute = filepath.Join(root, filePath)
		}
		if _, err := os.Stat(absolute); err != nil {
			return "No such file: " + filePath, nil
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
		items, err := manager.CompletionAt(absolute, line, character)
		if err != nil {
			return formatToolError("The language server did not answer the request.", err.Error(), "retry once, or use FindSymbol instead"), nil
		}
		if len(items) == 0 {
			return fmt.Sprintf("No completions at %s:%d:%d.", filePath, line, character), nil
		}
		cap := completionDefaultLimit
		if limit, ok := asInt(args["limit"]); ok && limit > 0 {
			cap = limit
		}
		shown := items
		if len(shown) > cap {
			shown = shown[:cap]
		}
		lines := make([]string, 0, len(shown))
		for _, item := range shown {
			kind := "candidate"
			if item.Kind != nil {
				if name, ok := completionKinds[*item.Kind]; ok {
					kind = name
				}
			}
			detail := ""
			if item.Detail != "" {
				detail = " - " + item.Detail
			}
			lines = append(lines, fmt.Sprintf("%s (%s)%s", item.Label, kind, detail))
		}
		more := ""
		if len(items) > len(shown) {
			more = fmt.Sprintf("\n(%d more not shown)", len(items)-len(shown))
		}
		return fmt.Sprintf("%d candidate(s) at %s:%d:%d:\n%s%s", len(items), filePath, line, character, strings.Join(lines, "\n"), more), nil
	},
}
