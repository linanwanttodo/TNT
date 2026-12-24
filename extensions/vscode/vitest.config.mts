import path from "path";
import { fileURLToPath } from "url";

const here = path.dirname(fileURLToPath(import.meta.url));

/**
 * The extension bundles `core` through esbuild; unit tests need the same
 * resolution without relying on a node_modules symlink being installed.
 */
export default {
  resolve: {
    alias: [
      {
        find: /^core\/(.*)$/,
        replacement: path.resolve(here, "../../core/$1"),
      },
      {
        find: /^core$/,
        replacement: path.resolve(here, "../../core/index.ts"),
      },
    ],
  },
  test: {
    include: ["src/**/*.test.ts"],
    setupFiles: ["./vitest.global-dir-setup.ts"],
  },
};
