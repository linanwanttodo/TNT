import path from "path";
import { defineConfig } from "vitest/config";

export default defineConfig({
  test: {
    globals: true,
    environment: "node",
    setupFiles: ["./vitest.global-dir-setup.ts", "./vitest.setup.ts"],
    exclude: ["**/node_modules/**", "**/dist/**", "**/*.e2e.*"],
    testTimeout: 60000,
    hookTimeout: 60000,
    maxWorkers: process.env.TNT_TEST_MAX_WORKERS
      ? Number(process.env.TNT_TEST_MAX_WORKERS)
      : undefined,
    retry: process.env.CI ? 1 : 0,
  },
  resolve: {
    alias: {
      src: path.resolve(__dirname, "src"),
    },
    extensions: [".js", ".ts", ".tsx", ".json"],
  },
});
