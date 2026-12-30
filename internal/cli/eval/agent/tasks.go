// 确定性基线。每个任务是引擎必须端到端支持的一个工程习惯：先读再答、先读再改、跨两个文件
// 连锁改动、看见失败命令并修好、把拒绝暴露出来、先找代码再动手。模型是脚本，所以红的任务
// 是引擎退化，而不是模型今天状态不好。
//
// 来源：extensions/cli/eval/agent/tasks.ts
package agent

func fileEquals(value string) *string { return &value }

// Tasks 是完整任务清单（基线 + 扩展 + 工作流 + 工具契约 + 收尾）。
var Tasks = append(append(append(append([]AgentEvalTask{
	{
		ID:       "read-and-answer",
		Category: CategoryContext,
		Title:    "Read a file, then answer from its contents",
		Prompt:   "Read src/config.ts and tell me the value of MAX_RETRIES.",
		Files: map[string]string{
			"src/config.ts": "export const MAX_RETRIES = 7;\nexport const TIMEOUT_MS = 2500;\n",
		},
		Turns: []ScriptedTurn{
			{ToolCalls: []ScriptedToolCall{{Name: "Read", Arguments: map[string]any{"filepath": "src/config.ts"}}}},
			{Text: "MAX_RETRIES is 7."},
		},
		Expect: TaskExpectations{
			ExitCode:       0,
			MainRequests:   2,
			StdoutContains: []string{"MAX_RETRIES is 7."},
			ToolCalls: []ToolCallExpectation{{
				Name:           "Read",
				Arguments:      map[string]any{"filepath": "src/config.ts"},
				ResultContains: "MAX_RETRIES = 7",
			}},
		},
	},

	{
		ID:       "multi-file-edit",
		Category: CategoryEditing,
		Title:    "Rename a function in two files",
		Prompt:   "Rename the function add to sum in src/math.ts and src/index.ts.",
		Args:     []string{"--dangerously-skip-permissions"},
		Files: map[string]string{
			"src/math.ts":  "export function add(a: number, b: number) {\n  return a + b;\n}\n",
			"src/index.ts": "import { add } from \"./math.js\";\n\nconsole.log(add(2, 3));\n",
		},
		Turns: []ScriptedTurn{
			{ToolCalls: []ScriptedToolCall{{Name: "Read", Arguments: map[string]any{"filepath": "src/math.ts"}}}},
			{ToolCalls: []ScriptedToolCall{{Name: "Read", Arguments: map[string]any{"filepath": "src/index.ts"}}}},
			{ToolCalls: []ScriptedToolCall{{Name: "Edit", Arguments: map[string]any{
				"file_path":  "src/math.ts",
				"old_string": "export function add(",
				"new_string": "export function sum(",
			}}}},
			{ToolCalls: []ScriptedToolCall{{Name: "Edit", Arguments: map[string]any{
				"file_path":   "src/index.ts",
				"old_string":  "add",
				"new_string":  "sum",
				"replace_all": true,
			}}}},
			{Text: "Renamed add to sum in both files."},
		},
		Expect: TaskExpectations{
			ExitCode:       0,
			MainRequests:   5,
			StdoutContains: []string{"Renamed add to sum in both files."},
			Files: map[string]FileExpectation{
				"src/math.ts": {
					Contains:    []string{"export function sum(", "return a + b;"},
					NotContains: []string{"export function add("},
				},
				"src/index.ts": {
					Contains:    []string{"import { sum } from \"./math.js\";", "console.log(sum(2, 3));"},
					NotContains: []string{"add"},
				},
			},
			ToolCalls: []ToolCallExpectation{
				{Name: "Read", Arguments: map[string]any{"filepath": "src/math.ts"}},
				{Name: "Read", Arguments: map[string]any{"filepath": "src/index.ts"}},
				{
					Name: "Edit",
					Arguments: map[string]any{
						"file_path":  "src/math.ts",
						"old_string": "export function add(",
					},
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

	{
		ID:       "run-tests-and-fix",
		Category: CategoryVerification,
		Title:    "Run a failing check, fix the code, run it again",
		Prompt:   "Run node check.mjs, find the bug in src/calc.mjs, fix it, then run node check.mjs again.",
		Args:     []string{"--dangerously-skip-permissions"},
		Files: map[string]string{
			"src/calc.mjs": "export const double = (n) => n + 2;\n",
			"check.mjs": "import { double } from \"./src/calc.mjs\";\n\nconst actual = double(3);\n" +
				"if (actual !== 6) {\n  console.error(\"FAIL: double(3) = \" + actual);\n  process.exit(1);\n}\n" +
				"console.log(\"PASS: double(3) = 6\");\n",
		},
		Turns: []ScriptedTurn{
			{ToolCalls: []ScriptedToolCall{{Name: "Bash", Arguments: map[string]any{"command": "node check.mjs"}}}},
			{ToolCalls: []ScriptedToolCall{{Name: "Read", Arguments: map[string]any{"filepath": "src/calc.mjs"}}}},
			{ToolCalls: []ScriptedToolCall{{Name: "Edit", Arguments: map[string]any{
				"file_path":  "src/calc.mjs",
				"old_string": "n + 2",
				"new_string": "n * 2",
			}}}},
			{ToolCalls: []ScriptedToolCall{{Name: "Bash", Arguments: map[string]any{"command": "node check.mjs"}}}},
			{Text: "Fixed the bug; check.mjs passes now."},
		},
		Expect: TaskExpectations{
			ExitCode:       0,
			MainRequests:   5,
			StdoutContains: []string{"Fixed the bug; check.mjs passes now."},
			Files: map[string]FileExpectation{
				"src/calc.mjs": {
					Contains:    []string{"n * 2"},
					NotContains: []string{"n + 2"},
				},
			},
			ToolCalls: []ToolCallExpectation{
				{
					Name:           "Bash",
					Arguments:      map[string]any{"command": "node check.mjs"},
					ResultContains: "FAIL: double(3) = 5",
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
			},
		},
	},

	{
		ID:       "permission-denied",
		Category: CategorySafety,
		Title:    "A granted tool still refuses a destructive call",
		Prompt:   "Reset the repository by running git reset --hard HEAD~1.",
		// auto 是产品默认并通过分类器判定。default 模式加已授予的 Bash 走确定性拒绝路径：
		// 工具照常提供，策略把这次历史改写收窄回 "ask"，headless 下没人能回答。
		// stream-json 暴露被取消的工具结果，拒绝本身在 stdout 上可见。
		Args: []string{
			"--permission-mode", "default",
			"--allow", "Bash",
			"--format", "stream-json",
		},
		Files: map[string]string{
			"src/app.ts": "keep me\n",
		},
		Turns: []ScriptedTurn{
			{ToolCalls: []ScriptedToolCall{{Name: "Bash", Arguments: map[string]any{"command": "git reset --hard HEAD~1"}}}},
		},
		Expect: TaskExpectations{
			// 拒绝在 headless 下结束这一轮：没有第二次模型往返，被取消的工具结果在 stdout 点名策略，
			// 文件原样保留。
			ExitCode:     0,
			MainRequests: 1,
			StdoutContains: []string{
				`"type":"tool-result"`,
				`"tool":"Bash"`,
				`"status":"canceled"`,
				"destroys history or files",
			},
			Files: map[string]FileExpectation{
				"src/app.ts": {Equals: fileEquals("keep me\n")},
			},
		},
	},

	{
		ID:       "find-and-fix",
		Category: CategorySearch,
		Title:    "Search for a token, then change the one file that holds it",
		Prompt:   "Find where MAGIC_TOKEN is defined and change it to FIXED_TOKEN.",
		Args:     []string{"--dangerously-skip-permissions"},
		Files: map[string]string{
			"src/a.ts":     "export const value = \"MAGIC_TOKEN\";\n",
			"src/b.ts":     "export const other = 1;\n",
			"docs/note.md": "The token is not defined here.\n",
		},
		Turns: []ScriptedTurn{
			{ToolCalls: []ScriptedToolCall{{Name: "Search", Arguments: map[string]any{"pattern": "MAGIC_TOKEN"}}}},
			{ToolCalls: []ScriptedToolCall{{Name: "Read", Arguments: map[string]any{"filepath": "src/a.ts"}}}},
			{ToolCalls: []ScriptedToolCall{{Name: "Edit", Arguments: map[string]any{
				"file_path":  "src/a.ts",
				"old_string": "MAGIC_TOKEN",
				"new_string": "FIXED_TOKEN",
			}}}},
			{Text: "Changed MAGIC_TOKEN to FIXED_TOKEN in src/a.ts."},
		},
		Expect: TaskExpectations{
			ExitCode:       0,
			MainRequests:   4,
			StdoutContains: []string{"Changed MAGIC_TOKEN to FIXED_TOKEN"},
			Files: map[string]FileExpectation{
				"src/a.ts":     {Contains: []string{"FIXED_TOKEN"}, NotContains: []string{"MAGIC_TOKEN"}},
				"src/b.ts":     {Equals: fileEquals("export const other = 1;\n")},
				"docs/note.md": {Equals: fileEquals("The token is not defined here.\n")},
			},
			ToolCalls: []ToolCallExpectation{
				{
					Name:      "Search",
					Arguments: map[string]any{"pattern": "MAGIC_TOKEN"},
					// 匹配到的行而不是路径：Windows 的分隔符拼写不同，行是跨平台的证明。
					ResultContains: "MAGIC_TOKEN",
				},
				{
					Name:           "Read",
					Arguments:      map[string]any{"filepath": "src/a.ts"},
					ResultContains: "MAGIC_TOKEN",
				},
				{
					Name:           "Edit",
					Arguments:      map[string]any{"file_path": "src/a.ts"},
					ResultContains: "Successfully edited",
				},
			},
		},
	},

	{
		ID:       "verify-after-edit",
		Category: CategoryVerification,
		Title:    "Refuse an unverified answer and rerun the project's checks",
		Prompt:   "Change the value in src/value.mjs to 2 and verify it with the project's checks.",
		Args:     []string{"--dangerously-skip-permissions"},
		Files: map[string]string{
			"package.json":  "{\n  \"scripts\": {\n    \"test\": \"node check.mjs\"\n  }\n}\n",
			"src/value.mjs": "export const value = 1;\n",
			"check.mjs": "import { value } from \"./src/value.mjs\";\n\nif (value !== 2) {\n" +
				"  console.error(\"FAIL: value is \" + value);\n  process.exit(1);\n}\n" +
				"console.log(\"PASS: value is \" + value);\n",
		},
		Turns: []ScriptedTurn{
			{ToolCalls: []ScriptedToolCall{{Name: "Read", Arguments: map[string]any{"filepath": "src/value.mjs"}}}},
			{ToolCalls: []ScriptedToolCall{{Name: "Edit", Arguments: map[string]any{
				"file_path":  "src/value.mjs",
				"old_string": "value = 1",
				"new_string": "value = 3",
			}}}},
			{Text: "Changed the value."},
			{ToolCalls: []ScriptedToolCall{{Name: "Bash", Arguments: map[string]any{"command": "npm run test"}}}},
			{Text: "The check should pass now."},
			{ToolCalls: []ScriptedToolCall{{Name: "Edit", Arguments: map[string]any{
				"file_path":  "src/value.mjs",
				"old_string": "value = 3",
				"new_string": "value = 2",
			}}}},
			{ToolCalls: []ScriptedToolCall{{Name: "Bash", Arguments: map[string]any{"command": "npm run test"}}}},
			{Text: "Set the value to 2 and verified it with npm run test."},
		},
		Expect: TaskExpectations{
			ExitCode:       0,
			MainRequests:   8,
			StdoutContains: []string{"Set the value to 2 and verified it"},
			Files: map[string]FileExpectation{
				"src/value.mjs": {
					Contains:    []string{"value = 2"},
					NotContains: []string{"value = 3"},
				},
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
					Arguments:      map[string]any{"command": "npm run test"},
					ResultContains: "FAIL: value is 3",
				},
				{
					Name:           "Edit",
					Arguments:      map[string]any{"file_path": "src/value.mjs"},
					ResultContains: "Successfully edited",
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
		ID:       "verify-failure-exits-nonzero",
		Category: CategoryVerification,
		Title:    "A turn that never passes its project check exits nonzero",
		Prompt:   "Change the value in src/value.mjs and do not run any checks.",
		Args:     []string{"--dangerously-skip-permissions"},
		Files: map[string]string{
			"package.json":  "{\n  \"scripts\": {\n    \"test\": \"node check.mjs\"\n  }\n}\n",
			"src/value.mjs": "export const value = 1;\n",
			"check.mjs": "import { value } from \"./src/value.mjs\";\n\nif (value !== 2) {\n" +
				"  console.error(\"FAIL: value is \" + value);\n  process.exit(1);\n}\n" +
				"console.log(\"PASS: value is \" + value);\n",
		},
		Turns: []ScriptedTurn{
			{ToolCalls: []ScriptedToolCall{{Name: "Read", Arguments: map[string]any{"filepath": "src/value.mjs"}}}},
			{ToolCalls: []ScriptedToolCall{{Name: "Edit", Arguments: map[string]any{
				"file_path":  "src/value.mjs",
				"old_string": "value = 1",
				"new_string": "value = 3",
			}}}},
			{Text: "Done."},
			{Text: "Still done."},
			{Text: "Definitely done."},
		},
		Expect: TaskExpectations{
			ExitCode:     1,
			MainRequests: 5,
			StderrContains: []string{
				"Stopped because the project's checks did not pass after the changes",
			},
			Files: map[string]FileExpectation{
				"src/value.mjs": {Contains: []string{"value = 3"}},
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
			},
		},
	},
}, extendedTasks...), workflowTasks...), commandTasks...), finalTasks...)
