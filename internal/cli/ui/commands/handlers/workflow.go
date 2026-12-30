// /workflow 与 /workflows 处理器：保存的 workflow 运行、两步确认、运行列表与取消；
// 行为在 internal/cli/workflow/commandHandler 里，这里只是斜杠管线。输出仅屏显
// （localOnly）：运行记录不属于对话内容。
//
// 来源：extensions/cli/src/ui/commands/handlers/workflow.ts
package handlers

import (
	"github.com/linanwanttodo/TNT/internal/cli/workflow"
	"github.com/linanwanttodo/TNT/internal/core/team"
	"github.com/linanwanttodo/TNT/internal/core/tools"
	coreworkflow "github.com/linanwanttodo/TNT/internal/core/workflow"
)

// resolveWorkflowAgentState 把名字解析接到 tools 的代理表，保持当前模型状态。
func resolveWorkflowAgentState(name string, state coreworkflow.WorkflowModelState, activeTeam *team.TeamDefinition) *coreworkflow.WorkflowModelState {
	if tools.ResolveAgentState(name) == nil {
		return nil
	}
	copied := state
	return &copied
}

// HandleWorkflow 处理 /workflow <name|confirm|stop|...>。
func HandleWorkflow(args []string) SlashCommandResult {
	return SlashCommandResult{
		Output: workflow.HandleWorkflowCommand(args, workflow.WorkflowCommandDeps{
			Dispatch: coreworkflow.HostWorkflowDispatch(resolveWorkflowAgentState, nil, coreworkflow.WorkflowDispatchDeps{}),
		}),
		LocalOnly: true,
	}
}

// HandleWorkflows 列出保存的 workflow、运行中与最近运行。
func HandleWorkflows() SlashCommandResult {
	return SlashCommandResult{
		Output:    workflow.HandleWorkflowsCommand(workflow.WorkflowCommandDeps{}),
		LocalOnly: true,
	}
}
