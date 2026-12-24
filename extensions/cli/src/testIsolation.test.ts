import fs from "fs";
import os from "os";
import path from "path";
import { fileURLToPath } from "url";

import { env } from "core/util/env.js";
import { describe, expect, it } from "vitest";

/**
 * Guard against the class of accident where a test rewrites the developer's
 * real ~/.tnt. The suite must run against a throwaway global directory, and no
 * test may derive a global directory path from the real home. Test files that
 * need to exercise the home anchor must override HOME or TNT_GLOBAL_DIR first.
 */
const repoRoot = path.resolve(
  path.dirname(fileURLToPath(import.meta.url)),
  "../../..",
);

const TEST_FILE = /\.(?:test|spec|vitest)\.(?:ts|tsx|mts|cts|js|mjs)$/;
const SKIP_DIRS = new Set([
  "node_modules",
  "dist",
  ".git",
  "coverage",
  "corpus",
  "out",
]);

const ISOLATED_CONFIGS = [
  "core/vitest.config.ts",
  "extensions/cli/vitest.config.ts",
  "extensions/cli/vitest.e2e.config.ts",
  "extensions/cli/vitest.smoke-api.config.ts",
  "extensions/vscode/vitest.config.ts",
  "extensions/vscode/vitest.config.mts",
];

function walk(dir: string, out: string[] = []): string[] {
  if (!fs.existsSync(dir)) return out;
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    if (SKIP_DIRS.has(entry.name)) continue;
    const full = path.join(dir, entry.name);
    if (entry.isDirectory()) walk(full, out);
    else out.push(full);
  }
  return out;
}

function stripComments(source: string): string {
  return source
    .replace(/\/\*[\s\S]*?\*\//g, "")
    .replace(/(^|[^:])\/\/.*$/gm, "$1");
}

describe("test isolation", () => {
  it("runs against a throwaway global directory", () => {
    const globalDir = process.env.TNT_GLOBAL_DIR;
    expect(globalDir).toBeTruthy();

    const resolved = path.resolve(globalDir as string);
    const tmp = path.resolve(os.tmpdir());
    expect(resolved.startsWith(tmp + path.sep)).toBe(true);
    expect(path.resolve(env.continueHome)).toBe(resolved);
  });

  it("never derives a global directory path from the real home in tests", () => {
    const testFiles = [
      ...walk(path.join(repoRoot, "core")),
      ...walk(path.join(repoRoot, "extensions")),
      ...walk(path.join(repoRoot, "packages")),
    ].filter((file) => TEST_FILE.test(file));

    const offenders: string[] = [];
    for (const file of testFiles) {
      const source = stripComments(fs.readFileSync(file, "utf8"));
      const usesHome = /\bhomedir\s*\(\s*\)/.test(source);
      const namesGlobalDir = /\.tnt\b/.test(source);
      if (usesHome && namesGlobalDir) {
        offenders.push(path.relative(repoRoot, file));
      }
    }

    expect(offenders).toEqual([]);
  });

  it("registers the global-dir isolation setup in every suite config", () => {
    const missing: string[] = [];
    for (const config of ISOLATED_CONFIGS) {
      const configPath = path.join(repoRoot, config);
      expect(fs.existsSync(configPath), config).toBe(true);
      const source = fs.readFileSync(configPath, "utf8");
      const referenced = [
        ...source.matchAll(/["']([^"']+\.(?:ts|mts|js|mjs))["']/g),
      ]
        .map((match) => match[1])
        .filter((value) => !value.startsWith("node:"))
        .map((value) => path.resolve(path.dirname(configPath), value))
        .filter((value) => fs.existsSync(value));

      const setsGlobalDir = referenced.some((file) =>
        fs.readFileSync(file, "utf8").includes("TNT_GLOBAL_DIR"),
      );
      if (!setsGlobalDir) missing.push(config);
    }

    expect(missing).toEqual([]);
  });
});
