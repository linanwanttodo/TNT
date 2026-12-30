// 工具定义装配：基础工具列表、按配置/模型变化决定的工具列表，以及序列化前清理。
//
// 来源：core/tools/index.ts
package tools

import (
	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/llm"
	"github.com/linanwanttodo/TNT/internal/core/tools/definitions"
)

// GetBaseToolDefinitions 返回不依赖配置的基础工具定义。
// 写成函数而不是包级常量：反复追加常量曾三次造成重复的工具定义。
func GetBaseToolDefinitions() []core.Tool {
	return []core.Tool{
		definitions.ReadFileTool,
		definitions.CreateNewFileTool,
		definitions.RunTerminalCommandTool,
		definitions.GlobSearchTool,
		definitions.ViewDiffTool,
		definitions.ReadCurrentlyOpenFileTool,
		definitions.LSTool,
		definitions.CreateRuleBlock,
		definitions.FetchUrlContentTool,
	}
}

// GetConfigDependentToolDefinitions 返回依赖配置与会话状态的工具定义（含模型适配的编辑工具）。
func GetConfigDependentToolDefinitions(params core.ConfigDependentToolParams) ([]core.Tool, error) {
	tools := []core.Tool{}

	requestRuleTool, err := definitions.RequestRuleTool(params)
	if err != nil {
		return nil, err
	}
	tools = append(tools, requestRuleTool)
	readSkillTool, err := definitions.ReadSkillTool(params)
	if err != nil {
		return nil, err
	}
	tools = append(tools, readSkillTool)

	if params.EnableExperimentalTools {
		tools = append(tools,
			definitions.ViewRepoMapTool,
			definitions.ViewSubdirectoryTool,
			definitions.CodebaseTool,
			definitions.ReadFileRangeTool,
		)
	}

	if params.ModelName != "" && llm.IsRecommendedAgentModel(params.ModelName) {
		tools = append(tools, definitions.MultiEditTool)
	} else {
		tools = append(tools, definitions.EditFileTool)
		tools = append(tools, definitions.SingleFindAndReplaceTool)
	}

	// 远程环境缺少对系统调用的支持：https://github.com/microsoft/vscode/issues/252269
	if !params.IsRemote {
		tools = append(tools, definitions.GrepSearchTool)
	}

	return tools, nil
}

// SerializeTool 返回可序列化的工具副本（去掉不能进 JSON 的策略回调）。
func SerializeTool(tool Tool) Tool {
	tool.EvaluateToolCallPolicy = nil
	return tool
}
