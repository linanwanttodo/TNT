import fs from "fs";
import path from "path";
import { fileURLToPath } from "url";

import { describe, expect, it } from "vitest";

const srcRoot = path.dirname(fileURLToPath(import.meta.url));
const packageRoot = path.resolve(srcRoot, "..");

function productionSources(dir: string = srcRoot): string[] {
  const found: string[] = [];
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    const full = path.join(dir, entry.name);
    if (entry.isDirectory()) {
      if (entry.name === "__mocks__") continue;
      found.push(...productionSources(full));
    } else if (
      /\.tsx?$/.test(entry.name) &&
      !/\.(test|spec)\.tsx?$/.test(entry.name)
    ) {
      found.push(full);
    }
  }
  return found;
}

const IMPORT = /(?:from|import)\s*\(?\s*["']([^"']+)["']/g;

function relativeImports(file: string): string[] {
  const source = fs.readFileSync(file, "utf-8");
  return [...source.matchAll(IMPORT)]
    .map((match) => match[1])
    .filter((specifier) => specifier.startsWith("."));
}

describe("the engine has no dependency on the host", () => {
  const files = productionSources();

  it("scans a real engine tree", () => {
    expect(files.length).toBeGreaterThan(200);
  });

  it("resolves every relative import inside the engine", () => {
    const escapes: string[] = [];
    for (const file of files) {
      for (const specifier of relativeImports(file)) {
        const target = path.resolve(path.dirname(file), specifier);
        if (!target.startsWith(srcRoot + path.sep) && target !== srcRoot) {
          escapes.push(`${path.relative(packageRoot, file)} -> ${specifier}`);
        }
      }
    }
    expect(escapes).toEqual([]);
  });

  it("imports no CLI host module", () => {
    const hostImports: string[] = [];
    for (const file of files) {
      const source = fs.readFileSync(file, "utf-8");
      for (const match of source.matchAll(
        /["'](?:@tnt\/cli|(?:\.\.\/)+(?:extensions\/)?cli\/)/g,
      )) {
        hostImports.push(`${path.relative(packageRoot, file)}: ${match[0]}`);
      }
    }
    expect(hostImports).toEqual([]);
  });

  it("reads services through the runtime scope instead of the singleton", () => {
    const offenders: string[] = [];
    for (const file of files) {
      const relative = path.relative(srcRoot, file).split(path.sep).join("/");
      if (
        relative === "engine/runtime.ts" ||
        relative === "engine/serviceScope.ts" ||
        relative.startsWith("services/")
      ) {
        continue;
      }
      const source = fs.readFileSync(file, "utf-8");
      if (
        /import\s*\{[^}]*\bservices\b[^}]*\}\s*from\s*["'][^"']*services\/index\.js["']/.test(
          source,
        )
      ) {
        offenders.push(relative);
      }
    }
    expect(offenders).toEqual([]);
  });
});
