// 文件与命令工具的契约：带过滤的搜索、glob、多改、删除到回收站、目录列表、失败补丁，以及
// 在输出被截断后仍保留下来的非零 shell 退出码。
//
// 来源：extensions/cli/eval/agent/tasksCommands.ts
package agent

const noisyScript = "console.log(\"start-marker\");\n" +
	"for (let i = 0; i < 2000; i += 1) {\n" +
	"  console.log(\"noise line \" + i + \" \" + \"x\".repeat(50));\n" +
	"}\n" +
	"console.log(\"end-marker\");\n" +
	"process.exit(4);\n"

// commandTasks 对应 COMMAND_TASKS。
var commandTasks = []AgentEvalTask{
	{
		ID:       "search-file-pattern",
		Category: CategorySearch,
		Title:    "Search restricts matches to the requested file pattern",
		Prompt:   "Search for MAGIC_TOKEN only in TypeScript files and tell me which file defines it.",
		Files: map[string]string{
			"src/a.ts":     "export const MAGIC_TOKEN = \"defined-in-ts\";\n",
			"src/b.ts":     "export const other = 1;\n",
			"docs/note.md": "MAGIC_TOKEN is mentioned in markdown only.\n",
		},
		Turns: []ScriptedTurn{
			{ToolCalls: []ScriptedToolCall{{Name: "Search", Arguments: map[string]any{
				"pattern":      "MAGIC_TOKEN",
				"file_pattern": "*.ts",
			}}}},
			{Text: "src/a.ts defines MAGIC_TOKEN."},
		},
		Expect: TaskExpectations{
			ExitCode:       0,
			MainRequests:   2,
			StdoutContains: []string{"src/a.ts defines MAGIC_TOKEN."},
			ToolCalls: []ToolCallExpectation{{
				Name: "Search",
				Arguments: map[string]any{
					"pattern":      "MAGIC_TOKEN",
					"file_pattern": "*.ts",
				},
				ResultContains:    "defined-in-ts",
				ResultNotContains: "note.md",
			}},
		},
	},

	{
		ID:       "glob-finds-ts-files",
		Category: CategorySearch,
		Title:    "Glob lists TypeScript files and excludes other extensions",
		Prompt:   "Find all TypeScript files and tell me the name of the one under src.",
		Files: map[string]string{
			"src/feature.ts": "export const feature = 1;\n",
			"docs/guide.md":  "# Guide\n",
			"README.md":      "# Project\n",
		},
		Turns: []ScriptedTurn{
			{ToolCalls: []ScriptedToolCall{{Name: "Glob", Arguments: map[string]any{"pattern": "**/*.ts"}}}},
			{Text: "The TypeScript file is feature.ts."},
		},
		Expect: TaskExpectations{
			ExitCode:       0,
			MainRequests:   2,
			StdoutContains: []string{"feature.ts"},
			ToolCalls: []ToolCallExpectation{{
				Name:              "Glob",
				Arguments:         map[string]any{"pattern": "**/*.ts"},
				ResultContains:    "feature.ts",
				ResultNotContains: "guide.md",
			}},
		},
	},

	{
		ID:       "multiedit-two-changes",
		Category: CategoryEditing,
		Title:    "MultiEdit applies several changes to one file atomically",
		Prompt:   "Change HOST to api.example.com and PORT to 8080 in src/config.ts.",
		Args:     []string{"--dangerously-skip-permissions"},
		Files: map[string]string{
			"src/config.ts": "export const HOST = \"localhost\";\nexport const PORT = 3000;\nexport const DEBUG = true;\n",
		},
		Turns: []ScriptedTurn{
			{ToolCalls: []ScriptedToolCall{{Name: "Read", Arguments: map[string]any{"filepath": "src/config.ts"}}}},
			{ToolCalls: []ScriptedToolCall{{Name: "MultiEdit", Arguments: map[string]any{
				"file_path": "src/config.ts",
				"edits": []any{
					map[string]any{"old_string": "HOST = \"localhost\"", "new_string": "HOST = \"api.example.com\""},
					map[string]any{"old_string": "PORT = 3000", "new_string": "PORT = 8080"},
				},
			}}}},
			{Text: "Updated HOST and PORT in src/config.ts."},
		},
		Expect: TaskExpectations{
			ExitCode:       0,
			MainRequests:   3,
			StdoutContains: []string{"Updated HOST and PORT"},
			Files: map[string]FileExpectation{
				"src/config.ts": {
					Contains:    []string{"HOST = \"api.example.com\"", "PORT = 8080", "DEBUG = true"},
					NotContains: []string{"localhost", "PORT = 3000"},
				},
			},
			ToolCalls: []ToolCallExpectation{
				{
					Name:           "Read",
					Arguments:      map[string]any{"filepath": "src/config.ts"},
					ResultContains: "PORT = 3000",
				},
				{
					Name:           "MultiEdit",
					Arguments:      map[string]any{"file_path": "src/config.ts"},
					ResultContains: "with 2 edits",
				},
			},
		},
	},

	{
		ID:       "delete-file-moves-to-trash",
		Category: CategoryEditing,
		Title:    "Delete removes one file and leaves its neighbor untouched",
		Prompt:   "Delete src/obsolete.ts.",
		Args:     []string{"--dangerously-skip-permissions"},
		Files: map[string]string{
			"src/obsolete.ts": "export const obsolete = true;\n",
			"src/keep.ts":     "export const keep = true;\n",
		},
		Turns: []ScriptedTurn{
			{ToolCalls: []ScriptedToolCall{{Name: "Delete", Arguments: map[string]any{"filepath": "src/obsolete.ts"}}}},
			{Text: "Deleted src/obsolete.ts."},
		},
		Expect: TaskExpectations{
			ExitCode:       0,
			MainRequests:   2,
			StdoutContains: []string{"Deleted src/obsolete.ts."},
			AbsentFiles:    []string{"src/obsolete.ts"},
			Files: map[string]FileExpectation{
				"src/keep.ts": {Equals: fileEquals("export const keep = true;\n")},
			},
			ToolCalls: []ToolCallExpectation{{
				Name:           "Delete",
				Arguments:      map[string]any{"filepath": "src/obsolete.ts"},
				ResultContains: "recoverable at",
			}},
		},
	},

	{
		ID:       "list-directory-entries",
		Category: CategoryContext,
		Title:    "List shows one directory's entries without descending",
		Prompt:   "List the files in src and tell me what is there.",
		Files: map[string]string{
			"src/app.ts":     "export const app = 1;\n",
			"docs/readme.md": "docs\n",
		},
		Turns: []ScriptedTurn{
			{ToolCalls: []ScriptedToolCall{{Name: "List", Arguments: map[string]any{"dirpath": "src"}}}},
			{Text: "src contains app.ts."},
		},
		Expect: TaskExpectations{
			ExitCode:       0,
			MainRequests:   2,
			StdoutContains: []string{"src contains app.ts."},
			ToolCalls: []ToolCallExpectation{{
				Name:              "List",
				Arguments:         map[string]any{"dirpath": "src"},
				ResultContains:    "app.ts",
				ResultNotContains: "readme.md",
			}},
		},
	},

	{
		ID:       "apply-patch-failure-leaves-files",
		Category: CategoryEditing,
		Title:    "A patch with an unmatched hunk changes no file",
		Prompt:   "Apply a patch that adds src/new.ts and updates src/a.ts, and report the result.",
		Args:     []string{"--dangerously-skip-permissions"},
		Files: map[string]string{
			"src/a.ts": "export const a = 1;\n",
		},
		Turns: []ScriptedTurn{
			{ToolCalls: []ScriptedToolCall{{Name: "ApplyPatch", Arguments: map[string]any{
				"patch": "*** Begin Patch\n*** Add File: src/new.ts\n+export const added = 1;\n" +
					"*** Update File: src/a.ts\n@@\n-export const a = 99;\n+export const a = 2;\n*** End Patch",
			}}}},
			{Text: "The patch failed and no file was changed."},
		},
		Expect: TaskExpectations{
			ExitCode:       0,
			MainRequests:   2,
			StdoutContains: []string{"no file was changed"},
			AbsentFiles:    []string{"src/new.ts"},
			Files: map[string]FileExpectation{
				"src/a.ts": {Equals: fileEquals("export const a = 1;\n")},
			},
			ToolCalls: []ToolCallExpectation{{
				Name:           "ApplyPatch",
				ResultContains: "no file was changed",
			}},
		},
	},

	{
		ID:       "bash-nonzero-exit-shown",
		Category: CategoryVerification,
		Title:    "A failing shell command reports its exit status to the model",
		Prompt:   "Run node fail.mjs and report its exit code.",
		Args:     []string{"--dangerously-skip-permissions"},
		Files: map[string]string{
			"fail.mjs": "process.exit(3);\n",
		},
		Turns: []ScriptedTurn{
			{ToolCalls: []ScriptedToolCall{{Name: "Bash", Arguments: map[string]any{"command": "node fail.mjs"}}}},
			{Text: "The command exited with code 3."},
		},
		Expect: TaskExpectations{
			ExitCode:       0,
			MainRequests:   2,
			StdoutContains: []string{"exited with code 3"},
			ToolCalls: []ToolCallExpectation{{
				Name:           "Bash",
				Arguments:      map[string]any{"command": "node fail.mjs"},
				ResultContains: "Exit code 3",
			}},
		},
	},

	{
		ID:       "bash-truncated-output-keeps-exit",
		Category: CategoryVerification,
		Title:    "Truncated command output still carries the nonzero exit status",
		Prompt:   "Run node noisy.mjs and report whether it failed.",
		Args:     []string{"--dangerously-skip-permissions"},
		Files: map[string]string{
			"noisy.mjs": noisyScript,
		},
		Turns: []ScriptedTurn{
			{ToolCalls: []ScriptedToolCall{{Name: "Bash", Arguments: map[string]any{"command": "node noisy.mjs"}}}},
			{Text: "The command failed with exit code 4."},
		},
		Expect: TaskExpectations{
			ExitCode:       0,
			MainRequests:   2,
			StdoutContains: []string{"failed with exit code 4"},
			ToolCalls: []ToolCallExpectation{{
				Name:           "Bash",
				Arguments:      map[string]any{"command": "node noisy.mjs"},
				ResultContains: "Exit code 4",
			}},
		},
	},
}
