import { defineConfig } from "vitest/config";

export default defineConfig({
  test: {
    globals: true,
    environment: "node",
    setupFiles: ["./vitest.global-dir-setup.ts", "./vitest.setup.ts"],
    include: ["e2e/**/*.test.ts", "src/**/*.e2e.test.ts"],
    testTimeout: 30000,
    hookTimeout: 30000,
  },
  resolve: {
    extensions: [".js", ".ts", ".tsx", ".json"],
  },
});
