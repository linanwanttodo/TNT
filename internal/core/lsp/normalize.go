// 文件用途：把各语言服务器方言的答案归一成 CLI 使用的形状（符号大纲、位置、
// 调用层级、补全项、hover 文本）。CLI 只读这些子集，不依赖服务器具体实现。
// 来源：core/lsp/normalize.ts
package lsp

import (
	"fmt"
	"strconv"
	"strings"
)

const (
	maxOutlineSymbols = 200
	maxOutlineDepth   = 6
)

// asMap 把 JSON 对象断言为 map；非对象返回 nil。
func asMap(value any) map[string]any {
	if typed, ok := value.(map[string]any); ok {
		return typed
	}
	return nil
}

// asSlice 把 JSON 数组断言为 []any；非数组返回 nil。
func asSlice(value any) []any {
	if typed, ok := value.([]any); ok {
		return typed
	}
	return nil
}

// jsString 近似 JS 的 String(v)（用于把缺失/数字字段转成展示名）。
func jsString(value any, fallback string) string {
	if value == nil {
		return fallback
	}
	switch typed := value.(type) {
	case string:
		return typed
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case int:
		return strconv.Itoa(typed)
	case bool:
		if typed {
			return "true"
		}
		return "false"
	default:
		return fmt.Sprint(typed)
	}
}

func oneBased(value any) *int {
	switch typed := value.(type) {
	case float64:
		v := int(typed) + 1
		return &v
	case int:
		v := typed + 1
		return &v
	}
	return nil
}

func numberValue(value any) (int, bool) {
	switch typed := value.(type) {
	case float64:
		return int(typed), true
	case int:
		return typed, true
	case int64:
		return int(typed), true
	case *int:
		// 进程内的诊断对象直接带着 *int（client.go 的 LspDiagnostic），无需再转换。
		if typed != nil {
			return *typed, true
		}
	}
	return 0, false
}

// flattenDocumentSymbols 把层级 DocumentSymbol 树或扁平 SymbolInformation 列表
// 展平成带 depth 的大纲。
func FlattenDocumentSymbols(answer []any) []LspDocumentSymbol {
	outline := []LspDocumentSymbol{}
	var visit func(item map[string]any, depth int)
	visit = func(item map[string]any, depth int) {
		if len(outline) >= maxOutlineSymbols || depth > maxOutlineDepth {
			return
		}
		start := mapOf2(asMap(item["selectionRange"]), "start")
		if start == nil {
			start = mapOf2(mapOf2(asMap(item["location"]), "range"), "start")
		}
		if start == nil {
			start = mapOf2(asMap(item["range"]), "start")
		}
		entry := LspDocumentSymbol{
			Name:  jsString(item["name"], "unnamed"),
			Depth: depth,
		}
		if kind, ok := numberValue(item["kind"]); ok {
			entry.Kind = &kind
		}
		entry.Line = oneBased(start["line"])
		entry.Character = oneBased(start["character"])
		outline = append(outline, entry)
		if children := asSlice(item["children"]); children != nil {
			for _, child := range children {
				if childMap := asMap(child); childMap != nil {
					visit(childMap, depth+1)
				}
			}
		}
	}
	for _, item := range answer {
		if itemMap := asMap(item); itemMap != nil {
			visit(itemMap, 0)
		}
	}
	return outline
}

// NormalizeLocations 把 Location、Location[] 或 LocationLink[] 统一成同一形状。
func NormalizeLocations(answer any) []LspLocation {
	locations := []LspLocation{}
	var items []any
	if answer != nil {
		if slice := asSlice(answer); slice != nil {
			items = slice
		} else {
			items = []any{answer}
		}
	}
	for _, item := range items {
		itemMap := asMap(item)
		if itemMap == nil {
			continue
		}
		if targetURI, ok := itemMap["targetUri"].(string); ok {
			rng := itemMap["targetSelectionRange"]
			if rng == nil {
				rng = itemMap["targetRange"]
			}
			locations = append(locations, LspLocation{URI: targetURI, Range: rng})
		} else if uri, ok := itemMap["uri"].(string); ok {
			locations = append(locations, LspLocation{URI: uri, Range: itemMap["range"]})
		}
	}
	return locations
}

// NormalizeCallHierarchy 把 incoming/outgoing 的原始答案转成调用点列表。
func NormalizeCallHierarchy(item map[string]any, answer any, direction string) LspCallHierarchy {
	sites := []LspCallSite{}
	if calls := asSlice(answer); calls != nil {
		for _, rawCall := range calls {
			call := asMap(rawCall)
			if direction == "incoming" {
				from := map[string]any{}
				if call != nil {
					if typed := asMap(call["from"]); typed != nil {
						from = typed
					}
				}
				var rangeStart map[string]any
				if ranges := asSlice(call["fromRanges"]); ranges != nil && len(ranges) > 0 {
					rangeStart = mapOf2(asMap(ranges[0]), "start")
				}
				sites = append(sites, LspCallSite{
					Name:      jsString(from["name"], "unnamed"),
					URI:       stringOrEmpty(from["uri"]),
					Line:      oneBased(rangeStart["line"]),
					Character: oneBased(rangeStart["character"]),
				})
			} else {
				to := map[string]any{}
				if call != nil {
					if typed := asMap(call["to"]); typed != nil {
						to = typed
					}
				}
				start := mapOf2(asMap(to["selectionRange"]), "start")
				if start == nil {
					start = mapOf2(asMap(to["range"]), "start")
				}
				sites = append(sites, LspCallSite{
					Name:      jsString(to["name"], "unnamed"),
					URI:       stringOrEmpty(to["uri"]),
					Line:      oneBased(start["line"]),
					Character: oneBased(start["character"]),
				})
			}
		}
	}
	return LspCallHierarchy{
		Symbol:    jsString(item["name"], "symbol"),
		Direction: direction,
		Sites:     sites,
	}
}

// mapOf2 读取 map[key] 并断言为 map。
func mapOf2(value map[string]any, key string) map[string]any {
	if value == nil {
		return nil
	}
	return asMap(value[key])
}

func stringOrEmpty(value any) string {
	if text, ok := value.(string); ok {
		return text
	}
	return ""
}

// LspCompletionItem 是归一后的补全项。
type LspCompletionItem struct {
	Label  string `json:"label"`
	Kind   *int   `json:"kind,omitempty"`
	Detail string `json:"detail,omitempty"`
}

// CompletionKinds 是 CompletionItemKind 的名称表，只列出值得展示的几项。
var CompletionKinds = map[int]string{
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

// NormalizeCompletion 处理裸列表或带 isIncomplete 的包装列表。
func NormalizeCompletion(answer any) []LspCompletionItem {
	if answer == nil {
		return []LspCompletionItem{}
	}
	var items []any
	if slice := asSlice(answer); slice != nil {
		items = slice
	} else if itemsField := asSlice(asMap(answer)["items"]); itemsField != nil {
		items = itemsField
	}
	normalized := []LspCompletionItem{}
	for _, rawItem := range items {
		entry := asMap(rawItem)
		if entry == nil {
			continue
		}
		label, ok := entry["label"].(string)
		if !ok {
			continue
		}
		item := LspCompletionItem{Label: label}
		if kind, ok := numberValue(entry["kind"]); ok {
			item.Kind = &kind
		}
		if detail, ok := entry["detail"].(string); ok {
			item.Detail = detail
		}
		normalized = append(normalized, item)
	}
	return normalized
}

// RenderHover 处理字符串、MarkupContent 或它们的列表；空结果返回 nil。
func RenderHover(answer any) *string {
	answerMap := asMap(answer)
	if answerMap == nil {
		return nil
	}
	contents := answerMap["contents"]
	if text, ok := contents.(string); ok {
		trimmed := strings.TrimSpace(text)
		if trimmed == "" {
			return nil
		}
		return &trimmed
	}
	if items := asSlice(contents); items != nil {
		parts := []string{}
		for _, entry := range items {
			if rendered := RenderHover(map[string]any{"contents": entry}); rendered != nil {
				parts = append(parts, *rendered)
			}
		}
		joined := strings.Join(parts, "\n")
		if joined == "" {
			return nil
		}
		return &joined
	}
	if contentsMap := asMap(contents); contentsMap != nil {
		if value, ok := contentsMap["value"].(string); ok {
			trimmed := strings.TrimSpace(value)
			if trimmed == "" {
				return nil
			}
			return &trimmed
		}
	}
	return nil
}

// LspTextEdit 是一次文本替换；行列坐标保持 LSP 的 0 计数。
type LspTextEdit struct {
	StartLine      int
	StartCharacter int
	EndLine        int
	EndCharacter   int
	NewText        string
}

// LspWorkspaceEdit 是归一后的工作区编辑：按文件 URI 归类文本替换。
type LspWorkspaceEdit struct {
	Changes map[string][]LspTextEdit
}

func parseTextEdit(raw any) (LspTextEdit, bool) {
	entry := asMap(raw)
	if entry == nil {
		return LspTextEdit{}, false
	}
	newText, ok := entry["newText"].(string)
	if !ok {
		return LspTextEdit{}, false
	}
	rng := asMap(entry["range"])
	start := mapOf2(rng, "start")
	end := mapOf2(rng, "end")
	if start == nil || end == nil {
		return LspTextEdit{}, false
	}
	startLine, ok1 := numberValue(start["line"])
	startChar, ok2 := numberValue(start["character"])
	endLine, ok3 := numberValue(end["line"])
	endChar, ok4 := numberValue(end["character"])
	if !ok1 || !ok2 || !ok3 || !ok4 {
		return LspTextEdit{}, false
	}
	return LspTextEdit{
		StartLine:      startLine,
		StartCharacter: startChar,
		EndLine:        endLine,
		EndCharacter:   endChar,
		NewText:        newText,
	}, true
}

func appendTextEdits(changes map[string][]LspTextEdit, uri string, rawEdits any) {
	if uri == "" {
		return
	}
	for _, raw := range asSlice(rawEdits) {
		if edit, ok := parseTextEdit(raw); ok {
			changes[uri] = append(changes[uri], edit)
		}
	}
}

// NormalizeWorkspaceEdit 解析 textDocument/rename 的 WorkspaceEdit：
// changes 与 documentChanges 两种形态合并成同一张表，文件操作类变更忽略。
func NormalizeWorkspaceEdit(answer any) *LspWorkspaceEdit {
	root := asMap(answer)
	if root == nil {
		return nil
	}
	changes := map[string][]LspTextEdit{}
	if rawChanges := asMap(root["changes"]); rawChanges != nil {
		for uri, rawEdits := range rawChanges {
			appendTextEdits(changes, uri, rawEdits)
		}
	}
	for _, item := range asSlice(root["documentChanges"]) {
		entry := asMap(item)
		if entry == nil {
			continue
		}
		textDocument := asMap(entry["textDocument"])
		if textDocument == nil {
			continue
		}
		appendTextEdits(changes, stringOrEmpty(textDocument["uri"]), entry["edits"])
	}
	if len(changes) == 0 {
		return nil
	}
	return &LspWorkspaceEdit{Changes: changes}
}
