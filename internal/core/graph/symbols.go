// 符号抽取：复用 util.GetSymbolsForFile 的启发式，再补少量常见声明（Go type、TS interface/type/enum、Python class）。
// tree-sitter 后端接入后可直接替换这里，图模型与查询层不受影响。
package graph

import (
	"regexp"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

// extractedSymbol 是归一化后的声明。
type extractedSymbol struct {
	Name  string
	Kind  string // func / method / type / class / const
	Type  string // 原始节点类型，保留给调试与扩展
	Start int    // 1-based
	End   int    // 1-based
}

var extraSymbolPatterns = []struct {
	re   *regexp.Regexp
	kind string
}{
	// Go: type Foo struct / interface / alias
	{regexp.MustCompile(`(?m)^[\t ]*type\s+([A-Za-z_][A-Za-z0-9_]*)\s+(?:struct|interface|\[|[A-Za-z_*\[\]])`), "type"},
	// Go: const/var 块或单行（取首个名字）
	{regexp.MustCompile(`(?m)^[\t ]*(?:const|var)\s+([A-Za-z_][A-Za-z0-9_]*)\b`), "const"},
	// TS: interface / enum / type
	{regexp.MustCompile(`(?m)^[\t ]*(?:export\s+)?(?:declare\s+)?interface\s+([A-Za-z_$][A-Za-z0-9_$]*)`), "type"},
	{regexp.MustCompile(`(?m)^[\t ]*(?:export\s+)?(?:const\s+)?enum\s+([A-Za-z_$][A-Za-z0-9_$]*)`), "type"},
	{regexp.MustCompile(`(?m)^[\t ]*(?:export\s+)?type\s+([A-Za-z_$][A-Za-z0-9_$]*)\s*=`), "type"},
	// Python: class
	{regexp.MustCompile(`(?m)^[\t ]*class\s+([A-Za-z_][A-Za-z0-9_]*)`), "class"},
}

func symbolKindFromType(nodeType, content string) string {
	switch {
	case strings.Contains(nodeType, "function"), strings.Contains(nodeType, "func"), strings.Contains(nodeType, "def"):
		if strings.HasPrefix(strings.TrimSpace(content), "func (") || strings.HasPrefix(strings.TrimSpace(content), "func(") {
			return "method"
		}
		if strings.HasPrefix(strings.TrimSpace(content), "def ") && strings.Contains(strings.SplitN(content, "\n", 2)[0], "self") {
			return "method"
		}
		return "func"
	case strings.Contains(nodeType, "class"):
		return "class"
	case strings.Contains(nodeType, "interface"), strings.Contains(nodeType, "type"):
		return "type"
	case strings.Contains(nodeType, "const"), strings.Contains(nodeType, "var"):
		return "const"
	default:
		return "symbol"
	}
}

// extractSymbols 返回文件里的声明并按（名字+起始行）去重。
func extractSymbols(filePath, contents string) []extractedSymbol {
	out := []extractedSymbol{}
	seen := map[string]struct{}{}
	add := func(name, kind, nodeType string, start, end int) {
		if name == "" || start <= 0 {
			return
		}
		key := name + "@" + itoa(start)
		if _, dup := seen[key]; dup {
			return
		}
		seen[key] = struct{}{}
		out = append(out, extractedSymbol{Name: name, Kind: kind, Type: nodeType, Start: start, End: end})
	}

	// 第一层：util 的启发式（带函数体范围）。
	base, _ := util.GetSymbolsForFile(filePath, contents)
	for _, symbol := range base {
		start := symbol.RangeInFile.Range.Start.Line + 1
		end := symbol.RangeInFile.Range.End.Line
		if end < start {
			end = start
		}
		add(symbol.Name, symbolKindFromType(symbol.Type, symbol.Content), symbol.Type, start, end)
	}

	// 第二层：补充类型/常量/类声明，只取行号（没有完整范围时按单行）。
	for _, pattern := range extraSymbolPatterns {
		for _, loc := range pattern.re.FindAllStringSubmatchIndex(contents, -1) {
			if len(loc) < 4 || loc[2] < 0 {
				continue
			}
			name := contents[loc[2]:loc[3]]
			line := 1 + strings.Count(contents[:loc[0]], "\n")
			add(name, pattern.kind, "declaration", line, line)
		}
	}
	return out
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	buf := [20]byte{}
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
