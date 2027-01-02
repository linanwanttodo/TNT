// 文件用途：全部内置工具的有序清单（放在一处避免循环依赖）。
//
// 来源：core/tools/allBuiltIns.ts
package tools

// AllBuiltInTools 返回全部内置工具的稳定顺序清单。
// TS 是常量数组；Go 用函数返回新切片，便于按运行期注入（如 ToolSearch）补齐。
func AllBuiltInTools() []*Tool {
	tools := []*Tool{
		AdvisorTool,
		ApplyPatchTool,
		ArchiveTool,
		AskQuestionTool,
		AstSearchTool,
		BrowserTool,
		CallHierarchyTool,
		CheckBackgroundJobTool,
		CodebaseSearchTool,
		ContextSearchTool,
		CompletionTool,
		ComputerTool,
		DebugTool,
		DefinitionTool,
		DeleteFileTool,
		DiagnosticsTool,
		DocumentSymbolTool,
		editTool,
		ExitTool,
		FetchTool,
		FindSymbolTool,
		GenerateImageTool,
		GoalTool,
		globFilesTool,
		&EnterPlanModeTool,
		&ExitPlanModeTool,
		&UpdatePlanTool,
		HoverTool,
		ImportGraphTool,
		listFilesTool,
		&ManualTool,
		&multiEditTool,
		&notebookEditTool,
		&readFileTool,
		&referencesTool,
		&reportFailureTool,
		&runTerminalCommandTool,
		&searchCodeTool,
		SessionSearchTool,
		statusTool,
		todoTool,
	}
	// shortcut: ToolSearch 定义在 selection 子包（它反向依赖本包，不能在包级导入），
	// 只有宿主注入 toolSearchToolHook 后才加入清单。
	if toolSearchToolHook != nil {
		if tool := toolSearchToolHook(); tool != nil {
			tools = append(tools, tool)
		}
	}
	tools = append(tools,
		SUBAGENT_TOOL_META,
		LIST_SUBAGENTS_TOOL_META,
		AssignTeamModelTool,
		SUMMON_TEAM_TOOL_META,
		&PEER_TOOL_META,
		TASK_OUTPUT_TOOL_META,
		TASK_STOP_TOOL_META,
		TASK_CREATE_TOOL_META,
		TASK_GET_TOOL_META,
		TASK_LIST_TOOL_META,
		TASK_UPDATE_TOOL_META,
		SEND_MESSAGE_TOOL_META,
		&SKILLS_TOOL_META,
		&sqliteTool,
		uploadArtifactTool,
		viewDiffTool,
		webSearchTool,
		WORKFLOW_TOOL_META,
		CodeModeTool,
		writeChecklistTool,
		writeFileTool,
	)
	return tools
}
