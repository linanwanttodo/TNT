import * as crypto from "crypto";
import * as fs from "fs";
import * as os from "os";
import * as path from "path";

import { loadInstructionFile } from "./instructionIncludes.js";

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
