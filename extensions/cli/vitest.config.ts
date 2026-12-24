import path from "path";
import { defineConfig } from "vitest/config";

export default defineConfig({
  test: {
    globals: true,
    environment: "node",
    setupFiles: ["./vitest.global-dir-setup.ts", "./vitest.setup.ts"],
    exclude: [
      "**/node_modules/**",
      "**/dist/**",
      "**/*.e2e.*",
      "**/e2e/**",
      // The benchmark's fixtures are data: one of them is a test file on
      // purpose, because a spec that names the same symbols as its
      // implementation is exactly the distractor the near-miss track needs.
      "**/eval/retrieval/corpus/**",
    ],
    coverage: {
      reporter: ["text", "json", "html"],
      exclude: [
        "node_modules/",
        "dist/",
        "**/*.test.ts",
        "**/*.spec.ts",
        "**/test-utils/**",
        "**/types/**",
        "**/__mocks__/**",
        "eval/retrieval/corpus/",
      ],
      // The floor sits a little under the measured numbers. The engine moved
      // out of the CLI's measured tree into core, so the CLI host only now
      // covers 67.75 statements/lines, 79.93 branches and 77.1 functions; the
      // floor moves to that host-only baseline. Raise it when the numbers rise.
      thresholds: {
        statements: 67,
        branches: 79,
        functions: 77,
        lines: 67,
      },
    },
    // 30s starved process-spawning tests on loaded CI runners; 60s gives
    // them headroom without masking a hang (the terminal tool bounds itself).
    testTimeout: 60000,
    hookTimeout: 60000,
    // A loaded runner cannot give every test file its own worker: the suite
    // spawns processes and renders frames, and the starved ones time out
    // rather than fail. Unset locally (vitest's default parallelism), capped
    // in CI through TNT_TEST_MAX_WORKERS.
    maxWorkers: process.env.TNT_TEST_MAX_WORKERS
      ? Number(process.env.TNT_TEST_MAX_WORKERS)
      : undefined,
    // One retry in CI absorbs timing flakes of the classes above — process
    // spawning and frame rendering on a shared runner — while a consistently
    // broken test still fails both attempts.
    retry: process.env.CI ? 1 : 0,
  },
  resolve: {
    alias: [
      { find: "src", replacement: path.resolve(__dirname, "src") },
      { find: "core", replacement: path.resolve(__dirname, "../../core") },
      {
        find: "uuid",
        replacement: path.resolve(__dirname, "node_modules/uuid"),
      },
      {
        find: "gpt-tokenizer",
        replacement: path.resolve(__dirname, "node_modules/gpt-tokenizer"),
      },
      {
        find: "find-up",
        replacement: path.resolve(__dirname, "node_modules/find-up"),
      },
      {
        find: "diff",
        replacement: path.resolve(__dirname, "node_modules/diff"),
      },
      {
        find: /^@modelcontextprotocol\/sdk\/(.*)$/,
        replacement: path.resolve(
          __dirname,
          "node_modules/@modelcontextprotocol/sdk/dist/esm/$1",
        ),
      },
      {
        find: "@modelcontextprotocol/sdk",
        replacement: path.resolve(
          __dirname,
          "node_modules/@modelcontextprotocol/sdk/dist/esm/index.js",
        ),
      },
    ],
    extensions: [".js", ".ts", ".tsx", ".json"],
  },
});
