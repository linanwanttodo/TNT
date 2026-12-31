// 子 agent 相关工具定义：Subagent、AssignTeamModel、SummonTeam、ListSubagents、
// TaskOutput、TaskStop、SendMessage。说明文本是静态的（位于缓存提示词前缀），
// 可用 agent/团队列表由独立工具返回，避免配置变化重写工具 schema。
//
// 来源：core/subagent/index.ts
package subagent

import "github.com/linanwanttodo/TNT/internal/core/tools"

var emptyRun = func(args map[string]any, context *tools.ToolRunContext) (tools.ToolRunResult, error) {
	return "", nil
}

// SUBAGENT_TOOL_META 是 Subagent 工具定义。
var SUBAGENT_TOOL_META = tools.Tool{
	Name:          "Subagent",
	DisplayName:   "Subagent",
	Description:   "Use a subagent to handle a specialized task.",
	Readonly:      false,
	IsBuiltIn:     true,
	Interruptible: "self",
	Parameters: tools.ToolParametersSchema{
		Type:     "object",
		Required: []string{"description", "prompt", "subagent_name"},
		Properties: map[string]tools.ParameterSchema{
			"description": {
				Type:        "string",
				Description: "A short description of the task",
			},
			"prompt": {
				Type:        "string",
				Description: "The task for the agent to perform",
			},
			"subagent_name": {
				Type:        "string",
				Description: "The type of specialized agent to use for this task.",
			},
			"files": {
				Type:        "array",
				Description: "The paths this agent will read or write. Subagent calls whose file scopes do not overlap may run in parallel; scopes that overlap are serialized. Omit to run exclusively, serialized against every other subagent.",
				Items:       &tools.ParameterSchemaItems{Type: "string"},
			},
			"run_in_background": {
				Type:        "boolean",
				Description: "Return a run id immediately and let the child work in the background (default true). Set false only when the caller needs the final report before continuing.",
			},
			"session_id": {
				Type:        "string",
				Description: "Resume a previous child conversation instead of starting a new one.",
			},
			"isolation": {
				Type:        "string",
				Enum:        []string{"worktree"},
				Description: "Run filesystem and shell tools in a temporary git worktree. The worktree is removed when the run ends.",
			},
			"fork": {
				Type:        "boolean",
				Description: "Derive this subagent as a fork: it inherits the parent system prompt prefix and recent conversation history (trimmed to a token budget), and by default keeps only the read-only tools from the parent pool.",
			},
			"output_schema": {
				Type:        "object",
				Description: "Optional JSON schema the subagent's final report must validate against.",
			},
			"schema_mode": {
				Type:        "string",
				Enum:        []string{"strict", "permissive"},
				Description: "How strictly output_schema is enforced: strict (default) retries once and then fails the delegation; permissive keeps the raw report and adds a warning.",
			},
		},
	},
	Run: emptyRun,
}

// ASSIGN_TEAM_MODEL_TOOL_META 是 AssignTeamModel 工具定义：把活动团队成员分配给某个配置模型，
// 用于后续派发。说明是静态文本，因为它在缓存提示词前缀里。
var ASSIGN_TEAM_MODEL_TOOL_META = tools.Tool{
	Name:          "AssignTeamModel",
	DisplayName:   "Assign Team Model",
	Description:   "Set the model a team member runs on for subsequent dispatches. Only works while a team is active: the member must be on that team, and the model must be one of the configured models. The member's persona is unchanged, the assignment lasts for this session (including a resume), and it does not affect work already running.",
	Readonly:      false,
	IsBuiltIn:     true,
	Interruptible: "self",
	Parameters: tools.ToolParametersSchema{
		Type:     "object",
		Required: []string{"member", "model"},
		Properties: map[string]tools.ParameterSchema{
			"member": {
				Type:        "string",
				Description: "The team member's name, as shown by the agent listing tool.",
			},
			"model": {
				Type:        "string",
				Description: "The configured model name or model id to run this member on.",
			},
		},
	},
	Run: emptyRun,
}

// SUMMON_TEAM_TOOL_META 是 SummonTeam 工具定义：名册是角色模板的预设，
// 运行是从名册生成的工作流脚本；旧 lead 驱动路径保留在 TNT_TEAM_LEGACY=1 后。
var SUMMON_TEAM_TOOL_META = tools.Tool{
	Name:          "SummonTeam",
	DisplayName:   "Summon Team",
	Description:   "Run a team on a task. A team is a roster of role templates; SummonTeam generates a workflow script from the roster and runs it deterministically, and this tool returns the lead's synthesized report. In auto mode the lead first plans assignments and chooses which of the selected members are needed; parallel dispatches every selected member together; serial runs them one at a time in order, handing each the previous reports. Members cannot message each other during the run, and they do not see this conversation, so state a self-contained goal. Use it for work that needs several experts; dispatch a single expert with Subagent instead, and write your own orchestration with the Workflow tool (roster members are available there as agentType role templates). No prior /team activation is needed: name a roster with team, or let the active or only roster be used. The user confirms the run (team, mode, members, limits) before it starts. Set TNT_TEAM_LEGACY=1 to restore the legacy lead-driven dispatch, where the lead plans and dispatches members itself and member briefs apply.",
	Readonly:      false,
	IsBuiltIn:     true,
	Interruptible: "self",
	Parameters: tools.ToolParametersSchema{
		Type: "object",
		Properties: map[string]tools.ParameterSchema{
			"goal": {
				Type:        "string",
				Description: "What the whole team should accomplish: the objective, constraints, and anything already ruled out. Members do not see this conversation, so make it self-contained. Optional, but without it each member only does its role's standard pass.",
			},
			"team": {
				Type:        "string",
				Description: "Optional. Roster name to run, as listed by ListSubagents. Defaults to the active roster, or the only roster when just one is loaded.",
			},
			"mode": {
				Type:        "string",
				Enum:        []string{"auto", "parallel", "serial"},
				Description: "How the members run. auto lets the lead plan assignments and pick the needed subset, then runs them in parallel; parallel dispatches every selected member together; serial runs them one at a time in order. Defaults to auto.",
			},
			"members": {
				Type:        "array",
				Description: "Member names in scope for this run, in order. Defaults to every non-lead member of the team. In parallel and serial mode every selected member is dispatched.",
				Items:       &tools.ParameterSchemaItems{Type: "string"},
			},
		},
	},
	Run: emptyRun,
}

// LIST_SUBAGENTS_TOOL_META 是 ListSubagents 工具定义：独立于 Subagent 说明的列表工具，
// 保持缓存前缀稳定。
var LIST_SUBAGENTS_TOOL_META = tools.Tool{
	Name:          "ListSubagents",
	DisplayName:   "List Subagents",
	Description:   "List the specialized agents available for delegation, with a one-line description of each.",
	Readonly:      true,
	IsBuiltIn:     true,
	Interruptible: "self",
	Parameters: tools.ToolParametersSchema{
		Type:       "object",
		Properties: map[string]tools.ParameterSchema{},
	},
	Run: emptyRun,
}

// TASK_OUTPUT_TOOL_META 是 TaskOutput 工具定义。
var TASK_OUTPUT_TOOL_META = tools.Tool{
	Name:          "TaskOutput",
	DisplayName:   "Task Output",
	Description:   "Read one delegated run's status and final report, or list the parent session's live and persisted child runs.",
	Readonly:      true,
	IsBuiltIn:     true,
	Interruptible: "self",
	Parameters: tools.ToolParametersSchema{
		Type: "object",
		Properties: map[string]tools.ParameterSchema{
			"run_id": {
				Type:        "string",
				Description: "Run id returned by Subagent.",
			},
			"session_id": {
				Type:        "string",
				Description: "Child session id.",
			},
			"include_transcript": {
				Type:        "boolean",
				Description: "Include the child transcript's text messages.",
			},
		},
	},
	Run: emptyRun,
}

// TASK_STOP_TOOL_META 是 TaskStop 工具定义。
var TASK_STOP_TOOL_META = tools.Tool{
	Name:          "TaskStop",
	DisplayName:   "Task Stop",
	Description:   "Stop a running delegated child without stopping the parent turn.",
	Readonly:      false,
	IsBuiltIn:     true,
	Interruptible: "self",
	Parameters: tools.ToolParametersSchema{
		Type:     "object",
		Required: []string{"run_id"},
		Properties: map[string]tools.ParameterSchema{
			"run_id": {
				Type:        "string",
				Description: "Run id returned by Subagent.",
			},
		},
	},
	Run: emptyRun,
}

// SEND_MESSAGE_TOOL_META 是 SendMessage 工具定义。
var SEND_MESSAGE_TOOL_META = tools.Tool{
	Name:          "SendMessage",
	DisplayName:   "Send Message",
	Description:   "Send a short steer to a child session, ask the parent for input, or share a brief with the active team. Child-to-parent messages pause the child until the parent replies.",
	Readonly:      false,
	IsBuiltIn:     true,
	Interruptible: "self",
	Parameters: tools.ToolParametersSchema{
		Type:     "object",
		Required: []string{"message"},
		Properties: map[string]tools.ParameterSchema{
			"run_id": {
				Type:        "string",
				Description: "Target run id.",
			},
			"session_id": {
				Type:        "string",
				Description: "Target child session id.",
			},
			"team_run_id": {
				Type:        "string",
				Description: "Target team run id.",
			},
			"recipient": {
				Type:        "string",
				Description: "Use parent for a child help request, team for a broadcast, or a member name for a direct brief.",
			},
			"type": {
				Type:        "string",
				Enum:        []string{"task", "question", "sync", "verdict"},
				Description: "Kind of team brief; defaults to sync.",
			},
			"message": {
				Type:        "string",
				Description: "Short message or brief.",
			},
		},
	},
	Run: emptyRun,
}
