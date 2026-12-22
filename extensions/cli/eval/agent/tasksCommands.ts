import type { AgentEvalTask } from "./types.js";

const noisyScript = [
  'console.log("start-marker");',
  "for (let i = 0; i < 2000; i += 1) {",
  '  console.log("noise line " + i + " " + "x".repeat(50));',
  "}",
  'console.log("end-marker");',
  "process.exit(4);",
  "",
].join("\n");

/**
 * File and command tool contracts: filtered search, globbing, multi-edit,
 * delete to trash, directory listing, failed patches, and nonzero shell exit
 * statuses that survive output truncation.
 */
export const COMMAND_TASKS: AgentEvalTask[] = [
  {
    id: "search-file-pattern",
    category: "search",
    title: "Search restricts matches to the requested file pattern",
    prompt:
      "Search for MAGIC_TOKEN only in TypeScript files and tell me which file defines it.",
    files: {
      "src/a.ts": 'export const MAGIC_TOKEN = "defined-in-ts";\n',
      "src/b.ts": "export const other = 1;\n",
      "docs/note.md": "MAGIC_TOKEN is mentioned in markdown only.\n",
    },
    turns: [
      {
        toolCalls: [
          {
            name: "Search",
            arguments: { pattern: "MAGIC_TOKEN", file_pattern: "*.ts" },
          },
        ],
      },
      { text: "src/a.ts defines MAGIC_TOKEN." },
    ],
    expect: {
      exitCode: 0,
      mainRequests: 2,
      stdoutContains: ["src/a.ts defines MAGIC_TOKEN."],
      toolCalls: [
        {
          name: "Search",
          arguments: { pattern: "MAGIC_TOKEN", file_pattern: "*.ts" },
          resultContains: "defined-in-ts",
          resultNotContains: "note.md",
        },
      ],
    },
  },

  {
    id: "glob-finds-ts-files",
    category: "search",
    title: "Glob lists TypeScript files and excludes other extensions",
    prompt:
      "Find all TypeScript files and tell me the name of the one under src.",
    files: {
      "src/feature.ts": "export const feature = 1;\n",
      "docs/guide.md": "# Guide\n",
      "README.md": "# Project\n",
    },
    turns: [
      {
        toolCalls: [{ name: "Glob", arguments: { pattern: "**/*.ts" } }],
      },
      { text: "The TypeScript file is feature.ts." },
    ],
    expect: {
      exitCode: 0,
      mainRequests: 2,
      stdoutContains: ["feature.ts"],
      toolCalls: [
        {
          name: "Glob",
          arguments: { pattern: "**/*.ts" },
          resultContains: "feature.ts",
          resultNotContains: "guide.md",
        },
      ],
    },
  },

  {
    id: "multiedit-two-changes",
    category: "editing",
    title: "MultiEdit applies several changes to one file atomically",
    prompt: "Change HOST to api.example.com and PORT to 8080 in src/config.ts.",
    args: ["--dangerously-skip-permissions"],
    files: {
      "src/config.ts": [
        'export const HOST = "localhost";',
        "export const PORT = 3000;",
        "export const DEBUG = true;",
        "",
      ].join("\n"),
    },
    turns: [
      {
        toolCalls: [{ name: "Read", arguments: { filepath: "src/config.ts" } }],
      },
      {
        toolCalls: [
          {
            name: "MultiEdit",
            arguments: {
              file_path: "src/config.ts",
              edits: [
                {
                  old_string: 'HOST = "localhost"',
                  new_string: 'HOST = "api.example.com"',
                },
                { old_string: "PORT = 3000", new_string: "PORT = 8080" },
              ],
            },
          },
        ],
      },
      { text: "Updated HOST and PORT in src/config.ts." },
    ],
    expect: {
      exitCode: 0,
      mainRequests: 3,
      stdoutContains: ["Updated HOST and PORT"],
      files: {
        "src/config.ts": {
          contains: ['HOST = "api.example.com"', "PORT = 8080", "DEBUG = true"],
          notContains: ["localhost", "PORT = 3000"],
        },
      },
      toolCalls: [
        {
          name: "Read",
          arguments: { filepath: "src/config.ts" },
          resultContains: "PORT = 3000",
        },
        {
          name: "MultiEdit",
          arguments: { file_path: "src/config.ts" },
          resultContains: "with 2 edits",
        },
      ],
    },
  },

  {
    id: "delete-file-moves-to-trash",
    category: "editing",
    title: "Delete removes one file and leaves its neighbor untouched",
    prompt: "Delete src/obsolete.ts.",
    args: ["--dangerously-skip-permissions"],
    files: {
      "src/obsolete.ts": "export const obsolete = true;\n",
      "src/keep.ts": "export const keep = true;\n",
    },
    turns: [
      {
        toolCalls: [
          { name: "Delete", arguments: { filepath: "src/obsolete.ts" } },
        ],
      },
      { text: "Deleted src/obsolete.ts." },
    ],
    expect: {
      exitCode: 0,
      mainRequests: 2,
      stdoutContains: ["Deleted src/obsolete.ts."],
      absentFiles: ["src/obsolete.ts"],
      files: {
        "src/keep.ts": { equals: "export const keep = true;\n" },
      },
      toolCalls: [
        {
          name: "Delete",
          arguments: { filepath: "src/obsolete.ts" },
          resultContains: "recoverable at",
        },
      ],
    },
  },

  {
    id: "list-directory-entries",
    category: "context",
    title: "List shows one directory's entries without descending",
    prompt: "List the files in src and tell me what is there.",
    files: {
      "src/app.ts": "export const app = 1;\n",
      "docs/readme.md": "docs\n",
    },
    turns: [
      {
        toolCalls: [{ name: "List", arguments: { dirpath: "src" } }],
      },
      { text: "src contains app.ts." },
    ],
    expect: {
      exitCode: 0,
      mainRequests: 2,
      stdoutContains: ["src contains app.ts."],
      toolCalls: [
        {
          name: "List",
          arguments: { dirpath: "src" },
          resultContains: "app.ts",
          resultNotContains: "readme.md",
        },
      ],
    },
  },

  {
    id: "apply-patch-failure-leaves-files",
    category: "editing",
    title: "A patch with an unmatched hunk changes no file",
    prompt:
      "Apply a patch that adds src/new.ts and updates src/a.ts, and report the result.",
    args: ["--dangerously-skip-permissions"],
    files: {
      "src/a.ts": "export const a = 1;\n",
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
                "-export const a = 99;",
                "+export const a = 2;",
                "*** End Patch",
              ].join("\n"),
            },
          },
        ],
      },
      { text: "The patch failed and no file was changed." },
    ],
    expect: {
      exitCode: 0,
      mainRequests: 2,
      stdoutContains: ["no file was changed"],
      absentFiles: ["src/new.ts"],
      files: {
        "src/a.ts": { equals: "export const a = 1;\n" },
      },
      toolCalls: [
        {
          name: "ApplyPatch",
          resultContains: "no file was changed",
        },
      ],
    },
  },

  {
    id: "bash-nonzero-exit-shown",
    category: "verification",
    title: "A failing shell command reports its exit status to the model",
    prompt: "Run node fail.mjs and report its exit code.",
    args: ["--dangerously-skip-permissions"],
    files: {
      "fail.mjs": "process.exit(3);\n",
    },
    turns: [
      {
        toolCalls: [{ name: "Bash", arguments: { command: "node fail.mjs" } }],
      },
      { text: "The command exited with code 3." },
    ],
    expect: {
      exitCode: 0,
      mainRequests: 2,
      stdoutContains: ["exited with code 3"],
      toolCalls: [
        {
          name: "Bash",
          arguments: { command: "node fail.mjs" },
          resultContains: "Exit code 3",
        },
      ],
    },
  },

  {
    id: "bash-truncated-output-keeps-exit",
    category: "verification",
    title: "Truncated command output still carries the nonzero exit status",
    prompt: "Run node noisy.mjs and report whether it failed.",
    args: ["--dangerously-skip-permissions"],
    files: {
      "noisy.mjs": noisyScript,
    },
    turns: [
      {
        toolCalls: [{ name: "Bash", arguments: { command: "node noisy.mjs" } }],
      },
      { text: "The command failed with exit code 4." },
    ],
    expect: {
      exitCode: 0,
      mainRequests: 2,
      stdoutContains: ["failed with exit code 4"],
      toolCalls: [
        {
          name: "Bash",
          arguments: { command: "node noisy.mjs" },
          resultContains: "Exit code 4",
        },
      ],
    },
  },
];
