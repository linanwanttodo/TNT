import * as fs from "fs";
import * as path from "path";

import type { ConsolidationPlan, PlannedAction } from "./consolidate.js";
import type { MemoryLocation } from "./locations.js";
import { parseMemory, type MemoryHeader } from "./memoryTypes.js";
import { formatMemoryFile, memoryFilePath } from "./write.js";

/**
 * The file side of memory consolidation: write a plan, keep a journal of what
 * each run did, and undo the last one.
 *
 * Every write is additive or a supersede, so a bad run is recoverable two
 * ways: the journal holds enough to undo it as one action, and a superseded
 * memory is never deleted by the write - the retention plan archives it. The
 * journal is a single JSON file beside the global memory store, bounded to the
 * last runs; it is local state, never committed.
 */
export interface ConsolidationWriteRecord {
  readonly slug: string;
  readonly action: PlannedAction;
  readonly supersedes?: string;
  /** Previous content of a file this run updated, for undo. */
  readonly previous?: string;
}

export interface ConsolidationRun {
  readonly id: string;
  readonly at: string;
  readonly trigger: "background" | "manual";
  readonly source: "rules" | "model";
  readonly sessionId?: string;
  readonly dir: string;
  readonly writes: readonly ConsolidationWriteRecord[];
  readonly skipped: number;
  readonly undone?: boolean;
}

export interface ConsolidationState {
  readonly runs: readonly ConsolidationRun[];
  readonly modelCalls: { readonly day: string; readonly count: number } | null;
}

const MAX_RUNS = 50;

export function consolidationStateFile(home: string): string {
  return path.join(home, "memory-consolidation.json");
}

const EMPTY_STATE: ConsolidationState = { runs: [], modelCalls: null };

export function readConsolidationState(file: string): ConsolidationState {
  try {
    const parsed = JSON.parse(
      fs.readFileSync(file, "utf-8"),
    ) as Partial<ConsolidationState>;
    return {
      runs: Array.isArray(parsed.runs) ? parsed.runs : [],
      modelCalls:
        parsed.modelCalls && typeof parsed.modelCalls.day === "string"
          ? parsed.modelCalls
          : null,
    };
  } catch {
    return EMPTY_STATE;
  }
}

function writeConsolidationState(
  file: string,
  state: ConsolidationState,
): void {
  try {
    fs.mkdirSync(path.dirname(file), { recursive: true });
    fs.writeFileSync(file, `${JSON.stringify(state, null, 2)}\n`);
  } catch {
    // A journal that cannot be written must not lose the memory write itself.
  }
}

export interface ApplyOptions {
  readonly stateFile: string;
  readonly now?: Date;
  readonly sessionId?: string;
  readonly trigger: "background" | "manual";
  readonly source: "rules" | "model";
}

/**
 * Write the plan into one memory directory and journal the run. Returns the
 * run record, or undefined when the plan wrote nothing.
 */
export function applyConsolidationPlan(
  plan: ConsolidationPlan,
  location: MemoryLocation,
  options: ApplyOptions,
): ConsolidationRun | undefined {
  if (plan.writes.length === 0) return undefined;
  const now = options.now ?? new Date();
  const source = options.sessionId ? `session:${options.sessionId}` : undefined;
  const writes: ConsolidationWriteRecord[] = [];

  try {
    fs.mkdirSync(location.dir, { recursive: true });
  } catch {
    return undefined;
  }

  for (const write of plan.writes) {
    const filePath = memoryFilePath(location, write.slug);
    let previous: string | undefined;
    let created: string | undefined;
    if (write.action === "update" && fs.existsSync(filePath)) {
      try {
        previous = fs.readFileSync(filePath, "utf-8");
        created = parseMemory(previous, {
          filePath,
          scope: location.scope,
          mtimeMs: 0,
          bytes: previous.length,
        }).created;
      } catch {
        previous = undefined;
      }
    }
    const formatted = formatMemoryFile({
      description: write.candidate.description,
      body: write.candidate.body,
      type: write.candidate.type,
      tags: write.candidate.tags,
      ...(write.supersedes ? { supersedes: [write.supersedes] } : {}),
      ...(source ? { source } : {}),
      ...(created ? { created } : {}),
      now,
    });
    if (formatted.content === undefined) continue;
    try {
      fs.writeFileSync(filePath, formatted.content);
    } catch {
      continue;
    }
    writes.push({
      slug: write.slug,
      action: write.action,
      ...(write.supersedes ? { supersedes: write.supersedes } : {}),
      ...(previous !== undefined ? { previous } : {}),
    });
  }

  if (writes.length === 0) return undefined;

  const run: ConsolidationRun = {
    id: `run-${now.getTime()}-${writes.length}`,
    at: now.toISOString(),
    trigger: options.trigger,
    source: options.source,
    ...(options.sessionId ? { sessionId: options.sessionId } : {}),
    dir: location.dir,
    writes,
    skipped: plan.skipped.length,
  };
  const state = readConsolidationState(options.stateFile);
  writeConsolidationState(options.stateFile, {
    ...state,
    runs: [...state.runs, run].slice(-MAX_RUNS),
  });
  return run;
}

function archiveFile(filePath: string): string | undefined {
  const targetDir = path.join(path.dirname(filePath), "archive");
  const name = path.basename(filePath);
  const stem = name.replace(/\.md$/i, "");
  try {
    fs.mkdirSync(targetDir, { recursive: true });
    let target = path.join(targetDir, name);
    for (let suffix = 2; fs.existsSync(target); suffix++) {
      target = path.join(targetDir, `${stem}-${suffix}.md`);
    }
    fs.renameSync(filePath, target);
    return target;
  } catch {
    return undefined;
  }
}

/**
 * Undo the most recent consolidation run that has not been undone. A memory
 * the run created is moved to the archive; a file it updated is restored from
 * the copy the journal kept. A superseded memory comes back by itself: the
 * memory that superseded it is gone.
 */
export function undoLastConsolidation(
  stateFile: string,
): ConsolidationRun | undefined {
  const state = readConsolidationState(stateFile);
  let index = -1;
  for (let cursor = state.runs.length - 1; cursor >= 0; cursor--) {
    if (!state.runs[cursor].undone && state.runs[cursor].writes.length > 0) {
      index = cursor;
      break;
    }
  }
  if (index < 0) return undefined;
  const run = state.runs[index];

  for (const write of run.writes) {
    const filePath = path.join(run.dir, `${write.slug}.md`);
    if (write.action === "update" && write.previous !== undefined) {
      try {
        fs.writeFileSync(filePath, write.previous);
      } catch {
        // Leave the file as it is; the run stays marked undone for the rest.
      }
    } else if (fs.existsSync(filePath)) {
      archiveFile(filePath);
    }
  }

  const undone: ConsolidationRun = { ...run, undone: true };
  const runs = [...state.runs];
  runs[index] = undone;
  writeConsolidationState(stateFile, { ...state, runs });
  return undone;
}

export function modelCallsOn(stateFile: string, day: string): number {
  const calls = readConsolidationState(stateFile).modelCalls;
  return calls && calls.day === day ? calls.count : 0;
}

export function recordModelCall(stateFile: string, day: string): void {
  const state = readConsolidationState(stateFile);
  const count =
    state.modelCalls && state.modelCalls.day === day
      ? state.modelCalls.count + 1
      : 1;
  writeConsolidationState(stateFile, {
    ...state,
    modelCalls: { day, count },
  });
}

/**
 * Set or clear the `expires` line of a memory file. Disabling a memory is an
 * expiry of today: the retention plan already understands that, the file stays
 * readable, and clearing the line enables it again as it was.
 */
export function setMemoryExpires(
  content: string,
  expires: string | undefined,
): string {
  if (!content.startsWith("---\n")) {
    if (expires === undefined) return content;
    return `---\nexpires: ${expires}\n---\n${content}`;
  }
  const close = content.indexOf("\n---", 4);
  if (close < 0) return content;
  const head = content.slice(4, close);
  const tail = content.slice(close);
  const lines = head.split("\n").filter((line) => !/^expires\s*:/.test(line));
  if (expires !== undefined) lines.push(`expires: ${expires}`);
  return `---\n${lines.join("\n")}${tail}`;
}

export function setMemoryDisabled(
  header: MemoryHeader,
  disabled: boolean,
  today: string,
): string | undefined {
  try {
    const content = fs.readFileSync(header.filePath, "utf-8");
    fs.writeFileSync(
      header.filePath,
      setMemoryExpires(content, disabled ? today : undefined),
    );
    return header.filePath;
  } catch {
    return undefined;
  }
}
