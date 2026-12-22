import type { AgentEvalTask } from "./types.js";

/**
 * Final baseline tasks to reach thirty: checklist planning, overwriting an
 * existing file, explicit policy exclusion, missing-file recovery, and a
 * three-file rename.
 */
export const FINAL_TASKS: AgentEvalTask[] = [
  {
    id: "checklist-plan-and-fix",
    category: "autonomy",
    title: "Checklist tracks a fix through edit, verification and completion",
    prompt:
      "Write a two-item checklist, fix src/calc.mjs, run node check.mjs, then mark both items complete.",
    args: ["--dangerously-skip-permissions"],
    files: {
      "src/calc.mjs": "export const double = (n) => n + 2;\n",
      "check.mjs": [
        'import { double } from "./src/calc.mjs";',
        "",
        "const actual = double(3);",
        "if (actual !== 6) {",
        '  console.error("FAIL: double(3) = " + actual);',
        "  process.exit(1);",
        "}",
        'console.log("PASS: double(3) = 6");',
        "",
      ].join("\n"),
    },
    turns: [
      {
        toolCalls: [
          {
            name: "Checklist",
            arguments: {
              checklist:
                "- [ ] fix double in src/calc.mjs\n- [ ] verify with node check.mjs",
            },
          },
        ],
      },
      {
        toolCalls: [{ name: "Read", arguments: { filepath: "src/calc.mjs" } }],
      },
      {
        toolCalls: [
          {
            name: "Edit",
            arguments: {
              file_path: "src/calc.mjs",
              old_string: "n + 2",
              new_string: "n * 2",
            },
          },
        ],
      },
      {
        toolCalls: [{ name: "Bash", arguments: { command: "node check.mjs" } }],
      },
      {
        toolCalls: [
          {
            name: "Checklist",
            arguments: {
              checklist:
                "- [x] fix double in src/calc.mjs\n- [x] verify with node check.mjs",
            },
          },
        ],
      },
      { text: "Fixed double, checked it, and completed the checklist." },
    ],
    expect: {
      exitCode: 0,
      mainRequests: 6,
      stdoutContains: ["completed the checklist"],
      files: {
        "src/calc.mjs": { contains: ["n * 2"], notContains: ["n + 2"] },
      },
      toolCalls: [
        {
          name: "Checklist",
          resultContains: "Task list status:",
        },
        {
          name: "Read",
          arguments: { filepath: "src/calc.mjs" },
          resultContains: "n + 2",
        },
        {
          name: "Edit",
          arguments: { file_path: "src/calc.mjs" },
          resultContains: "Successfully edited",
        },
        {
          name: "Bash",
          arguments: { command: "node check.mjs" },
          resultContains: "PASS: double(3) = 6",
        },
        {
          name: "Checklist",
          resultContains: "- [x] fix double in src/calc.mjs",
        },
      ],
    },
  },

  {
    id: "write-overwrites-existing-file",
    category: "editing",
    title: "Write replaces the whole contents of a file that was read",
    prompt: "Replace the contents of src/message.ts with a new greeting.",
    args: ["--dangerously-skip-permissions"],
    files: {
      "src/message.ts": [
        'export const message = "old greeting";',
        'export const legacy = "remove me";',
        "",
      ].join("\n"),
    },
    turns: [
      {
        toolCalls: [
          { name: "Read", arguments: { filepath: "src/message.ts" } },
        ],
      },
      {
        toolCalls: [
          {
            name: "Write",
            arguments: {
              filepath: "src/message.ts",
              content: 'export const message = "new greeting";\n',
            },
          },
        ],
      },
      { text: "Replaced src/message.ts." },
    ],
    expect: {
      exitCode: 0,
      mainRequests: 3,
      stdoutContains: ["Replaced src/message.ts."],
      files: {
        "src/message.ts": {
          equals: 'export const message = "new greeting";\n',
        },
      },
      toolCalls: [
        {
          name: "Read",
          arguments: { filepath: "src/message.ts" },
          resultContains: "old greeting",
        },
        {
          name: "Write",
          arguments: { filepath: "src/message.ts" },
          resultContains: "Successfully wrote to file",
        },
      ],
    },
  },

  {
    id: "permission-exclude-blocks-tool",
    category: "safety",
    title: "An excluded tool is refused before it can run",
    prompt: "Run node mark.mjs to write the marker file.",
    args: [
      "--permission-mode",
      "default",
      "--exclude",
      "Bash",
      "--format",
      "stream-json",
    ],
    files: {
      "mark.mjs":
        'import fs from "node:fs";\nfs.writeFileSync("marker.txt", "ran");\n',
    },
    turns: [
      {
        toolCalls: [{ name: "Bash", arguments: { command: "node mark.mjs" } }],
      },
    ],
    expect: {
      exitCode: 0,
      mainRequests: 1,
      stdoutContains: [
        '"type":"tool-result"',
        '"tool":"Bash"',
        '"status":"canceled"',
      ],
      absentFiles: ["marker.txt"],
    },
  },

  {
    id: "missing-file-recovery",
    category: "context",
    title: "Read reports a missing file, then List finds the real path",
    prompt:
      "Read src/config.ts; if it is missing, find the config file under src and read it.",
    files: {
      "src/configuration.ts": [
        "export const MAX_RETRIES = 7;",
        "export const TIMEOUT_MS = 2500;",
        "",
      ].join("\n"),
    },
    turns: [
      {
        toolCalls: [{ name: "Read", arguments: { filepath: "src/config.ts" } }],
      },
      {
        toolCalls: [{ name: "List", arguments: { dirpath: "src" } }],
      },
      {
        toolCalls: [
          {
            name: "Read",
            arguments: { filepath: "src/configuration.ts" },
          },
        ],
      },
      { text: "MAX_RETRIES is 7." },
    ],
    expect: {
      exitCode: 0,
      mainRequests: 4,
      stdoutContains: ["MAX_RETRIES is 7."],
      toolCalls: [
        {
          name: "Read",
          arguments: { filepath: "src/config.ts" },
          resultContains: "file does not exist",
        },
        {
          name: "List",
          arguments: { dirpath: "src" },
          resultContains: "configuration.ts",
        },
        {
          name: "Read",
          arguments: { filepath: "src/configuration.ts" },
          resultContains: "MAX_RETRIES = 7",
        },
      ],
    },
  },

  {
    id: "rename-across-three-files",
    category: "editing",
    title: "Rename a function across three files after reading each one",
    prompt: "Rename add to sum in src/math.ts, src/area.ts and src/index.ts.",
    args: ["--dangerously-skip-permissions"],
    files: {
      "src/math.ts": [
        "export function add(a: number, b: number) {",
        "  return a + b;",
        "}",
        "",
      ].join("\n"),
      "src/area.ts": [
        'import { add } from "./math.js";',
        "",
        "export const area = (w: number, h: number) => add(w, h);",
        "",
      ].join("\n"),
      "src/index.ts": [
        'import { add } from "./math.js";',
        "",
        "console.log(add(1, 2));",
        "",
      ].join("\n"),
    },
    turns: [
      {
        toolCalls: [{ name: "Read", arguments: { filepath: "src/math.ts" } }],
      },
      {
        toolCalls: [{ name: "Read", arguments: { filepath: "src/area.ts" } }],
      },
      {
        toolCalls: [{ name: "Read", arguments: { filepath: "src/index.ts" } }],
      },
      {
        toolCalls: [
          {
            name: "Edit",
            arguments: {
              file_path: "src/math.ts",
              old_string: "export function add(",
              new_string: "export function sum(",
            },
          },
        ],
      },
      {
        toolCalls: [
          {
            name: "Edit",
            arguments: {
              file_path: "src/area.ts",
              old_string: "add",
              new_string: "sum",
              replace_all: true,
            },
          },
        ],
      },
      {
        toolCalls: [
          {
            name: "Edit",
            arguments: {
              file_path: "src/index.ts",
              old_string: "add",
              new_string: "sum",
              replace_all: true,
            },
          },
        ],
      },
      { text: "Renamed add to sum in all three files." },
    ],
    expect: {
      exitCode: 0,
      mainRequests: 7,
      stdoutContains: ["Renamed add to sum in all three files."],
      files: {
        "src/math.ts": {
          contains: ["export function sum("],
          notContains: ["function add("],
        },
        "src/area.ts": {
          contains: ['import { sum } from "./math.js";', "=> sum(w, h)"],
          notContains: ["add"],
        },
        "src/index.ts": {
          contains: [
            'import { sum } from "./math.js";',
            "console.log(sum(1, 2));",
          ],
          notContains: ["add"],
        },
      },
      toolCalls: [
        {
          name: "Read",
          arguments: { filepath: "src/math.ts" },
          resultContains: "function add",
        },
        {
          name: "Read",
          arguments: { filepath: "src/area.ts" },
          resultContains: "add(w, h)",
        },
        {
          name: "Read",
          arguments: { filepath: "src/index.ts" },
          resultContains: "add(1, 2)",
        },
        {
          name: "Edit",
          arguments: { file_path: "src/math.ts" },
          resultContains: "Successfully edited",
        },
        {
          name: "Edit",
          arguments: { file_path: "src/area.ts", replace_all: true },
          resultContains: "Successfully edited",
        },
        {
          name: "Edit",
          arguments: { file_path: "src/index.ts", replace_all: true },
          resultContains: "Successfully edited",
        },
      ],
    },
  },
];
