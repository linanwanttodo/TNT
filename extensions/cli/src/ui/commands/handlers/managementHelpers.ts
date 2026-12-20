import path from "path";

/**
 * Shared dependencies for the management commands (`/context`, `/permissions`,
 * `/config`, `/memory`, `/hooks`, `/agents`). `cwd`/`homeDir` are injectable so
 * tests run against fixture trees instead of the operator's home.
 */
export interface ManagementDeps {
  cwd?: string;
  homeDir?: string;
}

export function cwdOf(deps: ManagementDeps): string {
  return deps.cwd ?? process.cwd();
}

/** Layer label for a settings file, by where it sits in the precedence list. */
export function layerLabel(file: string, cwd: string): string {
  if (file.includes(`${path.sep}.claude${path.sep}`)) {
    return file.startsWith(cwd)
      ? "project (.claude, read-only)"
      : "user (.claude, read-only)";
  }
  if (file.startsWith(cwd)) {
    return file.includes("settings.local.json") ? "project-local" : "project";
  }
  return "user";
}
