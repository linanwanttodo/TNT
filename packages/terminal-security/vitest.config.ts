import { defineConfig } from "vitest/config";

export default defineConfig({
  test: {
    coverage: {
      thresholds: { statements: 90, branches: 88, functions: 95, lines: 90 },
    },
    globals: true,
    environment: "node",
  },
});
