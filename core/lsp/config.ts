import fs from "node:fs";
import path from "node:path";

import { findExecutable } from "../util/executable.js";

/**
 * One language server as a plugin declares it. The shape follows the Claude
 * Code plugin format (`extensionToLanguage`, `settings`, ...) plus the fields
 * TNT uses to pick the right servers for a project.
 */
export interface LspServerDeclaration {
  command: string;
  args: string[];
  env?: Record<string, string>;
  initializationOptions?: unknown;
  settings?: unknown;
  extensionToLanguage?: Record<string, string>;
  rootMarkers: string[];
  isLinter: boolean;
  installHint?: string;
}

function stringRecord(value: unknown): Record<string, string> | undefined {
  if (!value || typeof value !== "object" || Array.isArray(value)) {
    return undefined;
  }
  const entries = Object.entries(value as Record<string, unknown>).filter(
    (entry): entry is [string, string] => typeof entry[1] === "string",
  );
  return entries.length > 0 ? Object.fromEntries(entries) : undefined;
}

function stringList(value: unknown): string[] | undefined {
  if (!Array.isArray(value)) return undefined;
  const items = value.filter(
    (entry): entry is string => typeof entry === "string" && entry.length > 0,
  );
  return items.length > 0 ? items : undefined;
}

/**
 * Validate one declared server before any process is spawned. A malformed
 * entry returns null so the caller can skip it without guessing.
 */
export function parseLspServerDeclaration(
  raw: unknown,
): LspServerDeclaration | null {
  if (!raw || typeof raw !== "object") return null;
  const config = raw as Record<string, unknown>;
  if (typeof config.command !== "string" || !config.command.trim()) return null;
  const args =
    Array.isArray(config.args) &&
    config.args.every((arg) => typeof arg === "string")
      ? (config.args as string[])
      : [];
  return {
    command: config.command,
    args,
    env: stringRecord(config.env),
    initializationOptions: config.initializationOptions,
    settings: config.settings,
    extensionToLanguage: stringRecord(config.extensionToLanguage),
    rootMarkers: stringList(config.rootMarkers) ?? [],
    isLinter: config.isLinter === true,
    installHint:
      typeof config.installHint === "string" ? config.installHint : undefined,
  };
}

function globToRegExp(pattern: string): RegExp {
  const escaped = pattern.replace(/[.+^${}()|[\]\\]/g, "\\$&");
  return new RegExp(`^${escaped.replace(/\*/g, ".*").replace(/\?/g, ".")}$`);
}

/**
 * Whether a directory holds any of the marker files (one-level globs such as
 * `*.cabal` are supported). Root markers live at the project root, so a
 * single directory listing is enough.
 */
export function hasRootMarkers(
  directory: string,
  markers: readonly string[],
): boolean {
  if (markers.length === 0) return false;
  let entries: string[] | null = null;
  for (const marker of markers) {
    if (marker.includes("*") || marker.includes("?")) {
      if (entries === null) {
        try {
          entries = fs.readdirSync(directory);
        } catch {
          entries = [];
        }
      }
      const pattern = globToRegExp(marker);
      if (entries.some((entry) => pattern.test(entry))) return true;
      continue;
    }
    if (fs.existsSync(path.join(directory, marker))) return true;
  }
  return false;
}

const PYTHON_MARKERS = [
  "pyproject.toml",
  "ty.toml",
  "requirements.txt",
  "setup.py",
  "setup.cfg",
  "Pipfile",
  "pyrightconfig.json",
  "ruff.toml",
  ".ruff.toml",
];

const LOCAL_BIN_PATHS: Array<{ markers: string[]; binDir: string }> = [
  {
    markers: [
      "package.json",
      "package-lock.json",
      "yarn.lock",
      "pnpm-lock.yaml",
    ],
    binDir: "node_modules/.bin",
  },
  { markers: PYTHON_MARKERS, binDir: ".venv/bin" },
  { markers: PYTHON_MARKERS, binDir: ".venv/Scripts" },
  { markers: PYTHON_MARKERS, binDir: "venv/bin" },
  { markers: PYTHON_MARKERS, binDir: "venv/Scripts" },
  { markers: PYTHON_MARKERS, binDir: ".env/bin" },
  { markers: PYTHON_MARKERS, binDir: ".env/Scripts" },
  { markers: ["Gemfile", "Gemfile.lock"], binDir: "vendor/bundle/bin" },
  { markers: ["Gemfile", "Gemfile.lock"], binDir: "bin" },
  { markers: ["go.mod", "go.sum", "go.work"], binDir: "bin" },
];

/** Project-local bin directories that may carry the server before PATH does. */
export function localBinDirectories(cwd: string): string[] {
  const dirs: string[] = [];
  for (const entry of LOCAL_BIN_PATHS) {
    if (!hasRootMarkers(cwd, entry.markers)) continue;
    const dir = path.join(cwd, entry.binDir);
    if (fs.existsSync(dir)) dirs.push(dir);
  }
  return dirs;
}

/**
 * Resolve a server command against project-local bins first and PATH second.
 */
export function resolveLspCommand(
  command: string,
  cwd: string,
  pathEnv: string = process.env.PATH ?? "",
  platform: NodeJS.Platform = process.platform,
): string | null {
  if (command.includes("/") || command.includes("\\")) {
    const resolved = path.isAbsolute(command)
      ? command
      : path.resolve(cwd, command);
    return findExecutable(resolved, pathEnv, platform);
  }
  const local = localBinDirectories(cwd);
  const searchPath = [...local, pathEnv].join(path.delimiter);
  return findExecutable(command, searchPath, platform);
}
