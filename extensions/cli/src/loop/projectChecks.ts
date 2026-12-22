import fs from "node:fs";
import path from "node:path";

import { ProjectCheck, projectChecksFromPackageJson } from "./verification.js";

/**
 * Read the check list from a project's root package.json. Missing or
 * unreadable manifests mean the project declares no checks, not a failed turn.
 */
export function loadProjectChecks(root: string): ProjectCheck[] {
  try {
    const raw = fs.readFileSync(path.join(root, "package.json"), "utf8");
    return projectChecksFromPackageJson(JSON.parse(raw));
  } catch {
    return [];
  }
}
