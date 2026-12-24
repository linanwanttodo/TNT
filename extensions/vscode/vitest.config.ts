import path from "path";

// Extension-host unit tests only (the GUI has its own vitest config).
// `core/*` resolves to the sibling core package's TypeScript sources,
// mirroring the esbuild bundle resolution. Plain object export (no
// `vitest/config` import) so the config loads even before install.
export default {
  resolve: {
    alias: [
      {
        find: /^core\/(.*)$/,
        replacement: path.resolve(__dirname, "../../core/$1"),
      },
    ],
  },
  test: {
    include: ["src/**/*.test.ts"],
    setupFiles: ["./vitest.global-dir-setup.ts"],
  },
};
