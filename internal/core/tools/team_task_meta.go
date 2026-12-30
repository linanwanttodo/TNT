// 文件用途：共享团队任务工具（TaskCreate/TaskList/TaskGet/TaskUpdate）的元信息定义。
// 真正的执行逻辑在 team_tasks.go，元信息单独拆出便于宿主只读取工具定义。
//
// 来源：core/tools/teamTaskMeta.ts
package tools

// TASK_CREATE_TOOL_META 是 TaskCreate 工具的元信息，run 返回空串由 team_tasks.go 覆盖。
var TASK_CREATE_TOOL_META = &Tool{
	Name:          "TaskCreate",
	DisplayName:   "Task Create",
	Description:   "Create a shared team task. Dependencies must name existing task ids; dependent tasks stay blocked until every dependency is completed.",
	Readonly:      false,
	IsBuiltIn:     true,
	Interruptible: ToolInterruptibilityNever,
	Parameters: ToolParametersSchema{
		Type:     "object",
		Required: []string{"subject"},
		Properties: map[string]ParameterSchema{
			"subject": {Type: "string", Description: "Short actionable task title."},
			"description": {
				Type:        "string",
				Description: "Acceptance details and scope.",
			},
			"depends_on": {
				Type: "array",
				Items: &ParameterSchemaItems{
					Type: "string",
				},
				Description: "Task ids that must complete first.",
			},
		},
	},
	Run: func(args map[string]any, context *ToolRunContext) (ToolRunResult, error) {
		return "", nil
	},
}

// TASK_LIST_TOOL_META 是 TaskList 工具的元信息。
var TASK_LIST_TOOL_META = &Tool{
	Name:          "TaskList",
	DisplayName:   "Task List",
	Description:   "List the active team's shared tasks, including owner, status and dependency-blocked state.",
	Readonly:      true,
	IsBuiltIn:     true,
	Interruptible: ToolInterruptibilityNever,
	Parameters: ToolParametersSchema{
		Type:       "object",
		Properties: map[string]ParameterSchema{},
	},
	Run: func(args map[string]any, context *ToolRunContext) (ToolRunResult, error) {
		return "", nil
	},
}

// TASK_GET_TOOL_META 是 TaskGet 工具的元信息。
var TASK_GET_TOOL_META = &Tool{
	Name:          "TaskGet",
	DisplayName:   "Task Get",
	Description:   "Read one shared team task by id.",
	Readonly:      true,
	IsBuiltIn:     true,
	Interruptible: ToolInterruptibilityNever,
	Parameters: ToolParametersSchema{
		Type:     "object",
		Required: []string{"task_id"},
		Properties: map[string]ParameterSchema{
			"task_id": {Type: "string", Description: "Shared task id."},
		},
	},
	Run: func(args map[string]any, context *ToolRunContext) (ToolRunResult, error) {
		return "", nil
	},
}

// TASK_UPDATE_TOOL_META 是 TaskUpdate 工具的元信息。
var TASK_UPDATE_TOOL_META = &Tool{
	Name:          "TaskUpdate",
	DisplayName:   "Task Update",
	Description:   "Claim an unblocked task with in_progress, or mark an owned task completed. A teammate always acts as itself; only the lead may assign another owner.",
	Readonly:      false,
	IsBuiltIn:     true,
	Interruptible: ToolInterruptibilityNever,
	Parameters: ToolParametersSchema{
		Type:     "object",
		Required: []string{"task_id", "status"},
		Properties: map[string]ParameterSchema{
			"task_id": {Type: "string", Description: "Shared task id."},
			"status": {
				Type:        "string",
				Enum:        []string{"in_progress", "completed"},
				Description: "Claim the task or complete it.",
			},
			"owner": {
				Type:        "string",
				Description: "Lead-only assignment to a roster member.",
			},
		},
	},
	Run: func(args map[string]any, context *ToolRunContext) (ToolRunResult, error) {
		return "", nil
	},
}
