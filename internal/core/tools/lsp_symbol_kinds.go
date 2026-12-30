// LSP SymbolKind 数字到编辑器展示词的映射。
// 来源：core/tools/lspSymbolKinds.ts
package tools

var symbolKinds = map[int]string{
	1:  "file",
	2:  "module",
	3:  "namespace",
	4:  "package",
	5:  "class",
	6:  "method",
	7:  "property",
	8:  "field",
	9:  "constructor",
	10: "enum",
	11: "interface",
	12: "function",
	13: "variable",
	14: "constant",
	15: "string",
	16: "number",
	17: "boolean",
	18: "array",
	19: "object",
	20: "key",
	21: "null",
	22: "enum member",
	23: "struct",
	24: "event",
	25: "operator",
	26: "type parameter",
}

// SymbolKindName 返回 LSP SymbolKind 数字对应的展示词；未知值回退为 "symbol"。
func SymbolKindName(kind *int) string {
	if kind == nil {
		return "symbol"
	}
	if name, ok := symbolKinds[*kind]; ok {
		return name
	}
	return "symbol"
}
