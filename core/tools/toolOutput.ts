import * as fs from "fs";
import * as path from "path";

import { storageToolOutputDir } from "../storage/layout.js";
import { globalDir } from "../util/globalDir.js";

import { parseEnvNumber } from "../util/truncateOutput.js";
import { currentSessionToolResultCache } from "./toolResultCache.js";

/**
 * The shape every tool failure takes on its way back to the model.
 *
 * A bare "not found" leaves the model guessing which of its assumptions was
 * wrong, and it retries the same call. Naming what failed, why, and the next
 * step that could succeed makes the failure self-correcting. Success output
 * keeps each tool's own format; only errors take this shape.
 */
export function formatToolError(options: {
  what: string;
  why?: string;
  nextStep?: string;
}): string {
  const lines = [`Error: ${options.what}`];
  if (options.why) {
    lines.push(`Why: ${options.why}`);
  }
  if (options.nextStep) {
    lines.push(`Next step: ${options.nextStep}`);
  }
  return lines.join("\n");
}

/**
 * How much of one tool result the session carries inline. This mirrors the
 * stream layer's cap (`stream/toolResultStorage.ts`, same env var): past it
 * that layer replaces the result with a 2,000-character head preview plus a
 * spill path, which would cut off the tail a command's answer lives in and
 * the continuation note a section read ends with. Tools therefore keep their
 * inline answer inside this budget themselves and spill the rest, so what
 * the model is shown is the part the tool chose, not an arbitrary head.
 */
const DEFAULT_INLINE_MAX_CHARS = 25_000;

export function inlineToolResultMaxChars(): number {
  return parseEnvNumber(
    process.env.TNT_MAX_TOOL_RESULT_CHARS,
    DEFAULT_INLINE_MAX_CHARS,
  );
}

/** Keep the newest spills only; nothing else prunes this directory. */
const MAX_SPILLED_FILES = 50;

/**
 * A spill the model was just told about must survive long enough to be
 * read back. Pruning purely by count could delete a file referenced
 * minutes ago when a burst of later spills pushed it past the cap, so
 * nothing younger than this is pruned (the cap is soft during bursts).
 */
const SPILL_PRUNE_MIN_AGE_MS = 60 * 60 * 1000;

/**
 * The only files pruning may delete: ones this module wrote, named
 * `<tool>-<ISO stamp>-<suffix>.txt` by spillToolOutput below. The
 * directory is a plain folder under the global dir — anything else in
 * it (a file the user or another tool dropped there, a subdirectory, a
 * symlink) is not ours to remove, however old it is, and must not count
 * toward the cap either.
 */
const SPILL_FILE_RE =
  /^.+-\d{4}-\d{2}-\d{2}T\d{2}-\d{2}-\d{2}-\d{3}Z-[0-9a-z]{6}\.txt$/;

function pruneOldest(dir: string, protectPath: string): void {
  const now = Date.now();
  const files = fs
    .readdirSync(dir)
    .filter((file) => SPILL_FILE_RE.test(file))
    .flatMap((file) => {
      const full = path.join(dir, file);
      try {
        const stat = fs.lstatSync(full);
        return stat.isFile() ? [{ file, full, mtimeMs: stat.mtimeMs }] : [];
      } catch {
        return []; // Vanished between readdir and stat; nothing to prune.
      }
    })
    .sort((a, b) => b.mtimeMs - a.mtimeMs);
  for (const { full, mtimeMs } of files.slice(MAX_SPILLED_FILES)) {
    if (full === protectPath || now - mtimeMs < SPILL_PRUNE_MIN_AGE_MS) {
      continue;
    }
    try {
      fs.rmSync(full, { force: true });
    } catch {}
  }
}

/**
 * Write a tool's full output under `~/.tnt/cache/tool-output/` (the global dir, so
 * `TNT_GLOBAL_DIR` relocates it with the rest of the CLI's state) and return
 * the path, or undefined when the write failed. Truncation without a spill
 * destroys information the model then re-runs the tool to recover; with one,
 * the session carries a summary and the path, and the rest stays reachable
 * through Read/Search on that file.
 */
export function spillToolOutput(
  toolName: string,
  content: string,
): string | undefined {
  try {
    const dir = storageToolOutputDir(globalDir());
    // Tool output can contain anything a command printed, including
    // secrets from the environment: keep the directory and files
    // owner-only instead of the default umask modes.
    fs.mkdirSync(dir, { recursive: true, mode: 0o700 });
    try {
      fs.chmodSync(dir, 0o700);
    } catch {
      // Filesystems without POSIX modes; the file mode below still applies
      // where supported.
    }
    const safeTool = toolName.replace(/[^A-Za-z0-9._-]/g, "_") || "tool";
    const stamp = new Date().toISOString().replace(/[:.]/g, "-");
    // Padded: SPILL_FILE_RE (what pruning may delete) expects 6 chars.
    const suffix = Math.random().toString(36).slice(2, 8).padEnd(6, "0");
    const candidate = path.join(dir, `${safeTool}-${stamp}-${suffix}.txt`);
    fs.writeFileSync(candidate, content, { encoding: "utf-8", mode: 0o600 });
    pruneOldest(dir, candidate);
    // Inside a session the spill also joins the session's tool-result cache
    // index, so it carries an id, participates in idle/cap eviction, and a
    // later read of an evicted path can explain how to recover the output.
    try {
      currentSessionToolResultCache()?.store({
        toolName,
        content,
        filePath: candidate,
      });
    } catch {
      // The spill file itself exists; indexing is best effort.
    }
    return candidate;
  } catch {
    return undefined;
  }
}

/**
 * The sentence a truncated answer ends with: how much was left out and where
 * the whole thing is. Without the path the model cannot tell a cut answer
 * from a complete one, and without the count it cannot judge whether the
 * missing part matters.
 */
export function spillNote(options: {
  toolName: string;
  fullContent: string;
  omittedDescription: string;
}): string {
  const spillPath = spillToolOutput(options.toolName, options.fullContent);
  const total = options.fullContent.length.toLocaleString();
  return spillPath
    ? `[Output truncated: ${options.omittedDescription}. Full output (${total} characters) saved to ${spillPath} - Read or Search that file for the part you need.]`
    : `[Output truncated: ${options.omittedDescription}. The full output (${total} characters) could not be saved to a file, so re-run with a narrower request if you need the rest.]`;
}

/**
 * Directories no search or listing should descend by default. ripgrep
 * honours .gitignore, but a tree without one (or with node_modules not
 * listed) would otherwise return dependency matches that bury the project's
 * own, and .git internals are never source. A caller who names node_modules
 * in the path or the pattern is asking for it explicitly, so the default
 * exclusion steps aside then.
 */
export function defaultSearchExcludes(
  searchPath: string,
  filePattern?: string,
): string[] {
  const segments = searchPath.split(/[\\/]+/).filter(Boolean);
  const excludes: string[] = [];
  if (
    !segments.includes("node_modules") &&
    !(filePattern ?? "").includes("node_modules")
  ) {
    excludes.push("**/node_modules/**");
  }
  if (!segments.includes(".git")) {
    excludes.push("**/.git/**");
  }
  return excludes;
}

/**
 * ripgrep searches files in parallel, so its output order varies run to
 * run; grep's walk order varies by filesystem. Sorting by path, then line
 * number, makes the same search return the same text every time - which
 * the prompt cache and the model's own comparisons both rely on.
 */
export function sortSearchLines(lines: string[]): string[] {
  const key = (line: string): [string, number, string] => {
    const match = line.match(/^(.*?):(\d+):/);
    return match ? [match[1], Number(match[2]), line] : [line, 0, line];
  };
  return [...lines].sort((a, b) => {
    const [pathA, lineA, wholeA] = key(a);
    const [pathB, lineB, wholeB] = key(b);
    if (pathA !== pathB) return pathA < pathB ? -1 : 1;
    if (lineA !== lineB) return lineA - lineB;
    return wholeA < wholeB ? -1 : wholeA > wholeB ? 1 : 0;
  });
}
