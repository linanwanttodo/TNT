import fs from "fs";
import path from "path";
import { fileURLToPath } from "url";

import { describe, expect, it } from "vitest";

const cliRoot = path.resolve(
  path.dirname(fileURLToPath(import.meta.url)),
  "..",
);
const repoRoot = path.resolve(cliRoot, "..", "..");
const engineRoot = path.join(repoRoot, "packages", "engine");

function sources(dir: string, found: string[] = []): string[] {
  let entries: fs.Dirent[];
  try {
    entries = fs.readdirSync(dir, { withFileTypes: true });
  } catch {
    return found;
  }
  for (const entry of entries) {
    if (entry.name === "node_modules" || entry.name === "dist") continue;
    const full = path.join(dir, entry.name);
    if (entry.isDirectory()) sources(full, found);
    else if (/\.tsx?$/.test(entry.name)) found.push(full);
  }
  return found;
}

const IMPORT = /(?:from|import)\s*\(?\s*["']([^"']+)["']/g;

function importsOf(file: string): string[] {
  return [...fs.readFileSync(file, "utf-8").matchAll(IMPORT)].map(
    (match) => match[1],
  );
}

describe("the hosts reach the engine through its package entry", () => {
  it("has no CLI source file importing the engine by path", () => {
    const offenders = [cliRoot, path.join(cliRoot, "e2e")]
      .flatMap((dir) => sources(dir))
      .flatMap((file) =>
        importsOf(file)
          .filter((specifier) => {
            if (specifier.includes("packages/engine/src")) return true;
            if (!specifier.startsWith(".")) return false;
            const target = path.resolve(path.dirname(file), specifier);
            return target.startsWith(path.join(engineRoot, "src"));
          })
          .map(
            (specifier) => `${path.relative(cliRoot, file)} -> ${specifier}`,
          ),
      );

    expect(offenders).toEqual([]);
  });

  it("has no VS Code source importing CLI source or engine source by path", () => {
    const vscodeSrc = path.join(repoRoot, "extensions", "vscode", "src");
    const offenders = sources(vscodeSrc).flatMap((file) =>
      importsOf(file)
        .filter((specifier) => {
          if (!specifier.startsWith(".")) return false;
          const target = path.resolve(path.dirname(file), specifier);
          return (
            target.startsWith(path.join(cliRoot, "src")) ||
            target.startsWith(path.join(engineRoot, "src"))
          );
        })
        .map(
          (specifier) => `${path.relative(vscodeSrc, file)} -> ${specifier}`,
        ),
    );

    expect(offenders).toEqual([]);
  });

  it("keeps the engine package linked, not vendored", () => {
    const pkg = JSON.parse(
      fs.readFileSync(path.join(cliRoot, "package.json"), "utf-8"),
    ) as { dependencies?: Record<string, string> };
    expect(pkg.dependencies?.["@tnt/engine"]).toBe(
      "file:../../packages/engine",
    );
  });
});
