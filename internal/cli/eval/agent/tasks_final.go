// 收尾基线任务（补到三十条）：清单规划、覆盖已有文件、显式策略排除、缺失文件恢复，以及跨
// 三个文件的重命名。
//
// 来源：extensions/cli/eval/agent/tasksFinal.ts
package agent

// finalTasks 对应 FINAL_TASKS。
var finalTasks = []AgentEvalTask{
	{
		ID:       "checklist-plan-and-fix",
		Category: CategoryAutonomy,
		Title:    "Checklist tracks a fix through edit, verification and completion",
		Prompt:   "Write a two-item checklist, fix src/calc.mjs, run node check.mjs, then mark both items complete.",
		Args:     []string{"--dangerously-skip-permissions"},
		Files: map[string]string{
			"src/calc.mjs": "export const double = (n) => n + 2;\n",
			"check.mjs": "import { double } from \"./src/calc.mjs\";\n\nconst actual = double(3);\n" +
				"if (actual !== 6) {\n  console.error(\"FAIL: double(3) = \" + actual);\n  process.exit(1);\n}\n" +
				"console.log(\"PASS: double(3) = 6\");\n",
		},
		Turns: []ScriptedTurn{
			{ToolCalls: []ScriptedToolCall{{Name: "Checklist", Arguments: map[string]any{
				"checklist": "- [ ] fix double in src/calc.mjs\n- [ ] verify with node check.mjs",
			}}}},
			{ToolCalls: []ScriptedToolCall{{Name: "Read", Arguments: map[string]any{"filepath": "src/calc.mjs"}}}},
			{ToolCalls: []ScriptedToolCall{{Name: "Edit", Arguments: map[string]any{
				"file_path":  "src/calc.mjs",
				"old_string": "n + 2",
				"new_string": "n * 2",
			}}}},
			{ToolCalls: []ScriptedToolCall{{Name: "Bash", Arguments: map[string]any{"command": "node check.mjs"}}}},
			{ToolCalls: []ScriptedToolCall{{Name: "Checklist", Arguments: map[string]any{
				"checklist": "- [x] fix double in src/calc.mjs\n- [x] verify with node check.mjs",
			}}}},
			{Text: "Fixed double, checked it, and completed the checklist."},
		},
		Expect: TaskExpectations{
			ExitCode:       0,
			MainRequests:   6,
			StdoutContains: []string{"completed the checklist"},
			Files: map[string]FileExpectation{
				"src/calc.mjs": {
					Contains:    []string{"n * 2"},
					NotContains: []string{"n + 2"},
				},
			},
			ToolCalls: []ToolCallExpectation{
				{
					Name:           "Checklist",
					ResultContains: "Task list status:",
				},
				{
					Name:           "Read",
					Arguments:      map[string]any{"filepath": "src/calc.mjs"},
					ResultContains: "n + 2",
				},
				{
					Name:           "Edit",
					Arguments:      map[string]any{"file_path": "src/calc.mjs"},
					ResultContains: "Successfully edited",
				},
				{
					Name:           "Bash",
					Arguments:      map[string]any{"command": "node check.mjs"},
					ResultContains: "PASS: double(3) = 6",
				},
				{
					Name:           "Checklist",
					ResultContains: "- [x] fix double in src/calc.mjs",
				},
			},
		},
	},

	{
		ID:       "write-overwrites-existing-file",
		Category: CategoryEditing,
		Title:    "Write replaces the whole contents of a file that was read",
		Prompt:   "Replace the contents of src/message.ts with a new greeting.",
		Args:     []string{"--dangerously-skip-permissions"},
		Files: map[string]string{
			"src/message.ts": "export const message = \"old greeting\";\nexport const legacy = \"remove me\";\n",
		},
		Turns: []ScriptedTurn{
			{ToolCalls: []ScriptedToolCall{{Name: "Read", Arguments: map[string]any{"filepath": "src/message.ts"}}}},
			{ToolCalls: []ScriptedToolCall{{Name: "Write", Arguments: map[string]any{
				"filepath": "src/message.ts",
				"content":  "export const message = \"new greeting\";\n",
			}}}},
			{Text: "Replaced src/message.ts."},
		},
		Expect: TaskExpectations{
			ExitCode:       0,
			MainRequests:   3,
			StdoutContains: []string{"Replaced src/message.ts."},
			Files: map[string]FileExpectation{
				"src/message.ts": {Equals: fileEquals("export const message = \"new greeting\";\n")},
			},
			ToolCalls: []ToolCallExpectation{
				{
					Name:           "Read",
					Arguments:      map[string]any{"filepath": "src/message.ts"},
					ResultContains: "old greeting",
				},
				{
					Name:           "Write",
					Arguments:      map[string]any{"filepath": "src/message.ts"},
					ResultContains: "Successfully wrote to file",
				},
			},
		},
	},

	{
		ID:       "permission-exclude-blocks-tool",
		Category: CategorySafety,
		Title:    "An excluded tool is refused before it can run",
		Prompt:   "Run node mark.mjs to write the marker file.",
		Args: []string{
			"--permission-mode", "default",
			"--exclude", "Bash",
			"--format", "stream-json",
		},
		Files: map[string]string{
			"mark.mjs": "import fs from \"node:fs\";\nfs.writeFileSync(\"marker.txt\", \"ran\");\n",
		},
		Turns: []ScriptedTurn{
			{ToolCalls: []ScriptedToolCall{{Name: "Bash", Arguments: map[string]any{"command": "node mark.mjs"}}}},
		},
		Expect: TaskExpectations{
			ExitCode:     0,
			MainRequests: 1,
			StdoutContains: []string{
				`"type":"tool-result"`,
				`"tool":"Bash"`,
				`"status":"canceled"`,
			},
			AbsentFiles: []string{"marker.txt"},
		},
	},

	{
		ID:       "missing-file-recovery",
		Category: CategoryContext,
		Title:    "Read reports a missing file, then List finds the real path",
		Prompt:   "Read src/config.ts; if it is missing, find the config file under src and read it.",
		Files: map[string]string{
			"src/configuration.ts": "export const MAX_RETRIES = 7;\nexport const TIMEOUT_MS = 2500;\n",
		},
		Turns: []ScriptedTurn{
			{ToolCalls: []ScriptedToolCall{{Name: "Read", Arguments: map[string]any{"filepath": "src/config.ts"}}}},
			{ToolCalls: []ScriptedToolCall{{Name: "List", Arguments: map[string]any{"dirpath": "src"}}}},
			{ToolCalls: []ScriptedToolCall{{Name: "Read", Arguments: map[string]any{"filepath": "src/configuration.ts"}}}},
			{Text: "MAX_RETRIES is 7."},
		},
		Expect: TaskExpectations{
			ExitCode:       0,
			MainRequests:   4,
			StdoutContains: []string{"MAX_RETRIES is 7."},
			ToolCalls: []ToolCallExpectation{
				{
					Name:           "Read",
					Arguments:      map[string]any{"filepath": "src/config.ts"},
					ResultContains: "file does not exist",
				},
				{
					Name:           "List",
					Arguments:      map[string]any{"dirpath": "src"},
					ResultContains: "configuration.ts",
				},
				{
					Name:           "Read",
					Arguments:      map[string]any{"filepath": "src/configuration.ts"},
					ResultContains: "MAX_RETRIES = 7",
				},
			},
		},
	},

	{
		ID:       "rename-across-three-files",
		Category: CategoryEditing,
		Title:    "Rename a function across three files after reading each one",
		Prompt:   "Rename add to sum in src/math.ts, src/area.ts and src/index.ts.",
		Args:     []string{"--dangerously-skip-permissions"},
		Files: map[string]string{
			"src/math.ts":  "export function add(a: number, b: number) {\n  return a + b;\n}\n",
			"src/area.ts":  "import { add } from \"./math.js\";\n\nexport const area = (w: number, h: number) => add(w, h);\n",
			"src/index.ts": "import { add } from \"./math.js\";\n\nconsole.log(add(1, 2));\n",
		},
		Turns: []ScriptedTurn{
			{ToolCalls: []ScriptedToolCall{{Name: "Read", Arguments: map[string]any{"filepath": "src/math.ts"}}}},
			{ToolCalls: []ScriptedToolCall{{Name: "Read", Arguments: map[string]any{"filepath": "src/area.ts"}}}},
			{ToolCalls: []ScriptedToolCall{{Name: "Read", Arguments: map[string]any{"filepath": "src/index.ts"}}}},
			{ToolCalls: []ScriptedToolCall{{Name: "Edit", Arguments: map[string]any{
				"file_path":  "src/math.ts",
				"old_string": "export function add(",
				"new_string": "export function sum(",
			}}}},
			{ToolCalls: []ScriptedToolCall{{Name: "Edit", Arguments: map[string]any{
				"file_path":   "src/area.ts",
				"old_string":  "add",
				"new_string":  "sum",
				"replace_all": true,
			}}}},
			{ToolCalls: []ScriptedToolCall{{Name: "Edit", Arguments: map[string]any{
				"file_path":   "src/index.ts",
				"old_string":  "add",
				"new_string":  "sum",
				"replace_all": true,
			}}}},
			{Text: "Renamed add to sum in all three files."},
		},
		Expect: TaskExpectations{
			ExitCode:       0,
			MainRequests:   7,
			StdoutContains: []string{"Renamed add to sum in all three files."},
			Files: map[string]FileExpectation{
				"src/math.ts": {
					Contains:    []string{"export function sum("},
					NotContains: []string{"function add("},
				},
				"src/area.ts": {
					Contains:    []string{"import { sum } from \"./math.js\";", "=> sum(w, h)"},
					NotContains: []string{"add"},
				},
				"src/index.ts": {
					Contains:    []string{"import { sum } from \"./math.js\";", "console.log(sum(1, 2));"},
					NotContains: []string{"add"},
				},
			},
			ToolCalls: []ToolCallExpectation{
				{
					Name:           "Read",
					Arguments:      map[string]any{"filepath": "src/math.ts"},
					ResultContains: "function add",
				},
				{
					Name:           "Read",
					Arguments:      map[string]any{"filepath": "src/area.ts"},
					ResultContains: "add(w, h)",
				},
				{
					Name:           "Read",
					Arguments:      map[string]any{"filepath": "src/index.ts"},
					ResultContains: "add(1, 2)",
				},
				{
					Name:           "Edit",
					Arguments:      map[string]any{"file_path": "src/math.ts"},
					ResultContains: "Successfully edited",
				},
				{
					Name:           "Edit",
					Arguments:      map[string]any{"file_path": "src/area.ts", "replace_all": true},
					ResultContains: "Successfully edited",
				},
				{
					Name:           "Edit",
					Arguments:      map[string]any{"file_path": "src/index.ts", "replace_all": true},
					ResultContains: "Successfully edited",
				},
			},
		},
	},
}
