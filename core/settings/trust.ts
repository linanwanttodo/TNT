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
// The local layers are deliberately absent: the GUI writes them as the user
// changes a setting, and hashing them made every such write revoke the
// project's trust (and with it the project layer the write depended on).
const PROJECT_FILES = [
  path.join(".claude", "settings.json"),
  path.join(".tnt", "settings.json"),
  path.join(".tnt", "mcp.json"),
  ".mcp.json",
];

export function trustedProjectsPath(globalDir: string): string {
  return path.join(globalDir, "trusted-projects.json");
}

/** Legacy multi-profile dirs: project profiles carry models/rules/prompts. */
const PROJECT_PROFILE_DIRS = ["assistants", "agents", "configs"] as const;

/** True only for a real regular file: never a symlink, directory or FIFO. */
export function isRegularFile(file: string): boolean {
  try {
    return fs.lstatSync(file).isFile();
  } catch {
    return false;
  }
}

export function projectProfileFiles(cwd: string): string[] {
  const files: string[] = [];
  for (const dir of PROJECT_PROFILE_DIRS) {
    const profileDir = path.join(cwd, ".tnt", dir);
    try {
      // A symlinked profile directory points outside the checkout; its
      // entries are not project profiles and must not be followed.
      const dirStat = fs.lstatSync(profileDir);
      if (!dirStat.isDirectory()) continue;
      for (const entry of fs.readdirSync(profileDir)) {
        if (!/\.ya?ml$/i.test(entry)) continue;
        const file = path.join(profileDir, entry);
        // Dangling symlinks, directories named *.yaml and other
        // non-regular entries are skipped, never read (external audit
        // I6): a cloned repo must not crash trust computation or
        // extension activation with a crafted .tnt/agents entry.
        if (isRegularFile(file)) files.push(file);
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
      // Regular files only: a directory or dangling symlink named
      // settings.json is not config and must not crash the hash.
      (file) => isRegularFile(file),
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
    try {
      hash.update(fs.readFileSync(file, "utf-8"));
    } catch (error) {
      // Unreadable (permissions, raced deletion): hash a marker instead
      // of throwing through activation. The marker can never equal a
      // grant recorded over readable contents, so trust fails closed.
      const code =
        error && typeof error === "object" && "code" in error
          ? String((error as { code?: unknown }).code)
          : "unreadable";
      hash.update(`\0unreadable:${code}\0`);
    }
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
