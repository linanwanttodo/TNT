import fs from "fs";
import path from "path";

import { writeFileAtomically } from "core/util/atomicWrite.js";

import { globalDir } from "../../config/globalDir.js";
import type { RealmId } from "../../realm/realmTree.js";
import { logger } from "../../utils/logger.js";

import type { SubagentRunStatus } from "./spawner.js";

/**
 * The durable half of a delegated run.
 *
 * The live run holds AbortControllers, a model client and a parent context -
 * none of which survive the process that opened them. What a resumed session or
 * a task view needs is the record: who ran, for which parent, in what state, and
 * how it ended. Every change updates this file; a process that opens it again
 * settles any run that was still pending, running or waiting for input as
 * failed, because no executor is left to finish it.
 */
export interface SubagentRunLedgerEntry {
  runId: string;
  sessionId: string;
  parentSessionId: string;
  realmId: RealmId;
  agentType: string;
  createdAt: number;
  updatedAt: number;
  status: SubagentRunStatus;
  pendingMessages: string[];
  teamRunId?: string;
  result?: { success: boolean; response: string; error?: string };
}

let entries: SubagentRunLedgerEntry[] | null = null;

export function subagentLedgerPath(): string {
  return path.join(globalDir(), "subagent-runs.json");
}

function persist(): void {
  if (!entries) return;
  try {
    const file = subagentLedgerPath();
    fs.mkdirSync(path.dirname(file), { recursive: true });
    writeFileAtomically(file, JSON.stringify(entries, undefined, 2));
  } catch (error) {
    // The live run continues; losing the record costs a resume, not the work.
    logger.warn("Could not write the subagent run ledger", { error });
  }
}

function load(): SubagentRunLedgerEntry[] {
  if (entries) return entries;
  const file = subagentLedgerPath();
  let parsed: unknown = [];
  try {
    if (fs.existsSync(file))
      parsed = JSON.parse(fs.readFileSync(file, "utf-8"));
  } catch {
    parsed = [];
  }
  entries = Array.isArray(parsed)
    ? parsed.filter(
        (entry): entry is SubagentRunLedgerEntry =>
          typeof entry === "object" &&
          entry !== null &&
          typeof (entry as SubagentRunLedgerEntry).runId === "string",
      )
    : [];

  let changed = false;
  for (const entry of entries) {
    if (
      entry.status === "pending" ||
      entry.status === "running" ||
      entry.status === "waiting_input"
    ) {
      entry.status = "failed";
      entry.updatedAt = Date.now();
      entry.result = {
        success: false,
        response: "",
        error: "The process exited before this delegated run settled.",
      };
      changed = true;
    }
  }
  if (changed) persist();
  return entries;
}

export function upsertSubagentLedgerEntry(entry: SubagentRunLedgerEntry): void {
  const all = load();
  const index = all.findIndex((candidate) => candidate.runId === entry.runId);
  if (index === -1) all.push(entry);
  else all[index] = entry;
  persist();
}

export function updateSubagentLedgerEntry(
  runId: string,
  updates: Partial<SubagentRunLedgerEntry>,
): void {
  const all = load();
  const entry = all.find((candidate) => candidate.runId === runId);
  if (!entry) return;
  Object.assign(entry, updates, { updatedAt: Date.now() });
  persist();
}

export function listSubagentLedger(
  parentSessionId?: string,
): SubagentRunLedgerEntry[] {
  return load()
    .filter(
      (entry) =>
        parentSessionId === undefined ||
        entry.parentSessionId === parentSessionId,
    )
    .sort((a, b) => b.updatedAt - a.updatedAt);
}

/** Cap the ledger so a long-lived state directory cannot grow without bound. */
export function pruneSubagentLedger(keep = 500): void {
  const all = load();
  if (all.length <= keep) return;
  all.sort((a, b) => b.updatedAt - a.updatedAt);
  entries = all.slice(0, keep);
  persist();
}

export function resetSubagentLedgerForTests(): void {
  entries = null;
}
