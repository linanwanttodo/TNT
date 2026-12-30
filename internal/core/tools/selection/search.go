// 延后工具目录搜索：按查询词给工具排序，或按 select: 精确取工具，并限制输出长度。
// 来源：core/tools/selection/search.ts
package selection

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/tools"
)

const (
	// DefaultSearchLimit 是默认返回的匹配数量。
	DefaultSearchLimit = 5
	// MaxSearchLimit 是允许的最大返回数量。
	MaxSearchLimit = 20
)

// 一个结果可能带完整参数 schema，因此整个回答有字符上限。
const maxOutputChars = 12_000

// AvailableToolsProvider 提供宿主可用的运行时工具列表。
// TS 中来自引擎宿主工具表或 getAllAvailableTools；07.3/11.2 落盘后接线，
// nil 时与宿主没有任何工具的情况一样返回空列表。
var AvailableToolsProvider func(isHeadless bool, canDelegate bool) []tools.Tool

var nonAlnumPattern = regexp.MustCompile(`[^a-z0-9]+`)
var selectQueryPattern = regexp.MustCompile(`(?i)^select:(.*)$`)

func queryTokens(query string) []string {
	parts := nonAlnumPattern.Split(strings.ToLower(query), -1)
	tokens := make([]string, 0, len(parts))
	for _, part := range parts {
		if len(part) >= 2 {
			tokens = append(tokens, part)
		}
	}
	return tokens
}

func scoreTool(tool tools.Tool, query string, tokens []string) int {
	name := strings.ToLower(tool.Name)
	description := strings.ToLower(tool.Description)
	score := 0
	if strings.Contains(name, query) {
		score += 8
	}
	if strings.Contains(description, query) {
		score += 4
	}
	for _, token := range tokens {
		if strings.Contains(name, token) {
			score += 3
		} else if strings.Contains(description, token) {
			score += 1
		}
	}
	return score
}

// RankTools 按查询词给目录排序：名字命中高于描述命中，因为名字才是模型要调的。
func RankTools(items []tools.Tool, query string, limit int) []tools.Tool {
	normalized := strings.ToLower(strings.TrimSpace(query))
	ordered := sortToolsByName(items)
	if normalized == "" {
		if limit < 0 {
			limit = 0
		}
		if limit > len(ordered) {
			limit = len(ordered)
		}
		return ordered[:limit]
	}

	tokens := queryTokens(normalized)
	type scored struct {
		tool  tools.Tool
		score int
	}
	entries := make([]scored, 0, len(ordered))
	for _, tool := range ordered {
		score := scoreTool(tool, normalized, tokens)
		if score > 0 {
			entries = append(entries, scored{tool: tool, score: score})
		}
	}
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].score != entries[j].score {
			return entries[i].score > entries[j].score
		}
		return entries[i].tool.Name < entries[j].tool.Name
	})
	if limit < 0 {
		limit = 0
	}
	if limit > len(entries) {
		limit = len(entries)
	}
	out := make([]tools.Tool, 0, limit)
	for _, entry := range entries[:limit] {
		out = append(out, entry.tool)
	}
	return out
}

func summarySentence(description string) string {
	trimmed := strings.Join(strings.Fields(strings.TrimSpace(description)), " ")
	end := strings.Index(trimmed, ". ")
	if end == -1 {
		return trimmed
	}
	return trimmed[:end+1]
}

func clampLimit(value any) int {
	if value == nil {
		return DefaultSearchLimit
	}
	var parsed float64
	switch v := value.(type) {
	case float64:
		parsed = v
	case float32:
		parsed = float64(v)
	case int:
		parsed = float64(v)
	case int64:
		parsed = float64(v)
	case string:
		number, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
		if err != nil {
			return DefaultSearchLimit
		}
		parsed = number
	case bool:
		if v {
			parsed = 1
		} else {
			parsed = 0
		}
	default:
		return DefaultSearchLimit
	}
	if math.IsNaN(parsed) || math.IsInf(parsed, 0) || parsed < 1 {
		return DefaultSearchLimit
	}
	floored := int(math.Floor(parsed))
	if floored > MaxSearchLimit {
		return MaxSearchLimit
	}
	return floored
}

func jsonQuote(value string) string {
	encoded, err := json.Marshal(value)
	if err != nil {
		return `"` + value + `"`
	}
	return string(encoded)
}

func formatIntWithCommas(value int) string {
	text := strconv.Itoa(value)
	if len(text) <= 3 {
		return text
	}
	negative := strings.HasPrefix(text, "-")
	if negative {
		text = text[1:]
	}
	var parts []string
	for len(text) > 3 {
		parts = append([]string{text[len(text)-3:]}, parts...)
		text = text[:len(text)-3]
	}
	parts = append([]string{text}, parts...)
	joined := strings.Join(parts, ",")
	if negative {
		return "-" + joined
	}
	return joined
}

// FormatToolMatches 渲染目录搜索结果文本。
func FormatToolMatches(matches []tools.Tool, total int, query string) string {
	if len(matches) == 0 {
		if total == 0 {
			return "No deferred tools are available in this session."
		}
		return fmt.Sprintf(
			"No deferred tool matches %s. %d tools are deferred; call this again with a broader query or an empty one to list them.",
			jsonQuote(query), total,
		)
	}

	var header string
	if query != "" {
		header = fmt.Sprintf(
			"%d of %d deferred tools match %s. Call a name below directly with the parameters shown.",
			len(matches), total, jsonQuote(query),
		)
	} else {
		header = fmt.Sprintf(
			"%d of %d deferred tools, in name order. Call a name below directly with the parameters shown.",
			len(matches), total,
		)
	}

	output := header
	for _, tool := range matches {
		params, err := json.Marshal(tool.Parameters)
		if err != nil {
			params = []byte("{}")
		}
		entry := "\n\n" + tool.Name + "\n" + summarySentence(tool.Description) + "\nparameters: " + string(params)
		if len(output)+len(entry) > maxOutputChars {
			output += fmt.Sprintf(
				"\n\n[output capped at %s characters; narrow the query to see the rest]",
				formatIntWithCommas(maxOutputChars),
			)
			break
		}
		output += entry
	}
	return output
}

// MatchDeferredTools 解析查询：select: 精确按名取工具，其余按词排序。
func MatchDeferredTools(items []tools.Tool, query string, limit int) []tools.Tool {
	trimmed := strings.TrimSpace(query)
	match := selectQueryPattern.FindStringSubmatch(trimmed)
	if match == nil {
		return RankTools(items, query, limit)
	}
	names := make([]string, 0)
	for _, raw := range strings.Split(match[1], ",") {
		name := strings.ToLower(strings.TrimSpace(raw))
		if name != "" {
			names = append(names, name)
		}
	}
	byName := make(map[string]tools.Tool, len(items))
	for _, tool := range items {
		key := strings.ToLower(tool.Name)
		if _, exists := byName[key]; !exists {
			byName[key] = tool
		}
	}
	matched := make([]tools.Tool, 0)
	seen := make(map[string]struct{})
	for _, name := range names {
		tool, ok := byName[name]
		if ok {
			if _, dup := seen[name]; !dup {
				seen[name] = struct{}{}
				matched = append(matched, tool)
			}
		}
		if len(matched) >= limit {
			break
		}
	}
	return matched
}

// ToolSearchTool 是目录搜索工具的运行时定义。
var ToolSearchTool = tools.Tool{
	Name:        ToolSearchName,
	DisplayName: "Tool Search",
	Description: `Find the tools this request withheld and get their full parameter schema.
Situational built-ins (web, GUI, notebook, LSP and similar) and connected MCP tools are listed under "Deferred tools" instead of being attached to the request. Search here before concluding a capability is missing, then call the returned name directly.
Query with the capability you need, such as "search the web" or "create an issue". Prefix with select: and comma-separate exact names to load those. An empty query lists the deferred tools by name. Results rank a name match above a description match.`,
	Parameters: tools.ToolParametersSchema{
		Type:     "object",
		Required: []string{"query"},
		Properties: map[string]tools.ParameterSchema{
			"query": {
				Type:        "string",
				Description: "What the tool should do. Use an empty string to list every connected MCP tool.",
			},
			"limit": {
				Type:        "number",
				Description: fmt.Sprintf("Maximum results to return, default %d and at most %d.", DefaultSearchLimit, MaxSearchLimit),
			},
		},
	},
	Readonly:      true,
	IsBuiltIn:     true,
	Interruptible: tools.ToolInterruptibilityNever,
	Run: func(args map[string]any, _ *tools.ToolRunContext) (tools.ToolRunResult, error) {
		query := ""
		if value, ok := args["query"].(string); ok {
			query = strings.TrimSpace(value)
		}
		available := make([]tools.Tool, 0)
		if AvailableToolsProvider != nil {
			available = AvailableToolsProvider(false, true)
		}
		deferred := make([]tools.Tool, 0)
		for _, tool := range available {
			if IsDeferredTool(tool) {
				deferred = append(deferred, tool)
			}
		}
		matches := MatchDeferredTools(deferred, query, clampLimit(args["limit"]))
		return FormatToolMatches(matches, len(deferred), query), nil
	},
}

// init 把目录搜索工具注入内置工具清单（TS 在 allBuiltIns.ts 直接引用；
// Go 因包循环改为由 selection 包注册）。
func init() {
	tools.SetToolSearchToolHook(func() *tools.Tool {
		tool := ToolSearchTool
		return &tool
	})
}
