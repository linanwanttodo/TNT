// DocumentSymbol 工具：列出单个文件声明的符号大纲（含嵌套与位置），
// 是读大文件前的便宜一步，也是已知符号名但不知结构时 FindSymbol 背后的结构。
//
// 来源：core/tools/documentSymbol.ts
package tools

import (
	"fmt"
	"os"
	"strings"
)

// LSPDocumentSymbol 是语言服务器返回的文档符号（core/lsp/manager.ts 的 DocumentSymbol 子集）。
type LSPDocumentSymbol struct {
	Name      string
	Kind      *int
	Depth     int
	Line      *int
	Character *int
}

// lspDocumentSymbolsPort 是文档符号能力的可选扩展接口。
type lspDocumentSymbolsPort interface {
	DocumentSymbols(file string) ([]LSPDocumentSymbol, error)
}

// DocumentSymbolTool 是 DocumentSymbol 工具定义。
var DocumentSymbolTool = &Tool{
	Name:        "DocumentSymbol",
	DisplayName: "Document Outline",
	Description: `List the symbols a file declares, as an outline with nesting and positions.
Use it to understand a file's shape before reading it, or to find the line to pass to Hover, References or CallHierarchy. Positions are counted from 1, as they appear in an editor.
Returns nothing when the project has no language server configured.`,
	Parameters: ToolParametersSchema{
		Type:     "object",
		Required: []string{"file_path"},
		Properties: map[string]ParameterSchema{
			"file_path": {
				Type:        "string",
				Description: "Path to the file, absolute or relative to the project",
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
				"DocumentSymbol needs a file_path argument.",
				"the outline is read for one file",
				"pass file_path as a string relative to the workspace root",
			), nil
		}
		root := workspaceRoot()
		absolute := resolveToolPath(root, filePath)
		if _, err := os.Stat(absolute); err != nil {
			return formatToolError(
				"No such file: "+filePath,
				"there is no file at that path to outline",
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

		port, ok := manager.(lspDocumentSymbolsPort)
		if !ok {
			return noLanguageServerGuidance, nil
		}
		symbols, err := port.DocumentSymbols(absolute)
		if err != nil {
			return formatToolError(
				"The language server did not answer the request.",
				err.Error(),
				"retry once, or read the file directly",
			), nil
		}
		if len(symbols) == 0 {
			return fmt.Sprintf("No symbols found in %s. The language server may not support this file, or may still be indexing.", filePath), nil
		}

		lines := make([]string, 0, len(symbols))
		for _, symbol := range symbols {
			where := ""
			if symbol.Line != nil {
				character := 1
				if symbol.Character != nil {
					character = *symbol.Character
				}
				where = fmt.Sprintf(" %d:%d", *symbol.Line, character)
			}
			lines = append(lines, strings.Repeat("  ", symbol.Depth)+SymbolKindName(symbol.Kind)+" "+symbol.Name+where)
		}
		return fmt.Sprintf("%d symbol(s) in %s:\n%s", len(symbols), filePath, strings.Join(lines, "\n")), nil
	},
}
