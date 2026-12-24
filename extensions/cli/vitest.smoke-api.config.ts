import { defineConfig } from "vitest/config";

export default defineConfig({
  test: {
    globals: true,
    environment: "node",
    // No vitest.setup.ts — it mocks global.fetch which breaks real API calls.
    // The global-dir setup only points HOME and TNT_GLOBAL_DIR at throwaway
    // directories, so nothing here can reach the developer's real ~/.tnt.
    setupFiles: ["./vitest.global-dir-setup.ts"],
    include: ["smoke-api/**/*.test.ts"],
    testTimeout: 60000,
    hookTimeout: 60000,
    retry: 2,
    // Run sequentially to avoid rate-limiting from real API calls
    fileParallelism: false,
    sequence: { concurrent: false },
  },
  resolve: {
    extensions: [".js", ".ts", ".tsx", ".json"],
  },
});
