import crypto from "crypto";
import fs from "fs";
import path from "path";

import { writeFileAtomically } from "../util/atomicWrite";

/**
 * Project trust gate, moved from extensions/cli/src/config/trust.ts and
 * parameterized on the global dir so core (and the VS Code host) share the
 * CLI's exact behavior: the six project config files are sha256-hashed as a
 * set, the grant is keyed by the project's realpath, and changing any of
 * the files revokes it.
 */
const PROJECT_FILES = [
  path.join(".claude", "settings.json"),
  path.join(".claude", "settings.local.json"),
  path.join(".tnt", "settings.json"),
  path.join(".tnt", "settings.local.json"),
  path.join(".tnt", "mcp.json"),
  ".mcp.json",
];

export function trustedProjectsPath(globalDir: string): string {
  return path.join(globalDir, "trusted-projects.json");
}

/** Legacy multi-profile dirs: project profiles carry models/rules/prompts. */
const PROJECT_PROFILE_DIRS = ["assistants", "agents", "configs"] as const;

export function projectProfileFiles(cwd: string): string[] {
  const files: string[] = [];
  for (const dir of PROJECT_PROFILE_DIRS) {
    const profileDir = path.join(cwd, ".tnt", dir);
    try {
      for (const entry of fs.readdirSync(profileDir)) {
        if (/\.ya?ml$/i.test(entry)) files.push(path.join(profileDir, entry));
      }
    } catch {
      // Directory absent: no profiles there.
    }
  }
  return files.sort();
}

export function projectConfigFiles(cwd: string): string[] {
  // Profile files are part of the trust grant (audit #15): migration used
  // to promote a cloned repo's .tnt/agents/*.yaml models/rules into the
  // user layer without any trust check, and a grant recorded before a
  // profile appeared must not silently cover it. Including them in the
  // hash means adding/changing a profile revokes trust like any other
  // project config change.
  return [
    ...PROJECT_FILES.map((relative) => path.join(cwd, relative)).filter(
      (file) => fs.existsSync(file),
    ),
    ...projectProfileFiles(cwd),
  ];
}

/** Hash of every project config file that exists; null when there are none. */
export function projectConfigHash(cwd: string): string | null {
  const files = projectConfigFiles(cwd).sort();
  if (files.length === 0) return null;

  const hash = crypto.createHash("sha256");
  for (const file of files) {
    hash.update(path.relative(cwd, file));
    hash.update("\0");
    hash.update(fs.readFileSync(file, "utf-8"));
    hash.update("\0");
  }
  return hash.digest("hex");
}

function projectKey(cwd: string): string {
  try {
    return fs.realpathSync(cwd);
  } catch {
    return path.resolve(cwd);
  }
}

function readTrusted(globalDir: string): Record<string, string> {
  const file = trustedProjectsPath(globalDir);
  try {
    if (!fs.existsSync(file)) return {};
    const parsed: unknown = JSON.parse(fs.readFileSync(file, "utf-8"));
    if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) {
      return {};
    }
    const entries = Object.entries(parsed as Record<string, unknown>).filter(
      (entry): entry is [string, string] => typeof entry[1] === "string",
    );
    return Object.fromEntries(entries);
  } catch {
    return {};
  }
}

/** True when there is nothing to trust, or the current contents were trusted. */
export function isProjectTrusted(cwd: string, globalDir: string): boolean {
  const hash = projectConfigHash(cwd);
  if (!hash) return true;
  return readTrusted(globalDir)[projectKey(cwd)] === hash;
}

/**
 * True only when a trust grant was explicitly recorded for the current
 * project contents. Unlike isProjectTrusted this is false when there is
 * nothing to trust — callers that would *promote* project content into
 * the user layer (migration) must require an explicit grant.
 */
export function isProjectExplicitlyTrusted(
  cwd: string,
  globalDir: string,
): boolean {
  const hash = projectConfigHash(cwd);
  if (!hash) return false;
  return readTrusted(globalDir)[projectKey(cwd)] === hash;
}

/** Records trust for the current project contents. */
export function trustProject(cwd: string, globalDir: string): void {
  const hash = projectConfigHash(cwd);
  if (!hash) return;

  const file = trustedProjectsPath(globalDir);
  fs.mkdirSync(path.dirname(file), { recursive: true });
  const trusted = { ...readTrusted(globalDir), [projectKey(cwd)]: hash };
  writeFileAtomically(file, `${JSON.stringify(trusted, null, 2)}\n`);
}
