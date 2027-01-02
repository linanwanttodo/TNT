// 工具注册表：组合内置工具、按能力开关过滤可选工具，并输出稳定排序后的工具清单与显示名。
// 来源：core/tools/registry.ts
package tools

import (
	"context"
	"errors"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/engine"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

// getAllAvailableTools 的跨批次注入点。
// shortcut: core/session（getCurrentTeamRunId）与 core/ssh（isSshSession）尚未落盘，先用 hook 注入。
var (
	currentTeamRunIDHook func() string
	isSshSessionHook     func() bool
	mcpConnectionsHook   func() []MCPConnectionInfo
	// toolSearchToolHook 由 selection 子包注入（同包导入 selection 会形成循环依赖）。
	toolSearchToolHook func() *Tool
	// codeModeHook 对应 codeMode.ts（batch 11 其它线程未落盘）：返回是否启用及工具定义。
	codeModeHook func() (bool, *Tool)
)

// SetCodeModeHook 注入 Code Mode 开关与工具定义。
func SetCodeModeHook(hook func() (bool, *Tool)) {
	codeModeHook = hook
}

// SetToolSearchToolHook 注入目录搜索工具定义。
func SetToolSearchToolHook(hook func() *Tool) {
	toolSearchToolHook = hook
}

// SetRegistryHooks 注入会话 / SSH / MCP 连接来源。
func SetRegistryHooks(teamRunID func() string, sshSession func() bool, mcpConnections func() []MCPConnectionInfo) {
	if teamRunID != nil {
		currentTeamRunIDHook = teamRunID
	}
	if sshSession != nil {
		isSshSessionHook = sshSession
	}
	if mcpConnections != nil {
		mcpConnectionsHook = mcpConnections
	}
}

func baseBuiltinTools() []Tool {
	return []Tool{
		readFileTool,
		*ArchiveTool,
		sqliteTool,
		*writeFileTool,
		ManualTool,
		*DeleteFileTool,
		notebookEditTool,
		*listFilesTool,
		runTerminalCommandTool,
		*FetchTool,
		*writeChecklistTool,
		*CheckBackgroundJobTool,
		*AskQuestionTool,
		*AdvisorTool,
		*GoalTool,
		*BrowserTool,
		*ComputerTool,
		*DebugTool,
		EnterPlanModeTool,
		ExitPlanModeTool,
		UpdatePlanTool,
		*webSearchTool,
	}
}

func builtinSearchTools() []Tool {
	return []Tool{
		searchCodeTool,
		*GlobFilesTool,
		*AstSearchTool,
	}
}

func workspaceTools() []Tool {
	return []Tool{
		*todoTool,
		*viewDiffTool,
		*CodebaseSearchTool,
		*ContextSearchTool,
		*SessionSearchTool,
		*DefinitionTool,
		*DiagnosticsTool,
		*DocumentSymbolTool,
		*FindSymbolTool,
		*HoverTool,
		*CompletionTool,
		referencesTool,
		*CallHierarchyTool,
		*ImportGraphTool,
	}
}

// GetAllAvailableTools 返回当前运行可用的全部工具（含动态工具），按名称稳定排序。
func GetAllAvailableTools(ctx context.Context, isHeadless bool, canDelegate bool) ([]Tool, error) {
	tools := append(append([]Tool{}, baseBuiltinTools()...), workspaceTools()...)

	// 原生 Search/Glob 实现已就绪，不再依赖外部 ripgrep 才暴露搜索工具。
	tools = append(tools, builtinSearchTools()...)

	if getAgentIDFromArgs() != "" {
		tools = append(tools, reportFailureTool, *statusTool)
	}

	if IsBetaUploadArtifactToolEnabled() {
		tools = append(tools, *uploadArtifactTool)
	}

	modelConfigured := false
	func() {
		defer func() { recover() }()
		if services, ok := engine.TryEngineServices(ctx); ok && services.Model != nil {
			state := services.Model.GetState()
			modelConfigured = state.Model != nil
		}
	}()
	if !modelConfigured {
		return nil, errors.New(i18n.T("tools.modelServiceUninitialized", nil))
	}

	tools = append(tools, *editTool, multiEditTool, *ApplyPatchTool)

	if isHeadless {
		tools = append(tools, *ExitTool)
	}

	tools = append(tools, *sendMessageTool())
	teamRunID := ""
	if currentTeamRunIDHook != nil {
		teamRunID = currentTeamRunIDHook()
	}
	if canDelegate || teamRunID != "" {
		tools = append(tools, *taskCreateTool, *taskGetTool, *taskListTool, *taskUpdateTool)
	}

	if canDelegate {
		tools = append(tools, *subagentTool())
		tools = append(tools, *subagentListingTool())
		tools = append(tools, *AssignTeamModelTool)
		tools = append(tools, *summonTeamTool())
		tool := PeerTool()
		tools = append(tools, tool)
		tools = append(tools, *workflowTool())
		tools = append(tools, *taskOutputTool(), *taskStopTool())
	}

	codeModeEnabled, codeModeTool := IsCodeModeEnabled(), CodeModeTool
	if codeModeHook != nil {
		codeModeEnabled, codeModeTool = codeModeHook()
	}
	if codeModeEnabled && codeModeTool != nil {
		tools = append(tools, *codeModeTool)
	}

	if IsImageGenerationEnabled() {
		tools = append(tools, *GenerateImageTool)
	}

	tools = append(tools, SkillsTool())

	var connections []MCPConnectionInfo
	if mcpConnectionsHook != nil {
		connections = mcpConnectionsHook()
	}
	tools = append(tools, McpToolsFromConnections(connections)...)

	// 隐藏的 MCP 工具仍可被目录搜索发现；请求构造层在没有延迟 MCP schema 时会去掉它。
	if toolSearchToolHook != nil {
		if tool := toolSearchToolHook(); tool != nil {
			tools = append(tools, *tool)
		}
	}

	if isSshSessionHook != nil && isSshSessionHook() {
		localOnly := map[string]bool{
			"CodebaseSearch": true, "AstSearch": true, "Definition": true,
			"Diagnostics": true, "DocumentSymbol": true, "FindSymbol": true,
			"Hover": true, "Completion": true, "References": true,
			"CallHierarchy": true, "ImportGraph": true, "List": true,
			"Delete": true, "NotebookEdit": true, "ApplyPatch": true,
			"Archive": true, "Sqlite": true, "GenerateImage": true, "SessionSearch": true, "ContextSearch": true,
		}
		filtered := make([]Tool, 0, len(tools))
		for _, tool := range tools {
			if !localOnly[tool.Name] {
				filtered = append(filtered, tool)
			}
		}
		return SortToolsByName(filtered), nil
	}

	return SortToolsByName(tools), nil
}

// GetToolDisplayName 返回工具的展示名：组合清单优先，其次注册表副本，最后回退工具名。
func GetToolDisplayName(toolName string) string {
	all := append([]Tool{}, baseBuiltinTools()...)
	all = append(all, builtinSearchTools()...)
	all = append(all, workspaceTools()...)
	all = append(all, allBuiltInTools()...)
	for _, tool := range all {
		if tool.Name == toolName {
			display := tool.DisplayName
			if strings.TrimSpace(display) == "" {
				return toolName
			}
			return display
		}
	}
	return toolName
}

// allBuiltInTools 汇总其它内置工具定义（ALL_BUILT_IN_TOOLS）。
func allBuiltInTools() []Tool {
	items := []Tool{
		*ArchiveTool,
		*AskQuestionTool,
		*AssignTeamModelTool,
		*AstSearchTool,
		*BrowserTool,
		*CallHierarchyTool,
		*CheckBackgroundJobTool,
		*CodebaseSearchTool,
		*ContextSearchTool,
		*SessionSearchTool,
		*CompletionTool,
		*ComputerTool,
		*DebugTool,
		*DefinitionTool,
		*DeleteFileTool,
		*DiagnosticsTool,
		*DocumentSymbolTool,
		*editTool,
		*ExitTool,
		*FetchTool,
		*FindSymbolTool,
		*GenerateImageTool,
		*GoalTool,
		*GlobFilesTool,
		*HoverTool,
		*ImportGraphTool,
		*listFilesTool,
		ManualTool,
		notebookEditTool,
		referencesTool,
		reportFailureTool,
		runTerminalCommandTool,
		searchCodeTool,
		sqliteTool,
		*statusTool,
		*AssignTeamModelTool,
		*todoTool,
		*uploadArtifactTool,
		*viewDiffTool,
		*webSearchTool,
		*writeFileTool,
		*writeChecklistTool,
		multiEditTool,
		EnterPlanModeTool,
		ExitPlanModeTool,
		UpdatePlanTool,
	}
	return items
}
