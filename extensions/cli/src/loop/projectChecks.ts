import fs from "node:fs";
import path from "node:path";

import { ProjectCheck, projectChecksFromPackageJson } from "./verification.js";

function readTextIfFile(filePath: string): string | undefined {
  try {
    if (!fs.statSync(filePath).isFile()) return undefined;
    return fs.readFileSync(filePath, "utf8");
  } catch {
    return undefined;
  }
}

function fallbackChecks(root: string): ProjectCheck[] {
  if (readTextIfFile(path.join(root, "Cargo.toml")) !== undefined) {
    return [
      {
        id: "cargo:test",
        kind: "test",
        command: "cargo test",
        required: true,
      },
    ];
  }
  for (const name of ["justfile", "Justfile", ".justfile"]) {
    const contents = readTextIfFile(path.join(root, name));
    if (contents !== undefined && /^test[^:\n]*:/m.test(contents)) {
      return [
        { id: "just:test", kind: "test", command: "just test", required: true },
      ];
    }
  }
  for (const name of ["Makefile", "makefile", "GNUmakefile"]) {
    const contents = readTextIfFile(path.join(root, name));
    if (contents !== undefined && /^test[ \t]*:/m.test(contents)) {
      return [
        { id: "make:test", kind: "test", command: "make test", required: true },
      ];
    }
  }
  return [];
}

/**
 * Read the check list a project declares: package.json scripts first, then
 * Cargo, justfile and Makefile test targets. Missing, broken or empty
 * manifests mean the project declares no checks, not a failed turn.
 */
export function loadProjectChecks(root: string): ProjectCheck[] {
  const packagePath = path.join(root, "package.json");
  if (readTextIfFile(packagePath) !== undefined) {
    try {
      const checks = projectChecksFromPackageJson(
        JSON.parse(fs.readFileSync(packagePath, "utf8")),
      );
      if (checks.length > 0) return checks;
    } catch {
      return [];
    }
  }
  return fallbackChecks(root);
}
