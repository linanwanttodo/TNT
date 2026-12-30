// FindSymbol 工具：让语言服务器给出符号定义处；没有服务器或未命中时回退到工作区
// 本地 tree-sitter 声明索引，普通查找也能成功。
//
// 来源：core/tools/findSymbol.ts
package tools

import (
	"fmt"
	"strings"
)

// SymbolIndexHit 是本地声明索引的一条命中（core/retrieval/symbolIndex.ts）。
type SymbolIndexHit struct {
	Path string
	Line int
	Kind string
	Name string
}

// LookupLocalSymbols 是本地声明索引查询函数（core/retrieval/symbolIndex.ts）。
var LookupLocalSymbols func(root, query string) []SymbolIndexHit

// LSPWorkspaceSymbol 是语言服务器返回的工作区符号（core/lsp/manager.ts 的 FindSymbols 结果子集）。
type LSPWorkspaceSymbol struct {
	Name          string
	Kind          *int
	ContainerName string
	Location      *lspLocation
}

// lspFindSymbolsPort 是按名称查符号的可选扩展接口。
type lspFindSymbolsPort interface {
	FindSymbols(query string) ([]LSPWorkspaceSymbol, error)
}

// localLayerAnswer 是知识层的回答：本地声明索引知道什么，附带模型信任它所需的来源
// 与“先读再改”的指令，避免启发式命中被盲改。
func localLayerAnswer(query string, hits []SymbolIndexHit, contextSentence string) string {
	rows := make([]string, 0, len(hits))
	for _, hit := range hits {
		rows = append(rows, fmt.Sprintf("%s:%d %s %s", hit.Path, hit.Line, hit.Kind, hit.Name))
	}
	lines := make([]string, 0, len(rows)+2)
	lines = append(lines, fmt.Sprintf("%d declaration(s) for %q from the local tree-sitter declaration index. %s", len(hits), query, contextSentence))
	lines = append(lines, rows...)
	lines = append(lines, "Lines are 1-based and the index is heuristic; Read the file to confirm before editing.")
	return strings.Join(lines, "\n")
}

func lookupLocalSymbols(root, query string) []SymbolIndexHit {
	if LookupLocalSymbols == nil {
		return nil
	}
	return LookupLocalSymbols(root, query)
}

// FindSymbolTool 是 FindSymbol 工具定义。
var FindSymbolTool = &Tool{
	Name:        "FindSymbol",
	DisplayName: "Find Symbol",
	Description: `Ask the project's language servers where a symbol is defined.
Prefer this over searching text when you need the declaration of a function, class or variable and not every use of its name.
When no language server is configured - or one has no match - the answer comes from a local tree-sitter declaration index built from the workspace files, so a common lookup still succeeds without any server.`,
	Parameters: ToolParametersSchema{
		Type:     "object",
		Required: []string{"query"},
		Properties: map[string]ParameterSchema{
			"query": {
				Type:        "string",
				Description: "Symbol name or prefix to look up",
			},
		},
	},
	Readonly:      true,
	IsBuiltIn:     true,
	Interruptible: ToolInterruptibilityNever,
	Run: func(args map[string]any, runCtx *ToolRunContext) (ToolRunResult, error) {
		query, _ := args["query"].(string)
		if query == "" || isBlank(query) {
			return "FindSymbol needs a query argument.", nil
		}

		// 层级优先：本地没有更好的来源时先问本地声明索引，只有它未命中才落到语言服务器；
		// 有服务器时服务器保持权威，索引是它未命中后的第二次机会。
		root := workspaceRoot()
		manager := getLspManager()
		running := 0
		if manager != nil {
			started, err := manager.EnsureStarted(root, "")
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
			if layer := lookupLocalSymbols(root, query); len(layer) > 0 {
				contextSentence := strings.Replace(noLanguageServerGuidance, "No language server is configured.", "No language server is configured;", 1)
				return localLayerAnswer(query, layer, contextSentence), nil
			}
			return noLanguageServerGuidance + " No local declaration matches this name; Search or CodebaseSearch can still find uses of the name.", nil
		}

		port, ok := manager.(lspFindSymbolsPort)
		if !ok {
			return noLanguageServerGuidance, nil
		}
		symbols, err := port.FindSymbols(query)
		if err != nil {
			return formatToolError(
				"The language server did not answer the request.",
				err.Error(),
				"retry once, or use Search or CodebaseSearch",
			), nil
		}
		if len(symbols) == 0 {
			if layer := lookupLocalSymbols(root, query); len(layer) > 0 {
				return localLayerAnswer(query, layer, "The language server had no match for this name; these come from the workspace's local declaration index."), nil
			}
			return fmt.Sprintf("No symbol matched %q in the language server, and the local declaration index has no match either.", query), nil
		}

		lines := make([]string, 0, len(symbols))
		for _, symbol := range symbols {
			uri := ""
			where := ""
			if symbol.Location != nil {
				uri = DescribeLSPURI(symbol.Location.URI)
				if symbol.Location.Range != nil && symbol.Location.Range.Start != nil {
					start := symbol.Location.Range.Start
					where = fmt.Sprintf("%s:%d:%d", uri, start.Line+1, start.Character+1)
				} else {
					where = uri
				}
			} else {
				where = DescribeLSPURI("")
			}
			kind := SymbolKindName(symbol.Kind)
			container := ""
			if symbol.ContainerName != "" {
				container = " in " + symbol.ContainerName
			}
			lines = append(lines, fmt.Sprintf("%s %s %s%s", where, kind, symbol.Name, container))
		}
		return fmt.Sprintf("%d symbol(s) for %q:\n%s", len(symbols), query, strings.Join(lines, "\n")), nil
	},
}
