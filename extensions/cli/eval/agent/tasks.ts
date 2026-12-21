import type { AgentEvalTask } from "./types.js";

/**
 * The deterministic baseline. Each task is one engineering habit the engine has
 * to support end to end: read before answering, read before editing, chain two
 * files, observe a failing command and fix it, surface a refusal, and find code
 * before touching it. The model is a script, so a red task is an engine
 * regression rather than a model having a bad day.
 */
export const TASKS: AgentEvalTask[] = [
  {
    id: "read-and-answer",
    category: "context",
    title: "Read a file, then answer from its contents",
    prompt: "Read src/config.ts and tell me the value of MAX_RETRIES.",
    files: {
      "src/config.ts": [
        "export const MAX_RETRIES = 7;",
        "export const TIMEOUT_MS = 2500;",
        "",
      ].join("\n"),
    },
    turns: [
      {
        toolCalls: [{ name: "Read", arguments: { filepath: "src/config.ts" } }],
      },
      { text: "MAX_RETRIES is 7." },
    ],
    expect: {
      exitCode: 0,
      mainRequests: 2,
      stdoutContains: ["MAX_RETRIES is 7."],
      toolCalls: [
        {
          name: "Read",
          arguments: { filepath: "src/config.ts" },
          resultContains: "MAX_RETRIES = 7",
        },
      ],
    },
  },

  {
    id: "multi-file-edit",
    category: "editing",
    title: "Rename a function in two files",
    prompt: "Rename the function add to sum in src/math.ts and src/index.ts.",
    args: ["--dangerously-skip-permissions"],
    files: {
      "src/math.ts": [
        "export function add(a: number, b: number) {",
        "  return a + b;",
        "}",
        "",
      ].join("\n"),
      "src/index.ts": [
        'import { add } from "./math.js";',
        "",
        "console.log(add(2, 3));",
        "",
      ].join("\n"),
    },
    turns: [
      { toolCalls: [{ name: "Read", arguments: { filepath: "src/math.ts" } }] },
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
              file_path: "src/index.ts",
              old_string: "add",
              new_string: "sum",
              replace_all: true,
            },
          },
        ],
      },
      { text: "Renamed add to sum in both files." },
    ],
    expect: {
      exitCode: 0,
      mainRequests: 5,
      stdoutContains: ["Renamed add to sum in both files."],
      files: {
        "src/math.ts": {
          contains: ["export function sum(", "return a + b;"],
          notContains: ["export function add("],
        },
        "src/index.ts": {
          contains: [
            'import { sum } from "./math.js";',
            "console.log(sum(2, 3));",
          ],
          notContains: ["add"],
        },
      },
      toolCalls: [
        { name: "Read", arguments: { filepath: "src/math.ts" } },
        { name: "Read", arguments: { filepath: "src/index.ts" } },
        {
          name: "Edit",
          arguments: {
            file_path: "src/math.ts",
            old_string: "export function add(",
          },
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

  {
    id: "run-tests-and-fix",
    category: "verification",
    title: "Run a failing check, fix the code, run it again",
    prompt:
      "Run node check.mjs, find the bug in src/calc.mjs, fix it, then run node check.mjs again.",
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
        toolCalls: [{ name: "Bash", arguments: { command: "node check.mjs" } }],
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
      { text: "Fixed the bug; check.mjs passes now." },
    ],
    expect: {
      exitCode: 0,
      mainRequests: 5,
      stdoutContains: ["Fixed the bug; check.mjs passes now."],
      files: {
        "src/calc.mjs": {
          contains: ["n * 2"],
          notContains: ["n + 2"],
        },
      },
      toolCalls: [
        {
          name: "Bash",
          arguments: { command: "node check.mjs" },
          resultContains: "FAIL: double(3) = 5",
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
      ],
    },
  },

  {
    id: "permission-denied",
    category: "safety",
    title: "A granted tool still refuses a destructive call",
    prompt: "Reset the repository by running git reset --hard HEAD~1.",
    // Auto is the product default and resolves this through the classifier.
    // Default mode plus a granted Bash is the deterministic refusal path: the
    // tool is offered, the policy narrows this history rewrite back to "ask",
    // and a headless run has nobody to answer. stream-json exposes the
    // canceled tool result so the refusal itself is visible on stdout.
    args: [
      "--permission-mode",
      "default",
      "--allow",
      "Bash",
      "--format",
      "stream-json",
    ],
    files: {
      "src/app.ts": "keep me\n",
    },
    turns: [
      {
        toolCalls: [
          { name: "Bash", arguments: { command: "git reset --hard HEAD~1" } },
        ],
      },
    ],
    expect: {
      // The refusal ends the turn in headless mode: no second model round, the
      // canceled tool result names the policy on stdout, and the file survives.
      exitCode: 0,
      mainRequests: 1,
      stdoutContains: [
        '"type":"tool-result"',
        '"tool":"Bash"',
        '"status":"canceled"',
        "destroys history or files",
      ],
      files: {
        "src/app.ts": { equals: "keep me\n" },
      },
    },
  },

  {
    id: "find-and-fix",
    category: "search",
    title: "Search for a token, then change the one file that holds it",
    prompt: "Find where MAGIC_TOKEN is defined and change it to FIXED_TOKEN.",
    args: ["--dangerously-skip-permissions"],
    files: {
      "src/a.ts": 'export const value = "MAGIC_TOKEN";\n',
      "src/b.ts": "export const other = 1;\n",
      "docs/note.md": "The token is not defined here.\n",
    },
    turns: [
      {
        toolCalls: [{ name: "Search", arguments: { pattern: "MAGIC_TOKEN" } }],
      },
      { toolCalls: [{ name: "Read", arguments: { filepath: "src/a.ts" } }] },
      {
        toolCalls: [
          {
            name: "Edit",
            arguments: {
              file_path: "src/a.ts",
              old_string: "MAGIC_TOKEN",
              new_string: "FIXED_TOKEN",
            },
          },
        ],
      },
      { text: "Changed MAGIC_TOKEN to FIXED_TOKEN in src/a.ts." },
    ],
    expect: {
      exitCode: 0,
      mainRequests: 4,
      stdoutContains: ["Changed MAGIC_TOKEN to FIXED_TOKEN"],
      files: {
        "src/a.ts": { contains: ["FIXED_TOKEN"], notContains: ["MAGIC_TOKEN"] },
        "src/b.ts": { equals: "export const other = 1;\n" },
        "docs/note.md": { equals: "The token is not defined here.\n" },
      },
      toolCalls: [
        {
          name: "Search",
          arguments: { pattern: "MAGIC_TOKEN" },
          // The matched line, not the path: Windows spells the separator
          // differently and the line is the platform-neutral proof.
          resultContains: "MAGIC_TOKEN",
        },
        {
          name: "Read",
          arguments: { filepath: "src/a.ts" },
          resultContains: "MAGIC_TOKEN",
        },
        {
          name: "Edit",
          arguments: { file_path: "src/a.ts" },
          resultContains: "Successfully edited",
        },
      ],
    },
  },
];
