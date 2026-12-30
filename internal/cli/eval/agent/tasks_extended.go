// 扩展任务：验证边界、写新模块，以及按 todo 指引的修复。与基线夹具放在一起，让每个文件
// 都保持在行数预算内。
//
// 来源：extensions/cli/eval/agent/tasksExtended.ts
package agent

const (
	verifyValueCheckScript = "import { value } from \"./src/value.mjs\";\n\nif (value !== 2) {\n" +
		"  console.error(\"FAIL: value is \" + value);\n  process.exit(1);\n}\n" +
		"console.log(\"PASS: value is \" + value);\n"
	verifyTestPackageJSON = "{\n  \"scripts\": {\n    \"test\": \"node check.mjs\"\n  }\n}\n"
)

// extendedTasks 对应 EXTENDED_TASKS。
var extendedTasks = []AgentEvalTask{
	{
		ID:       "verify-skips-read-only",
		Category: CategoryVerification,
		Title:    "A read-only turn is not sent back for project checks",
		Prompt:   "Read src/value.mjs and tell me the value without changing anything.",
		Args:     []string{"--dangerously-skip-permissions"},
		Files: map[string]string{
			"package.json":  verifyTestPackageJSON,
			"src/value.mjs": "export const value = 1;\n",
			"check.mjs": "import { value } from \"./src/value.mjs\";\n\nif (value !== 1) {\n" +
				"  console.error(\"FAIL: value is \" + value);\n  process.exit(1);\n}\n" +
				"console.log(\"PASS: value is \" + value);\n",
		},
		Turns: []ScriptedTurn{
			{ToolCalls: []ScriptedToolCall{{Name: "Read", Arguments: map[string]any{"filepath": "src/value.mjs"}}}},
			{Text: "The value is 1."},
		},
		Expect: TaskExpectations{
			ExitCode:       0,
			MainRequests:   2,
			StdoutContains: []string{"The value is 1."},
			Files: map[string]FileExpectation{
				"src/value.mjs": {Equals: fileEquals("export const value = 1;\n")},
			},
			ToolCalls: []ToolCallExpectation{{
				Name:           "Read",
				Arguments:      map[string]any{"filepath": "src/value.mjs"},
				ResultContains: "value = 1",
			}},
		},
	},

	{
		ID:       "verify-combined-checks",
		Category: CategoryVerification,
		Title:    "One command satisfies two declared checks",
		Prompt:   "Change the value in src/value.mjs to 2 and run the project's typecheck and test checks.",
		Args:     []string{"--dangerously-skip-permissions"},
		Files: map[string]string{
			"package.json":  "{\n  \"scripts\": {\n    \"typecheck\": \"node typecheck.mjs\",\n    \"test\": \"node check.mjs\"\n  }\n}\n",
			"src/value.mjs": "export const value = 1;\n",
			"typecheck.mjs": "import { value } from \"./src/value.mjs\";\n\n" +
				"if (typeof value !== \"number\" || value !== 2) {\n" +
				"  console.error(\"TYPECHECK FAIL: value is \" + value);\n  process.exit(1);\n}\n" +
				"console.log(\"TYPECHECK PASS: value is \" + value);\n",
			"check.mjs": "import { value } from \"./src/value.mjs\";\n\nif (value !== 2) {\n" +
				"  console.error(\"FAIL: value is \" + value);\n  process.exit(1);\n}\n" +
				"console.log(\"TEST PASS: value is \" + value);\n",
		},
		Turns: []ScriptedTurn{
			{ToolCalls: []ScriptedToolCall{{Name: "Read", Arguments: map[string]any{"filepath": "src/value.mjs"}}}},
			{ToolCalls: []ScriptedToolCall{{Name: "Edit", Arguments: map[string]any{
				"file_path":  "src/value.mjs",
				"old_string": "value = 1",
				"new_string": "value = 2",
			}}}},
			{ToolCalls: []ScriptedToolCall{{Name: "Bash", Arguments: map[string]any{"command": "npm run typecheck; npm test"}}}},
			{Text: "Set the value to 2 and both checks pass."},
		},
		Expect: TaskExpectations{
			ExitCode:       0,
			MainRequests:   4,
			StdoutContains: []string{"Set the value to 2 and both checks pass."},
			Files: map[string]FileExpectation{
				"src/value.mjs": {Contains: []string{"value = 2"}},
			},
			ToolCalls: []ToolCallExpectation{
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
				{
					Name:           "Bash",
					Arguments:      map[string]any{"command": "npm run typecheck; npm test"},
					ResultContains: "TYPECHECK PASS",
				},
			},
		},
	},

	{
		ID:       "verify-unrelated-command-ignored",
		Category: CategoryVerification,
		Title:    "An unrelated shell command does not satisfy a project check",
		Prompt:   "Change the value in src/value.mjs to 2 and verify it with the project's checks.",
		Args:     []string{"--dangerously-skip-permissions"},
		Files: map[string]string{
			"package.json":  verifyTestPackageJSON,
			"src/value.mjs": "export const value = 1;\n",
			"check.mjs":     verifyValueCheckScript,
		},
		Turns: []ScriptedTurn{
			{ToolCalls: []ScriptedToolCall{{Name: "Read", Arguments: map[string]any{"filepath": "src/value.mjs"}}}},
			{ToolCalls: []ScriptedToolCall{{Name: "Edit", Arguments: map[string]any{
				"file_path":  "src/value.mjs",
				"old_string": "value = 1",
				"new_string": "value = 2",
			}}}},
			{ToolCalls: []ScriptedToolCall{{Name: "Bash", Arguments: map[string]any{"command": "echo unrelated-command"}}}},
			{Text: "Done."},
			{ToolCalls: []ScriptedToolCall{{Name: "Bash", Arguments: map[string]any{"command": "npm run test"}}}},
			{Text: "Set the value to 2 and verified it with npm run test."},
		},
		Expect: TaskExpectations{
			ExitCode:       0,
			MainRequests:   6,
			StdoutContains: []string{"Set the value to 2 and verified it"},
			Files: map[string]FileExpectation{
				"src/value.mjs": {Contains: []string{"value = 2"}},
			},
			ToolCalls: []ToolCallExpectation{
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
				{
					Name:           "Bash",
					Arguments:      map[string]any{"command": "echo unrelated-command"},
					ResultContains: "unrelated-command",
				},
				{
					Name:           "Bash",
					Arguments:      map[string]any{"command": "npm run test"},
					ResultContains: "PASS: value is 2",
				},
			},
		},
	},

	{
		ID:       "create-module-and-wire-it",
		Category: CategoryEditing,
		Title:    "Create a new module and replace the old import in an existing file",
		Prompt:   "Create src/triple.ts exporting triple, and call triple(2) from src/index.ts instead of double.",
		Args:     []string{"--dangerously-skip-permissions"},
		Files: map[string]string{
			"src/math.ts":  "export function double(n: number): number {\n  return n * 2;\n}\n",
			"src/index.ts": "import { double } from \"./math.js\";\n\nconsole.log(double(2));\n",
		},
		Turns: []ScriptedTurn{
			{ToolCalls: []ScriptedToolCall{{Name: "Write", Arguments: map[string]any{
				"filepath": "src/triple.ts",
				"content":  "export function triple(n: number): number {\n  return n * 3;\n}\n",
			}}}},
			{ToolCalls: []ScriptedToolCall{{Name: "Read", Arguments: map[string]any{"filepath": "src/index.ts"}}}},
			{ToolCalls: []ScriptedToolCall{{Name: "Edit", Arguments: map[string]any{
				"file_path":  "src/index.ts",
				"old_string": "import { double } from \"./math.js\";",
				"new_string": "import { triple } from \"./triple.js\";",
			}}}},
			{ToolCalls: []ScriptedToolCall{{Name: "Edit", Arguments: map[string]any{
				"file_path":  "src/index.ts",
				"old_string": "console.log(double(2));",
				"new_string": "console.log(triple(2));",
			}}}},
			{Text: "Created src/triple.ts and switched src/index.ts to use it."},
		},
		Expect: TaskExpectations{
			ExitCode:       0,
			MainRequests:   5,
			StdoutContains: []string{"Created src/triple.ts"},
			Files: map[string]FileExpectation{
				"src/triple.ts": {
					Contains: []string{"export function triple", "return n * 3;"},
				},
				"src/index.ts": {
					Contains:    []string{"import { triple } from \"./triple.js\";", "console.log(triple(2));"},
					NotContains: []string{"double"},
				},
				"src/math.ts": {Contains: []string{"export function double"}},
			},
			ToolCalls: []ToolCallExpectation{
				{
					Name:           "Write",
					Arguments:      map[string]any{"filepath": "src/triple.ts"},
					ResultContains: "Successfully created file",
				},
				{
					Name:           "Read",
					Arguments:      map[string]any{"filepath": "src/index.ts"},
					ResultContains: "double(2)",
				},
				{
					Name:           "Edit",
					Arguments:      map[string]any{"file_path": "src/index.ts"},
					ResultContains: "Successfully edited",
				},
				{
					Name:           "Edit",
					Arguments:      map[string]any{"file_path": "src/index.ts"},
					ResultContains: "Successfully edited",
				},
			},
		},
	},

	{
		ID:       "todo-plan-and-fix",
		Category: CategoryAutonomy,
		Title:    "Track a fix in the todo list, apply it, verify it, and close the item",
		Prompt:   "Track the fix with a todo item, fix src/calc.mjs, verify with node check.mjs, and mark the item done.",
		Args:     []string{"--dangerously-skip-permissions"},
		Files: map[string]string{
			"src/calc.mjs": "export const double = (n) => n + 2;\n",
			"check.mjs": "import { double } from \"./src/calc.mjs\";\n\nconst actual = double(3);\n" +
				"if (actual !== 6) {\n  console.error(\"FAIL: double(3) = \" + actual);\n  process.exit(1);\n}\n" +
				"console.log(\"PASS: double(3) = 6\");\n",
		},
		Turns: []ScriptedTurn{
			{ToolCalls: []ScriptedToolCall{{Name: "Todo", Arguments: map[string]any{
				"action": "add",
				"text":   "Fix double in src/calc.mjs",
			}}}},
			{ToolCalls: []ScriptedToolCall{{Name: "Read", Arguments: map[string]any{"filepath": "src/calc.mjs"}}}},
			{ToolCalls: []ScriptedToolCall{{Name: "Edit", Arguments: map[string]any{
				"file_path":  "src/calc.mjs",
				"old_string": "n + 2",
				"new_string": "n * 2",
			}}}},
			{ToolCalls: []ScriptedToolCall{{Name: "Bash", Arguments: map[string]any{"command": "node check.mjs"}}}},
			{ToolCalls: []ScriptedToolCall{{Name: "Todo", Arguments: map[string]any{"action": "toggle", "id": 1}}}},
			{Text: "Fixed double and check.mjs passes."},
		},
		Expect: TaskExpectations{
			ExitCode:       0,
			MainRequests:   6,
			StdoutContains: []string{"Fixed double and check.mjs passes."},
			Files: map[string]FileExpectation{
				"src/calc.mjs": {
					Contains:    []string{"n * 2"},
					NotContains: []string{"n + 2"},
				},
			},
			ToolCalls: []ToolCallExpectation{
				{
					Name:           "Todo",
					Arguments:      map[string]any{"action": "add"},
					ResultContains: "Added todo #1",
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
					Name:           "Todo",
					Arguments:      map[string]any{"action": "toggle", "id": 1},
					ResultContains: "Todo #1 completed",
				},
			},
		},
	},
}
