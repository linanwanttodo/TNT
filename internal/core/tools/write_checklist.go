// 文件用途：Checklist 工具：创建或更新任务清单，返回带任务清单标记的结果文本。
//
// 来源：core/tools/writeChecklist.ts
package tools

// writeChecklistTool 是 Checklist 工具定义。
var writeChecklistTool = &Tool{
	Name:          "Checklist",
	DisplayName:   "Checklist",
	Description:   "Create or update a task checklist. The old checklist can be seen in the chat history if it exists. Use this tool to write a new checklist or edit the existing one.",
	Readonly:      false,
	IsBuiltIn:     true,
	Interruptible: ToolInterruptibilityNever,
	Parameters: ToolParametersSchema{
		Type:     "object",
		Required: []string{"checklist"},
		Properties: map[string]ParameterSchema{
			"checklist": {
				Type:        "string",
				Description: "The complete checklist in markdown format using - [ ] for incomplete tasks and - [x] for completed tasks. Avoid headers and additional content unless specifically being used to group checkboxes. Try to keep the list short, and make each item specific and actionable.",
			},
		},
	},
	Preprocess: func(args map[string]any) (PreprocessToolCallResult, error) {
		checklist, _ := args["checklist"].(string)
		return PreprocessToolCallResult{
			Preview: []ToolCallPreview{
				{Type: "checklist", Content: checklist},
			},
			Args: args,
		}, nil
	},
	Run: func(args map[string]any, context *ToolRunContext) (ToolRunResult, error) {
		checklist, _ := args["checklist"].(string)
		return MARKER_TASK_LIST + " status:\n" + checklist, nil
	},
}

// WriteChecklistTool 导出 Checklist 工具（对应 TS 的 writeChecklistTool）。
var WriteChecklistTool = writeChecklistTool
