// 文件用途：ContextSearch 工具：在大输出本地索引（会话工具结果缓存与全局落盘目录）里
// 检索、列目录或按行段读取；只把命中的行带进上下文，完整输出留在本地。
package tools

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

const (
	contextSearchMaxResults   = 50
	contextSearchDefaultLimit = 20
	contextSearchOutputChars  = 8000
	contextSearchReadLines    = 200
	contextSearchSnippetChars = 200
)

type indexedToolOutput struct {
	ID       string
	ToolName string
	Path     string
	Chars    int
	Created  string
}

// indexedToolOutputs 汇总可检索的大输出：当前会话缓存条目与全局落盘文件，最新优先。
func indexedToolOutputs() []indexedToolOutput {
	out := make([]indexedToolOutput, 0)
	if cache := CurrentSessionToolResultCache(); cache != nil {
		for _, entry := range cache.Entries() {
			if info, err := os.Stat(entry.Path); err != nil || !info.Mode().IsRegular() {
				continue
			}
			out = append(out, indexedToolOutput{
				ID:       entry.ID,
				ToolName: entry.ToolName,
				Path:     entry.Path,
				Chars:    entry.Bytes,
				Created:  entry.CreatedAt,
			})
		}
	}
	spillDir := filepath.Join(util.GlobalDir(""), "cache", "tool-output")
	if entries, err := os.ReadDir(spillDir); err == nil {
		for _, entry := range entries {
			name := entry.Name()
			if !spillFileRE.MatchString(name) {
				continue
			}
			full := filepath.Join(spillDir, name)
			info, statErr := os.Lstat(full)
			if statErr != nil || !info.Mode().IsRegular() {
				continue
			}
			out = append(out, indexedToolOutput{
				ID:       strings.TrimSuffix(name, ".txt"),
				ToolName: "tool",
				Path:     full,
				Chars:    int(info.Size()),
				Created:  info.ModTime().UTC().Format("2006-01-02T15:04:05.000Z"),
			})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Created > out[j].Created })
	return out
}

func findIndexedToolOutput(ref string) *indexedToolOutput {
	sources := indexedToolOutputs()
	uriID := ParseToolResultURI(ref)
	for index := range sources {
		source := &sources[index]
		if source.Path == ref || source.ID == ref || (uriID != nil && source.ID == *uriID) {
			return source
		}
		if base := filepath.Base(source.Path); base == ref || strings.TrimSuffix(base, ".txt") == ref {
			return source
		}
	}
	return nil
}

func clampQueryLine(line string, query string) string {
	if len([]rune(line)) <= contextSearchSnippetChars {
		return line
	}
	runes := []rune(line)
	at := strings.Index(strings.ToLower(line), strings.ToLower(query))
	if at < 0 {
		return string(runes[:contextSearchSnippetChars]) + "…"
	}
	offset := len([]rune(line[:at]))
	start := max(0, offset-contextSearchSnippetChars/3)
	end := min(len(runes), start+contextSearchSnippetChars)
	return string(runes[start:end])
}

// lineMatchesQuery 判断一行是否命中查询：整句命中或所有词都出现。
func lineMatchesQuery(line string, query string) bool {
	lower := strings.ToLower(line)
	if strings.Contains(lower, query) {
		return true
	}
	for _, term := range strings.Fields(query) {
		if term != "" && !strings.Contains(lower, term) {
			return false
		}
	}
	return true
}

func searchIndexedOutputs(query string, limit int) string {
	query = strings.ToLower(strings.TrimSpace(query))
	if query == "" {
		return ""
	}
	sources := indexedToolOutputs()
	if len(sources) == 0 {
		return "No large tool outputs are indexed in this session yet."
	}
	totalMatches := 0
	lines := make([]string, 0, 16)
	used := 0
	for _, source := range sources {
		data, err := os.ReadFile(source.Path)
		if err != nil {
			continue
		}
		matches := 0
		for index, raw := range strings.Split(string(data), "\n") {
			if !lineMatchesQuery(raw, query) {
				continue
			}
			totalMatches++
			matches++
			entry := fmt.Sprintf("[%s] %s:%d: %s", source.ID, source.ToolName, index+1, clampQueryLine(raw, query))
			if len(lines) >= 0 && used+len(entry)+1 > contextSearchOutputChars {
				continue
			}
			lines = append(lines, entry)
			used += len(entry) + 1
			if totalMatches >= limit {
				break
			}
		}
		if totalMatches >= limit {
			break
		}
	}
	if totalMatches == 0 {
		return fmt.Sprintf("No lines matched %q in %d indexed outputs. Use action \"list\" to see them, or action \"read\" with a specific id.", query, len(sources))
	}
	header := fmt.Sprintf("%d matching line(s) across %d indexed output(s) (showing up to %d):", totalMatches, len(sources), limit)
	return header + "\n" + strings.Join(lines, "\n")
}

func listIndexedOutputs() string {
	sources := indexedToolOutputs()
	if len(sources) == 0 {
		return "No large tool outputs are indexed in this session yet."
	}
	lines := make([]string, 0, len(sources)+1)
	lines = append(lines, fmt.Sprintf("%d indexed large output(s):", len(sources)))
	for _, source := range sources {
		lines = append(lines, fmt.Sprintf("- %s  tool=%s  chars=%s  %s", source.ID, source.ToolName, formatLocaleNumber(int64(source.Chars)), source.Path))
	}
	return strings.Join(lines, "\n")
}

func readIndexedOutput(ref string, startLine, endLine int) string {
	if strings.TrimSpace(ref) == "" {
		return "Error: action \"read\" needs an id or tnt-result:// reference (see action \"list\")."
	}
	source := findIndexedToolOutput(ref)
	if source == nil {
		return fmt.Sprintf("Error: no indexed large output matches %q. Use action \"list\" to see available ids.", ref)
	}
	if cache := CurrentSessionToolResultCache(); cache != nil {
		cache.Touch(ToolResultURI(source.ID))
	}
	data, err := os.ReadFile(source.Path)
	if err != nil {
		return fmt.Sprintf("Error: could not read indexed output %s: %v", source.ID, err)
	}
	all := strings.Split(string(data), "\n")
	if len(all) > 0 && all[len(all)-1] == "" {
		all = all[:len(all)-1]
	}
	if startLine < 1 {
		startLine = 1
	}
	if endLine <= 0 {
		endLine = startLine + contextSearchReadLines - 1
	}
	if endLine < startLine {
		endLine = startLine
	}
	if endLine > len(all) {
		endLine = len(all)
	}
	out := make([]string, 0, endLine-startLine+2)
	out = append(out, fmt.Sprintf("[%s] %s lines %d-%d of %d:", source.ID, source.ToolName, startLine, endLine, len(all)))
	used := 0
	for lineNo := startLine; lineNo <= endLine; lineNo++ {
		entry := fmt.Sprintf("%d: %s", lineNo, all[lineNo-1])
		if used+len(entry)+1 > contextSearchOutputChars-200 && len(out) > 1 {
			out = append(out, fmt.Sprintf("[stopped at line %d: output budget reached; continue with start_line=%d]", lineNo-1, lineNo))
			break
		}
		out = append(out, entry)
		used += len(entry) + 1
	}
	return strings.Join(out, "\n")
}

// ContextSearchTool 是 ContextSearch 工具定义。
var ContextSearchTool = &Tool{
	Name:        "ContextSearch",
	DisplayName: "Context Search",
	Description: `Search the local index of large tool outputs that were saved to disk because they were too big to keep in the conversation, without loading the whole output into context.
- action="search" (default) with query: returns matching lines with id, tool and line number.
- action="read" with id (or tnt-result://<id>) and optional start_line/end_line: returns that slice of the saved output.
- action="list": lists the indexed outputs with their ids, tools and sizes.
Use this instead of re-running an expensive command or reading a huge file back whole. Inside a Code script, tools.ContextSearch({query: "..."}) composes the same search.`,
	Parameters: ToolParametersSchema{
		Type:     "object",
		Required: []string{},
		Properties: map[string]ParameterSchema{
			"action": {
				Type:        "string",
				Enum:        []string{"search", "read", "list"},
				Description: `"search" (default), "read" or "list"`,
			},
			"query": {
				Type:        "string",
				Description: "Words or phrase to find in the saved outputs",
			},
			"id": {
				Type:        "string",
				Description: "Indexed output id, file name, path or tnt-result:// reference to read",
			},
			"start_line": {
				Type:        "number",
				Description: "First line to return for action=\"read\" (1-based, default 1)",
			},
			"end_line": {
				Type:        "number",
				Description: "Last line to return for action=\"read\" (default start_line+199)",
			},
			"n": {
				Type:        "number",
				Description: "Maximum matching lines for action=\"search\" (default 20, max 50)",
			},
		},
	},
	Readonly:      true,
	IsBuiltIn:     true,
	Interruptible: ToolInterruptibilitySignal,
	Run: func(args map[string]any, runCtx *ToolRunContext) (ToolRunResult, error) {
		action := strings.ToLower(strings.TrimSpace(fmt.Sprint(valueOrEmpty(args["action"]))))
		if action == "" {
			action = "search"
		}
		switch action {
		case "list":
			return listIndexedOutputs(), nil
		case "read":
			ref := strings.TrimSpace(fmt.Sprint(valueOrEmpty(args["id"])))
			if ref == "" {
				ref = strings.TrimSpace(fmt.Sprint(valueOrEmpty(args["ref"])))
			}
			startLine := 1
			if value, ok := asFloat(args["start_line"]); ok && !math.IsNaN(value) && value > 0 {
				startLine = int(value)
			}
			endLine := 0
			if value, ok := asFloat(args["end_line"]); ok && !math.IsNaN(value) && value > 0 {
				endLine = int(value)
			}
			return readIndexedOutput(ref, startLine, endLine), nil
		case "search":
			query := strings.TrimSpace(fmt.Sprint(valueOrEmpty(args["query"])))
			if query == "" {
				return "Error: action \"search\" needs a query.", nil
			}
			limit := contextSearchDefaultLimit
			if value, ok := asFloat(args["n"]); ok && !math.IsNaN(value) && !math.IsInf(value, 0) && value > 0 {
				limit = int(value)
			}
			if limit > contextSearchMaxResults {
				limit = contextSearchMaxResults
			}
			return searchIndexedOutputs(query, limit), nil
		default:
			return fmt.Sprintf("Error: unknown action %q; use search, read or list.", action), nil
		}
	},
}
