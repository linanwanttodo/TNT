// 请求侧工具延后策略：MCP 与情境型内置工具的 schema 超出窗口占比时，
// 改由 ToolSearch 目录按需提供，其余工具保持内联。
// 来源：core/tools/selection/deferral.ts
package selection

import (
	"encoding/json"
	"math"
	"os"
	"sort"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/tools"
)

// ToolSearchName 是工具搜索目录工具的名字。
const ToolSearchName = "ToolSearch"

// coreBuiltinTools 是每个请求默认内联的最小工具集：读写、编辑、命令与按需检索。
// 其余内置工具（搜索、待办、计划、子代理、网络、图形界面等）由 ToolSearch 目录按需给出 schema。
var coreBuiltinTools = map[string]struct{}{
	"Read": {}, "Write": {}, "Edit": {}, "Bash": {}, ToolSearchName: {}, "Manual": {},
}

// CoreBuiltinTools 暴露默认内联的核心工具集合（只读检查用）。
var CoreBuiltinTools = coreBuiltinTools

// largeTaskBuiltinTools 是跨文件/重构/长流程任务额外内联的工程工具：
// 计划、子代理、任务、后台检查、验证与代码库检索。
var largeTaskBuiltinTools = map[string]struct{}{
	"Search": {}, "Glob": {}, "Todo": {},
	"EnterPlanMode": {}, "ExitPlanMode": {}, "UpdatePlan": {},
	"Subagent": {}, "ListSubagents": {}, "SendMessage": {},
	"TaskCreate": {}, "TaskGet": {}, "TaskList": {}, "TaskUpdate": {}, "TaskOutput": {}, "TaskStop": {},
	"AssignTeamModel": {}, "SummonTeam": {}, "Peer": {}, "Workflow": {},
	"CheckBackgroundJob": {}, "AskQuestion": {}, "Skills": {}, "Advisor": {},
	"MultiEdit": {}, "ApplyPatch": {}, "CodebaseSearch": {}, "AstSearch": {},
	"ContextSearch": {}, "SessionSearch": {}, "Diff": {}, "Checklist": {}, "Code": {},
	"WebSearch": {}, "Fetch": {},
}

func isDeferredBuiltin(name string) bool { return isDeferredBuiltinFor(name, false, false) }

func isDeferredBuiltinFor(name string, largeTask, fullMode bool) bool {
	if fullMode || IsMcpTool(name) {
		return false
	}
	if _, core := coreBuiltinTools[name]; core {
		return false
	}
	if largeTask {
		if _, extra := largeTaskBuiltinTools[name]; extra {
			return false
		}
	}
	return true
}

const builtinDeferralEnv = "TNT_DEFER_BUILTIN_TOOLS"
const maxSignatureChars = 160
const maxSentenceChars = 120
const mcpNamePrefix = "mcp__"

// 延后阈值与上下文窗口成比例，随模型窗口而不是固定工具数变化。
const deferralContextShare = 0.1
const approxCharsPerToken = 4
const defaultContextWindow = 200_000

// 下限防止极小窗口下为几百 token 就触发延后。
const minDeferredTokens = 1_000

// DeferralOptions 是延后决策的可选输入。
type DeferralOptions struct {
	// ContextWindow 是模型上下文窗口；nil 表示未知，使用默认 200k。
	ContextWindow *int
	// LargeTask 为大任务额外内联计划、子代理、任务与验证工具，
	// 情境型工具（图形界面、语言服务器、笔记本）仍留在目录里。
	LargeTask bool
	// FullMode 内联全部内置工具（全量模式）。
	FullMode bool
}

// DelegationToolNames 是达到委托深度上限的运行不应看到的工具。
// SendMessage 保留：子代理仍需向父代理询问输入。
var delegationToolNames = map[string]struct{}{
	"Subagent": {}, "ListSubagents": {}, "AssignTeamModel": {}, "SummonTeam": {},
	"TaskCreate": {}, "TaskGet": {}, "TaskList": {}, "TaskUpdate": {},
	"TaskOutput": {}, "TaskStop": {},
}

// DelegationToolNames 暴露委托工具集合。
var DelegationToolNames = delegationToolNames

// WithoutDelegationTools 在不可再委托时去掉委托类工具。
func WithoutDelegationTools(items []tools.Tool, canDelegate bool) []tools.Tool {
	if canDelegate {
		out := make([]tools.Tool, len(items))
		copy(out, items)
		return out
	}
	out := make([]tools.Tool, 0, len(items))
	for _, tool := range items {
		if _, ok := delegationToolNames[tool.Name]; !ok {
			out = append(out, tool)
		}
	}
	return out
}

// IsMcpTool 判断工具名是否属于 MCP 工具。
func IsMcpTool(name string) bool {
	return strings.HasPrefix(name, mcpNamePrefix)
}

// builtinDeferralEnabled 是内置工具延后的独立开关，关闭后只是把内置 schema
// 全部内联，不影响 MCP 延后策略。
func builtinDeferralEnabled() bool {
	value := strings.ToLower(strings.TrimSpace(os.Getenv(builtinDeferralEnv)))
	return !(value == "0" || value == "false" || value == "off")
}

// IsDeferredTool 判断工具是否默认藏在目录后：MCP 与核心集以外的内置工具。
func IsDeferredTool(tool tools.Tool) bool {
	if IsMcpTool(tool.Name) {
		return true
	}
	return builtinDeferralEnabled() && isDeferredBuiltin(tool.Name)
}

func renderFieldType(schema tools.ParameterSchema) string {
	if schema.Type == "array" {
		itemType := "unknown"
		if schema.Items != nil && schema.Items.Type != "" {
			itemType = schema.Items.Type
		}
		return "array<" + itemType + ">"
	}
	if schema.Type != "" {
		return schema.Type
	}
	return "unknown"
}

// BuildToolSignature 渲染 `{query: string, limit?: number}` 形式的签名。
func BuildToolSignature(parameters tools.ToolParametersSchema) *string {
	required := make(map[string]struct{}, len(parameters.Required))
	for _, name := range parameters.Required {
		required[name] = struct{}{}
	}
	names := make([]string, 0, len(parameters.Properties))
	for name := range parameters.Properties {
		names = append(names, name)
	}
	sort.Strings(names)
	fields := make([]string, 0, len(names))
	for _, name := range names {
		marker := "?"
		if _, ok := required[name]; ok {
			marker = ""
		}
		fields = append(fields, name+marker+": "+renderFieldType(parameters.Properties[name]))
	}
	if len(fields) == 0 {
		return nil
	}
	body := ""
	for _, field := range fields {
		next := field
		if body != "" {
			next = body + ", " + field
		}
		if body != "" && len(next) > maxSignatureChars {
			truncated := "{" + body + ", …}"
			return &truncated
		}
		body = next
	}
	full := "{" + body + "}"
	return &full
}

func firstSentence(description string) string {
	compact := strings.TrimSpace(description)
	compact = strings.Join(strings.Fields(compact), " ")
	end := -1
	for i := 0; i < len(compact); i++ {
		if compact[i] == '.' && (i+1 == len(compact) || compact[i+1] == ' ' || compact[i+1] == '\n') {
			end = i
			break
		}
		if compact[i] == '\n' {
			end = i
			break
		}
	}
	sentence := compact
	if end != -1 {
		sentence = compact[:minInt(end+1, len(compact))]
	}
	sentence = strings.TrimSpace(sentence)
	if len(sentence) > maxSentenceChars {
		cut := strings.TrimRight(sentence[:maxSentenceChars-1], " \t")
		return cut + "…"
	}
	return sentence
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// BuildDeferredIndex 只列出隐藏工具名，作为目录工具描述里的紧凑索引；
// 完整签名由 ToolSearch 查询结果按需返回。
func BuildDeferredIndex(items []tools.Tool) string {
	sorted := make([]tools.Tool, len(items))
	copy(sorted, items)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Name < sorted[j].Name })
	names := make([]string, 0, len(sorted))
	for _, tool := range sorted {
		names = append(names, tool.Name)
	}
	return strings.Join(names, ", ")
}

// BuildDeferredCatalog 生成追加到目录工具描述后的清单。
func BuildDeferredCatalog(items []tools.Tool) string {
	sorted := make([]tools.Tool, len(items))
	copy(sorted, items)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Name < sorted[j].Name })
	lines := make([]string, 0, len(sorted))
	for _, tool := range sorted {
		signature := ""
		if built := BuildToolSignature(tool.Parameters); built != nil {
			signature = *built
		}
		lines = append(lines, "- "+tool.Name+signature+": "+firstSentence(tool.Description))
	}
	return strings.Join(lines, "\n")
}

// DeferredForRequest 返回本次请求藏在目录后的工具；目录工具不存在时不隐藏。
func DeferredForRequest(items []tools.Tool, options DeferralOptions) []tools.Tool {
	hasCatalog := false
	for _, tool := range items {
		if tool.Name == ToolSearchName {
			hasCatalog = true
			break
		}
	}
	if !hasCatalog {
		return nil
	}
	withoutCatalog := make([]tools.Tool, 0, len(items))
	for _, tool := range items {
		if tool.Name != ToolSearchName {
			withoutCatalog = append(withoutCatalog, tool)
		}
	}
	builtins := make([]tools.Tool, 0)
	if builtinDeferralEnabled() {
		for _, tool := range withoutCatalog {
			if isDeferredBuiltinFor(tool.Name, options.LargeTask, options.FullMode) {
				builtins = append(builtins, tool)
			}
		}
	}
	mcp := make([]tools.Tool, 0)
	if ShouldDeferMcpTools(withoutCatalog, options) {
		for _, tool := range withoutCatalog {
			if IsMcpTool(tool.Name) {
				mcp = append(mcp, tool)
			}
		}
	}
	return sortToolsByName(append(builtins, mcp...))
}

func schemaCharacters(tool tools.Tool) int {
	serialized, err := json.Marshal(tool.Parameters)
	length := len(serialized)
	if err != nil {
		length = 0
	}
	return len(tool.Name) + len(tool.Description) + length
}

// EstimateSchemaTokens 估算一批工具的 schema token 数。
func EstimateSchemaTokens(items []tools.Tool) int {
	total := 0
	for _, tool := range items {
		total += schemaCharacters(tool)
	}
	return int(math.Ceil(float64(total) / approxCharsPerToken))
}

// ShouldDeferMcpTools 判断本次请求是否用目录工具替代内联 MCP schema。
// TNT_DEFER_MCP_TOOLS=1 强制开启，=0 强制关闭，默认自动按窗口占比决定。
func ShouldDeferMcpTools(items []tools.Tool, options DeferralOptions) bool {
	override := strings.ToLower(strings.TrimSpace(os.Getenv("TNT_DEFER_MCP_TOOLS")))
	if override == "0" || override == "false" || override == "off" {
		return false
	}
	mcpTools := make([]tools.Tool, 0)
	for _, tool := range items {
		if IsMcpTool(tool.Name) {
			mcpTools = append(mcpTools, tool)
		}
	}
	if len(mcpTools) == 0 {
		return false
	}
	if override == "1" || override == "true" || override == "on" {
		return true
	}
	contextWindow := defaultContextWindow
	if options.ContextWindow != nil {
		contextWindow = *options.ContextWindow
	}
	shareTokens := int(math.Floor(float64(contextWindow) * deferralContextShare))
	if shareTokens < minDeferredTokens {
		shareTokens = minDeferredTokens
	}
	return EstimateSchemaTokens(mcpTools) >= shareTokens
}

// SelectRequestTools 返回本次请求应公开的工具。
// 目录工具只在有东西可藏时才公开；它被权限表扣下时交易同样取消。
func SelectRequestTools(items []tools.Tool, options DeferralOptions) []tools.Tool {
	var catalog *tools.Tool
	withoutCatalog := make([]tools.Tool, 0, len(items))
	for i := range items {
		if items[i].Name == ToolSearchName {
			tool := items[i]
			catalog = &tool
			continue
		}
		withoutCatalog = append(withoutCatalog, items[i])
	}

	if catalog == nil {
		return sortToolsByName(withoutCatalog)
	}

	deferBuiltins := false
	if builtinDeferralEnabled() {
		for _, tool := range withoutCatalog {
			if isDeferredBuiltinFor(tool.Name, options.LargeTask, options.FullMode) {
				deferBuiltins = true
				break
			}
		}
	}
	deferMcp := ShouldDeferMcpTools(withoutCatalog, options)
	if !deferBuiltins && !deferMcp {
		return sortToolsByName(withoutCatalog)
	}

	kept := make([]tools.Tool, 0, len(withoutCatalog)+1)
	for _, tool := range withoutCatalog {
		if deferBuiltins && isDeferredBuiltinFor(tool.Name, options.LargeTask, options.FullMode) {
			continue
		}
		if deferMcp && IsMcpTool(tool.Name) {
			continue
		}
		kept = append(kept, tool)
	}
	kept = append(kept, *catalog)
	return sortToolsByName(kept)
}

func sortToolsByName(items []tools.Tool) []tools.Tool {
	sorted := make([]tools.Tool, len(items))
	copy(sorted, items)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Name < sorted[j].Name })
	return sorted
}
