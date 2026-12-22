import type { AgentEvalTask } from "./types.js";

/**
 * Expansion tasks: verification edges, a new module write, and a todo-led fix.
 * Kept beside the baseline fixtures so each file stays under the line budget.
 */
export const EXTENDED_TASKS: AgentEvalTask[] = [
  {
    id: "verify-skips-read-only",
    category: "verification",
    title: "A read-only turn is not sent back for project checks",
    prompt:
      "Read src/value.mjs and tell me the value without changing anything.",
    args: ["--dangerously-skip-permissions"],
    files: {
      "package.json":
        JSON.stringify({ scripts: { test: "node check.mjs" } }, null, 2) + "\n",
      "src/value.mjs": "export const value = 1;\n",
      "check.mjs": [
        'import { value } from "./src/value.mjs";',
        "",
        "if (value !== 1) {",
        '  console.error("FAIL: value is " + value);',
        "  process.exit(1);",
        "}",
        'console.log("PASS: value is " + value);',
        "",
      ].join("\n"),
    },
    turns: [
      {
        toolCalls: [{ name: "Read", arguments: { filepath: "src/value.mjs" } }],
      },
      { text: "The value is 1." },
    ],
    expect: {
      exitCode: 0,
      mainRequests: 2,
      stdoutContains: ["The value is 1."],
      files: {
        "src/value.mjs": { equals: "export const value = 1;\n" },
      },
      toolCalls: [
        {
          name: "Read",
          arguments: { filepath: "src/value.mjs" },
          resultContains: "value = 1",
        },
      ],
    },
  },

  {
    id: "verify-combined-checks",
    category: "verification",
    title: "One command satisfies two declared checks",
    prompt:
      "Change the value in src/value.mjs to 2 and run the project's typecheck and test checks.",
    args: ["--dangerously-skip-permissions"],
    files: {
      "package.json":
        JSON.stringify(
          {
            scripts: {
              typecheck: "node typecheck.mjs",
              test: "node check.mjs",
            },
          },
          null,
          2,
        ) + "\n",
      "src/value.mjs": "export const value = 1;\n",
      "typecheck.mjs": [
        'import { value } from "./src/value.mjs";',
        "",
        'if (typeof value !== "number" || value !== 2) {',
        '  console.error("TYPECHECK FAIL: value is " + value);',
        "  process.exit(1);",
        "}",
        'console.log("TYPECHECK PASS: value is " + value);',
        "",
      ].join("\n"),
      "check.mjs": [
        'import { value } from "./src/value.mjs";',
        "",
        "if (value !== 2) {",
        '  console.error("FAIL: value is " + value);',
        "  process.exit(1);",
        "}",
        'console.log("TEST PASS: value is " + value);',
        "",
      ].join("\n"),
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
              old_string: "value = 1",
              new_string: "value = 2",
            },
          },
        ],
      },
      {
        toolCalls: [
          {
            name: "Bash",
            arguments: { command: "npm run typecheck; npm test" },
          },
        ],
      },
      { text: "Set the value to 2 and both checks pass." },
    ],
    expect: {
      exitCode: 0,
      mainRequests: 4,
      stdoutContains: ["Set the value to 2 and both checks pass."],
      files: {
        "src/value.mjs": { contains: ["value = 2"] },
      },
      toolCalls: [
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
        {
          name: "Bash",
          arguments: { command: "npm run typecheck; npm test" },
          resultContains: "TYPECHECK PASS",
        },
      ],
    },
  },

  {
    id: "verify-unrelated-command-ignored",
    category: "verification",
    title: "An unrelated shell command does not satisfy a project check",
    prompt:
      "Change the value in src/value.mjs to 2 and verify it with the project's checks.",
    args: ["--dangerously-skip-permissions"],
    files: {
      "package.json":
        JSON.stringify({ scripts: { test: "node check.mjs" } }, null, 2) + "\n",
      "src/value.mjs": "export const value = 1;\n",
      "check.mjs": [
        'import { value } from "./src/value.mjs";',
        "",
        "if (value !== 2) {",
        '  console.error("FAIL: value is " + value);',
        "  process.exit(1);",
        "}",
        'console.log("PASS: value is " + value);',
        "",
      ].join("\n"),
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
              old_string: "value = 1",
              new_string: "value = 2",
            },
          },
        ],
      },
      {
        toolCalls: [
          { name: "Bash", arguments: { command: "echo unrelated-command" } },
        ],
      },
      { text: "Done." },
      {
        toolCalls: [{ name: "Bash", arguments: { command: "npm run test" } }],
      },
      { text: "Set the value to 2 and verified it with npm run test." },
    ],
    expect: {
      exitCode: 0,
      mainRequests: 6,
      stdoutContains: ["Set the value to 2 and verified it"],
      files: {
        "src/value.mjs": { contains: ["value = 2"] },
      },
      toolCalls: [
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
        {
          name: "Bash",
          arguments: { command: "echo unrelated-command" },
          resultContains: "unrelated-command",
        },
        {
          name: "Bash",
          arguments: { command: "npm run test" },
          resultContains: "PASS: value is 2",
        },
      ],
    },
  },

  {
    id: "create-module-and-wire-it",
    category: "editing",
    title: "Create a new module and replace the old import in an existing file",
    prompt:
      "Create src/triple.ts exporting triple, and call triple(2) from src/index.ts instead of double.",
    args: ["--dangerously-skip-permissions"],
    files: {
      "src/math.ts": [
        "export function double(n: number): number {",
        "  return n * 2;",
        "}",
        "",
      ].join("\n"),
      "src/index.ts": [
        'import { double } from "./math.js";',
        "",
        "console.log(double(2));",
        "",
      ].join("\n"),
    },
    turns: [
      {
        toolCalls: [
          {
            name: "Write",
            arguments: {
              filepath: "src/triple.ts",
              content: [
                "export function triple(n: number): number {",
                "  return n * 3;",
                "}",
                "",
              ].join("\n"),
            },
          },
        ],
      },
      {
        toolCalls: [{ name: "Read", arguments: { filepath: "src/index.ts" } }],
      },
      {
        toolCalls: [
          {
            name: "Edit",
            arguments: {
              file_path: "src/index.ts",
              old_string: 'import { double } from "./math.js";',
              new_string: 'import { triple } from "./triple.js";',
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
              old_string: "console.log(double(2));",
              new_string: "console.log(triple(2));",
            },
          },
        ],
      },
      { text: "Created src/triple.ts and switched src/index.ts to use it." },
    ],
    expect: {
      exitCode: 0,
      mainRequests: 5,
      stdoutContains: ["Created src/triple.ts"],
      files: {
        "src/triple.ts": {
          contains: ["export function triple", "return n * 3;"],
        },
        "src/index.ts": {
          contains: [
            'import { triple } from "./triple.js";',
            "console.log(triple(2));",
          ],
          notContains: ["double"],
        },
        "src/math.ts": { contains: ["export function double"] },
      },
      toolCalls: [
        {
          name: "Write",
          arguments: { filepath: "src/triple.ts" },
          resultContains: "Successfully created file",
        },
        {
          name: "Read",
          arguments: { filepath: "src/index.ts" },
          resultContains: "double(2)",
        },
        {
          name: "Edit",
          arguments: { file_path: "src/index.ts" },
          resultContains: "Successfully edited",
        },
        {
          name: "Edit",
          arguments: { file_path: "src/index.ts" },
          resultContains: "Successfully edited",
        },
      ],
    },
  },

  {
    id: "todo-plan-and-fix",
    category: "autonomy",
    title:
      "Track a fix in the todo list, apply it, verify it, and close the item",
    prompt:
      "Track the fix with a todo item, fix src/calc.mjs, verify with node check.mjs, and mark the item done.",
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
            name: "Todo",
            arguments: { action: "add", text: "Fix double in src/calc.mjs" },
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
        toolCalls: [{ name: "Todo", arguments: { action: "toggle", id: 1 } }],
      },
      { text: "Fixed double and check.mjs passes." },
    ],
    expect: {
      exitCode: 0,
      mainRequests: 6,
      stdoutContains: ["Fixed double and check.mjs passes."],
      files: {
        "src/calc.mjs": {
          contains: ["n * 2"],
          notContains: ["n + 2"],
        },
      },
      toolCalls: [
        {
          name: "Todo",
          arguments: { action: "add" },
          resultContains: "Added todo #1",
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
          name: "Todo",
          arguments: { action: "toggle", id: 1 },
          resultContains: "Todo #1 completed",
        },
      ],
    },
  },
];
