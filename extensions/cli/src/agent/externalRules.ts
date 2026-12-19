import { execFile } from "child_process";
import * as crypto from "crypto";
import * as fs from "fs";
import * as os from "os";
import * as path from "path";
import { promisify } from "util";

import { loadInstructionFile } from "./instructionIncludes.js";

// Resolved lazily: some test suites mock child_process without execFile,
// and importing this module must not fail there.

/**
 * User-level instruction files written for other agents. Tools that trim
 * shell output install their guidance here: a global AGENTS.md that pulls in
 * a sibling RTK.md with an @include, or a standalone RTK.md beside the
 * agent's own memory file. Reading them is what lets this CLI notice such a
 * tool at all; project files alone never mention it.
 *
 * These live in the user's home directory, so they carry user-level trust,
 * unlike rules checked into a repository.
 */
const GLOBAL_EXTERNAL_FILES = [
  [".codex", "AGENTS.md"],
  [".claude", "CLAUDE.md"],
  [".gemini", "GEMINI.md"],
] as const;

const RTK_FILE_DIRS = [".codex", ".claude", ".gemini"] as const;

/** The whole set rides in the cached prefix, so it is bounded. */
export const GLOBAL_EXTERNAL_MAX_CHARS = 32 * 1024;

export interface ExternalRuleSource {
  readonly id: string;
  readonly text: string;
}

function readIfFile(filePath: string): string | undefined {
  try {
    if (!fs.statSync(filePath).isFile()) return undefined;
  } catch {
    return undefined;
  }
  try {
    const text = loadInstructionFile(filePath);
    return text.trim() ? text : undefined;
  } catch {
    return undefined;
  }
}

/**
 * The user-level external instruction files that exist, in a stable order,
 * deduplicated by content (the same guidance is often installed for several
 * agents) and bounded in total. A standalone RTK.md is loaded only when no
 * loaded file already pulled it in through an @include.
 */
export function loadGlobalExternalRules(
  home: string = os.homedir(),
  maxChars: number = GLOBAL_EXTERNAL_MAX_CHARS,
): ExternalRuleSource[] {
  const sources: ExternalRuleSource[] = [];
  const seenHashes = new Set<string>();
  let used = 0;
  let rtkGuidanceLoaded = false;

  const add = (id: string, label: string, body: string): void => {
    const hash = crypto.createHash("sha256").update(body).digest("hex");
    if (seenHashes.has(hash)) return;
    const text = `Rules from ${label} (user-level, from another agent's config):\n${body}`;
    if (used + text.length > maxChars) return;
    seenHashes.add(hash);
    used += text.length;
    sources.push({ id, text });
    if (body.includes("RTK.md") || /\brtk\s+</.test(body)) {
      rtkGuidanceLoaded = true;
    }
  };

  for (const [dir, file] of GLOBAL_EXTERNAL_FILES) {
    const filePath = path.join(home, dir, file);
    const body = readIfFile(filePath);
    if (body) {
      add(`userRules:external:${dir}/${file}`, `~/${dir}/${file}`, body);
    }
  }

  if (!rtkGuidanceLoaded) {
    for (const dir of RTK_FILE_DIRS) {
      const filePath = path.join(home, dir, "RTK.md");
      const body = readIfFile(filePath);
      if (body) {
        add(`userRules:external:${dir}/RTK.md`, `~/${dir}/RTK.md`, body);
        break;
      }
    }
  }

  return sources;
}

/** Whether any loaded rule text already carries RTK usage guidance. */
export function hasRtkGuidance(texts: readonly string[]): boolean {
  return texts.some(
    (text) => text.includes("RTK.md") || /\brtk\s+</.test(text),
  );
}

function rtkDisabled(env: NodeJS.ProcessEnv): boolean {
  return env.TNT_DISABLE_RTK === "1";
}

/**
 * Locates the rtk binary without spawning a shell: PATH first, then the
 * known install locations, mirroring the core resolver. Returns undefined
 * when rtk is absent or explicitly disabled.
 */
export function findRtkBinary(
  home: string = os.homedir(),
  env: NodeJS.ProcessEnv = process.env,
): string | undefined {
  if (rtkDisabled(env)) return undefined;
  const name = process.platform === "win32" ? "rtk.exe" : "rtk";
  const dirs = [
    ...(env.PATH ?? "").split(path.delimiter).filter(Boolean),
    path.join(home, ".local", "bin"),
    path.join(home, ".cargo", "bin"),
  ];
  for (const dir of dirs) {
    const candidate = path.join(dir, name);
    try {
      fs.accessSync(candidate, fs.constants.X_OK);
      if (fs.statSync(candidate).isFile()) return candidate;
    } catch {
      // Not here; keep looking.
    }
  }
  return undefined;
}

/**
 * Slim usage guidance injected when rtk is installed but no rule file
 * mentioned it, so the model knows the compact-output route exists. The
 * terminal tool also rewrites commands through rtk automatically; this
 * covers the cases the rewrite cannot reach.
 */
export const RTK_GUIDANCE = [
  "RTK is installed on this machine. It filters and compresses shell command output before it reaches the context window.",
  "Terminal commands are rewritten through it automatically when it knows a compact equivalent.",
  "For output-heavy shell work it does not rewrite, prefer `rtk <command>` (for example `rtk git status`, `rtk grep <pattern>`, `rtk read <file>`) over the raw command.",
  "When you need the unfiltered output, run the raw command and say why.",
].join("\n");

let cachedRtkBinary: string | null | undefined;

/**
 * Rewrites a shell command through rtk when it knows a more compact
 * equivalent. Returns null when rtk is missing, disabled, fails, or has no
 * rewrite, in which case the caller runs the command unchanged.
 */
export async function rewriteCommandWithRtk(
  command: string,
): Promise<string | null> {
  if (rtkDisabled(process.env)) return null;
  if (/^\s*rtk(\s|$)/.test(command)) return null;
  if (cachedRtkBinary === undefined) {
    cachedRtkBinary = findRtkBinary() ?? null;
  }
  if (!cachedRtkBinary) return null;
  try {
    const { stdout } = await promisify(execFile)(
      cachedRtkBinary,
      ["rewrite", command],
      { timeout: 5000, windowsHide: true },
    );
    const rewritten = stdout.trim();
    return rewritten.length > 0 && rewritten !== command ? rewritten : null;
  } catch {
    return null;
  }
}

/** Test seam: forget the cached binary lookup. */
export function resetRtkBinaryCacheForTests(): void {
  cachedRtkBinary = undefined;
}
