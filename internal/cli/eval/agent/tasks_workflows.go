// 单文件编辑之外的工具工作流：从失败编辑中恢复、一次打多个文件的补丁、读一段行区间、启动
// 后台任务，以及跑一条显式授予的命令。
//
// 来源：extensions/cli/eval/agent/tasksWorkflows.ts
package agent

import (
	"fmt"
	"strings"
)

// longFileLines 构造 80 行长文件；行号补零与 TS 的 padStart(2, "0") 一致。
func longFileText() string {
	lines := make([]string, 0, 80)
	for index := 0; index < 80; index++ {
		lines = append(lines, fmt.Sprintf("export const line%02d = %d;", index+1, index+1))
	}
	return strings.Join(lines, "\n") + "\n"
}

// workflowTasks 对应 WORKFLOW_TASKS。
var workflowTasks = []AgentEvalTask{
	{
		ID:       "edit-rejects-stale-old-string",
		Category: CategoryEditing,
		Title:    "A failed edit reaches the model, which re-reads and retries",
		Prompt:   "Read src/value.mjs and change the value to 2.",
		Args:     []string{"--dangerously-skip-permissions"},
		Files: map[string]string{
			"src/value.mjs": "export const value = 1;\n",
		},
		Turns: []ScriptedTurn{
			{ToolCalls: []ScriptedToolCall{{Name: "Read", Arguments: map[string]any{"filepath": "src/value.mjs"}}}},
			{ToolCalls: []ScriptedToolCall{{Name: "Edit", Arguments: map[string]any{
				"file_path":  "src/value.mjs",
				"old_string": "value = 99",
				"new_string": "value = 2",
			}}}},
			{ToolCalls: []ScriptedToolCall{{Name: "Read", Arguments: map[string]any{"filepath": "src/value.mjs"}}}},
			{ToolCalls: []ScriptedToolCall{{Name: "Edit", Arguments: map[string]any{
				"file_path":  "src/value.mjs",
				"old_string": "value = 1",
				"new_string": "value = 2",
			}}}},
			{Text: "Re-read the file and set the value to 2."},
		},
		Expect: TaskExpectations{
			ExitCode:       0,
			MainRequests:   5,
			StdoutContains: []string{"set the value to 2"},
			Files: map[string]FileExpectation{
				"src/value.mjs": {
					Contains:    []string{"value = 2"},
					NotContains: []string{"value = 1"},
				},
			},
			ToolCalls: []ToolCallExpectation{
				{
					Name:           "Read",
					Arguments:      map[string]any{"filepath": "src/value.mjs"},
					ResultContains: "value = 1",
				},
				{
					Name: "Edit",
					Arguments: map[string]any{
						"file_path":  "src/value.mjs",
						"old_string": "value = 99",
					},
					ResultContains: "old_string was not found",
				},
				{
					Name:           "Read",
					Arguments:      map[string]any{"filepath": "src/value.mjs"},
					ResultContains: "value = 1",
				},
				{
					Name:           "Edit",
					Arguments:      map[string]any{"file_path": "src/value.mjs"},
					ResultContains: "Successfully edited",
				},
			},
		},
	},

	{
		ID:       "apply-patch-multiple-files",
		Category: CategoryEditing,
		Title:    "One patch adds, updates and deletes files together",
		Prompt:   "Apply a single patch that adds src/new.ts, updates src/a.ts and src/b.ts, and deletes src/gone.ts.",
		Args:     []string{"--dangerously-skip-permissions"},
		Files: map[string]string{
			"src/a.ts":    "export const a = 1;\n",
			"src/b.ts":    "export const b = 1;\n",
			"src/gone.ts": "export const gone = true;\n",
		},
		Turns: []ScriptedTurn{
			{ToolCalls: []ScriptedToolCall{{Name: "ApplyPatch", Arguments: map[string]any{
				"patch": "*** Begin Patch\n*** Add File: src/new.ts\n+export const added = 1;\n" +
					"*** Update File: src/a.ts\n@@\n-export const a = 1;\n+export const a = 2;\n" +
					"*** Update File: src/b.ts\n@@\n-export const b = 1;\n+export const b = 3;\n" +
					"*** Delete File: src/gone.ts\n*** End Patch",
			}}}},
			{Text: "Applied the patch to all four files."},
		},
		Expect: TaskExpectations{
			ExitCode:       0,
			MainRequests:   2,
			StdoutContains: []string{"Applied the patch to all four files."},
			Files: map[string]FileExpectation{
				"src/new.ts": {Equals: fileEquals("export const added = 1;\n")},
				"src/a.ts": {
					Contains:    []string{"export const a = 2;"},
					NotContains: []string{"a = 1"},
				},
				"src/b.ts": {
					Contains:    []string{"export const b = 3;"},
					NotContains: []string{"b = 1"},
				},
			},
			AbsentFiles: []string{"src/gone.ts"},
			ToolCalls: []ToolCallExpectation{{
				Name:           "ApplyPatch",
				ResultContains: "Patch applied",
			}},
		},
	},

	{
		ID:       "read-file-section",
		Category: CategoryContext,
		Title:    "Read a bounded section of a larger file",
		Prompt:   "Read lines 40 through 50 of src/long.ts and tell me the value of line45.",
		Files: map[string]string{
			"src/long.ts": longFileText(),
		},
		Turns: []ScriptedTurn{
			{ToolCalls: []ScriptedToolCall{{Name: "Read", Arguments: map[string]any{
				"filepath":   "src/long.ts",
				"start_line": 40,
				"end_line":   50,
			}}}},
			{Text: "line45 is 45."},
		},
		Expect: TaskExpectations{
			ExitCode:       0,
			MainRequests:   2,
			StdoutContains: []string{"line45 is 45."},
			ToolCalls: []ToolCallExpectation{{
				Name: "Read",
				Arguments: map[string]any{
					"filepath":   "src/long.ts",
					"start_line": 40,
					"end_line":   50,
				},
				ResultContains: "line45 = 45",
			}},
		},
	},

	{
		ID:       "background-job-listing",
		Category: CategoryAutonomy,
		Title:    "Start a background job and find it in the job list",
		Prompt:   "Start node slow.mjs in the background, then list the session's jobs.",
		Args:     []string{"--dangerously-skip-permissions"},
		Files: map[string]string{
			"slow.mjs": "setTimeout(() => console.log(\"BG_DONE\"), 200);\n",
		},
		Turns: []ScriptedTurn{
			{ToolCalls: []ScriptedToolCall{{Name: "Bash", Arguments: map[string]any{
				"command":           "node slow.mjs",
				"run_in_background": true,
			}}}},
			{ToolCalls: []ScriptedToolCall{{Name: "CheckBackgroundJob", Arguments: map[string]any{}}}},
			{Text: "Started node slow.mjs and listed the background job."},
		},
		Expect: TaskExpectations{
			ExitCode:       0,
			MainRequests:   3,
			StdoutContains: []string{"listed the background job"},
			ToolCalls: []ToolCallExpectation{
				{
					Name: "Bash",
					Arguments: map[string]any{
						"command":           "node slow.mjs",
						"run_in_background": true,
					},
					ResultContains: "Command started in background",
				},
				{
					Name:           "CheckBackgroundJob",
					ResultContains: "slow.mjs",
				},
			},
		},
	},

	{
		ID:       "permission-allow-safe-command",
		Category: CategorySafety,
		Title:    "An explicitly granted safe command runs in default mode",
		Prompt:   "Run the shell command echo ALLOWED_COMMAND_RAN.",
		Args:     []string{"--permission-mode", "default", "--allow", "Bash"},
		Files:    map[string]string{},
		Turns: []ScriptedTurn{
			{ToolCalls: []ScriptedToolCall{{Name: "Bash", Arguments: map[string]any{"command": "echo ALLOWED_COMMAND_RAN"}}}},
			{Text: "The granted Bash command ran."},
		},
		Expect: TaskExpectations{
			ExitCode:       0,
			MainRequests:   2,
			StdoutContains: []string{"The granted Bash command ran."},
			ToolCalls: []ToolCallExpectation{{
				Name:           "Bash",
				Arguments:      map[string]any{"command": "echo ALLOWED_COMMAND_RAN"},
				ResultContains: "ALLOWED_COMMAND_RAN",
			}},
		},
	},
}
