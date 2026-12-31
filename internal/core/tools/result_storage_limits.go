// 工具结果字符上限：读取类留更多空间，搜索类与写类收紧，超限结果交给落盘层处理。
package tools

// DEFAULT_MAX_RESULT_SIZE_CHARS 是未单独声明上限工具的结果字符上限。
const DEFAULT_MAX_RESULT_SIZE_CHARS = 25_000

// toolResultSizeCaps 是各工具的结果字符上限（工具注册表的一部分）。
var toolResultSizeCaps = map[string]int{
	"Read":               40_000,
	"Bash":               30_000,
	"CheckBackgroundJob": 30_000,
	"Search":             12_000,
	"Grep":               12_000,
	"Glob":               12_000,
	"List":               12_000,
	"AstSearch":          12_000,
	"CodebaseSearch":     12_000,
	"Fetch":              20_000,
	"WebSearch":          20_000,
	"Edit":               4_000,
	"Write":              4_000,
	"MultiEdit":          4_000,
}

// MaxResultSizeCharsForTool 返回某工具的结果字符上限。
func MaxResultSizeCharsForTool(toolName string) int {
	if limit, ok := toolResultSizeCaps[toolName]; ok {
		return limit
	}
	return DEFAULT_MAX_RESULT_SIZE_CHARS
}
