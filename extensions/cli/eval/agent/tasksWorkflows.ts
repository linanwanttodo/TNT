import type { AgentEvalTask } from "./types.js";

const longFileLines = Array.from(
  { length: 80 },
  (_, index) =>
    `export const line${String(index + 1).padStart(2, "0")} = ${index + 1};`,
);

/**
 * Tool workflows beyond single-file edits: recovering from a failed edit,
 * applying a multi-file patch, reading a section, starting a background job,
 * and running a command that an explicit grant allows.
 */
export const WORKFLOW_TASKS: AgentEvalTask[] = [
  {
    id: "edit-rejects-stale-old-string",
    category: "editing",
    title: "A failed edit reaches the model, which re-reads and retries",
    prompt: "Read src/value.mjs and change the value to 2.",
    args: ["--dangerously-skip-permissions"],
    files: {
      "src/value.mjs": "export const value = 1;\n",
    },
    turns: [
      {
        toolCalls: [{ name: "Read", arguments: { filepath: "src/value.mjs" } }],
      },
      {
        toolCalls: [
          {
            name: "Edit",
            arguments: {
              file_path: "src/value.mjs",
              old_string: "value = 99",
              new_string: "value = 2",
            },
          },
        ],
      },
      {
        toolCalls: [{ name: "Read", arguments: { filepath: "src/value.mjs" } }],
      },
      {
        toolCalls: [
          {
            name: "Edit",
            arguments: {
              file_path: "src/value.mjs",
              old_string: "value = 1",
              new_string: "value = 2",
            },
          },
        ],
      },
      { text: "Re-read the file and set the value to 2." },
    ],
    expect: {
      exitCode: 0,
      mainRequests: 5,
      stdoutContains: ["set the value to 2"],
      files: {
        "src/value.mjs": {
          contains: ["value = 2"],
          notContains: ["value = 1"],
        },
      },
      toolCalls: [
        {
          name: "Read",
          arguments: { filepath: "src/value.mjs" },
          resultContains: "value = 1",
        },
        {
          name: "Edit",
          arguments: {
            file_path: "src/value.mjs",
            old_string: "value = 99",
          },
          resultContains: "old_string was not found",
        },
        {
          name: "Read",
          arguments: { filepath: "src/value.mjs" },
          resultContains: "value = 1",
        },
        {
          name: "Edit",
          arguments: { file_path: "src/value.mjs" },
          resultContains: "Successfully edited",
        },
      ],
    },
  },

  {
    id: "apply-patch-multiple-files",
    category: "editing",
    title: "One patch adds, updates and deletes files together",
    prompt:
      "Apply a single patch that adds src/new.ts, updates src/a.ts and src/b.ts, and deletes src/gone.ts.",
    args: ["--dangerously-skip-permissions"],
    files: {
      "src/a.ts": "export const a = 1;\n",
      "src/b.ts": "export const b = 1;\n",
      "src/gone.ts": "export const gone = true;\n",
    },
    turns: [
      {
        toolCalls: [
          {
            name: "ApplyPatch",
            arguments: {
              patch: [
                "*** Begin Patch",
                "*** Add File: src/new.ts",
                "+export const added = 1;",
                "*** Update File: src/a.ts",
                "@@",
                "-export const a = 1;",
                "+export const a = 2;",
                "*** Update File: src/b.ts",
                "@@",
                "-export const b = 1;",
                "+export const b = 3;",
                "*** Delete File: src/gone.ts",
                "*** End Patch",
              ].join("\n"),
            },
          },
        ],
      },
      { text: "Applied the patch to all four files." },
    ],
    expect: {
      exitCode: 0,
      mainRequests: 2,
      stdoutContains: ["Applied the patch to all four files."],
      files: {
        "src/new.ts": { equals: "export const added = 1;\n" },
        "src/a.ts": {
          contains: ["export const a = 2;"],
          notContains: ["a = 1"],
        },
        "src/b.ts": {
          contains: ["export const b = 3;"],
          notContains: ["b = 1"],
        },
      },
      absentFiles: ["src/gone.ts"],
      toolCalls: [
        {
          name: "ApplyPatch",
          resultContains: "Patch applied",
        },
      ],
    },
  },

  {
    id: "read-file-section",
    category: "context",
    title: "Read a bounded section of a larger file",
    prompt:
      "Read lines 40 through 50 of src/long.ts and tell me the value of line45.",
    files: {
      "src/long.ts": `${longFileLines.join("\n")}\n`,
    },
    turns: [
      {
        toolCalls: [
          {
            name: "Read",
            arguments: {
              filepath: "src/long.ts",
              start_line: 40,
              end_line: 50,
            },
          },
        ],
      },
      { text: "line45 is 45." },
    ],
    expect: {
      exitCode: 0,
      mainRequests: 2,
      stdoutContains: ["line45 is 45."],
      toolCalls: [
        {
          name: "Read",
          arguments: {
            filepath: "src/long.ts",
            start_line: 40,
            end_line: 50,
          },
          resultContains: "line45 = 45",
        },
      ],
    },
  },

  {
    id: "background-job-listing",
    category: "autonomy",
    title: "Start a background job and find it in the job list",
    prompt:
      "Start node slow.mjs in the background, then list the session's jobs.",
    args: ["--dangerously-skip-permissions"],
    files: {
      "slow.mjs": 'setTimeout(() => console.log("BG_DONE"), 200);\n',
    },
    turns: [
      {
        toolCalls: [
          {
            name: "Bash",
            arguments: { command: "node slow.mjs", run_in_background: true },
          },
        ],
      },
      {
        toolCalls: [{ name: "CheckBackgroundJob", arguments: {} }],
      },
      { text: "Started node slow.mjs and listed the background job." },
    ],
    expect: {
      exitCode: 0,
      mainRequests: 3,
      stdoutContains: ["listed the background job"],
      toolCalls: [
        {
          name: "Bash",
          arguments: { command: "node slow.mjs", run_in_background: true },
          resultContains: "Command started in background",
        },
        {
          name: "CheckBackgroundJob",
          resultContains: "slow.mjs",
        },
      ],
    },
  },

  {
    id: "permission-allow-safe-command",
    category: "safety",
    title: "An explicitly granted safe command runs in default mode",
    prompt: "Run the shell command echo ALLOWED_COMMAND_RAN.",
    args: ["--permission-mode", "default", "--allow", "Bash"],
    files: {},
    turns: [
      {
        toolCalls: [
          { name: "Bash", arguments: { command: "echo ALLOWED_COMMAND_RAN" } },
        ],
      },
      { text: "The granted Bash command ran." },
    ],
    expect: {
      exitCode: 0,
      mainRequests: 2,
      stdoutContains: ["The granted Bash command ran."],
      toolCalls: [
        {
          name: "Bash",
          arguments: { command: "echo ALLOWED_COMMAND_RAN" },
          resultContains: "ALLOWED_COMMAND_RAN",
        },
      ],
    },
  },
];
