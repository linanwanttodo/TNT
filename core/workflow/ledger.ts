import * as fs from "node:fs";
import * as path from "node:path";

import type { WorkflowEvent } from "./types";

/**
 * Append-only JSONL run ledger: one event per line, matching the CLI's
 * JSONL store convention. Writes are synchronous appends so a crash loses
 * at most the in-flight line, which the reader tolerates.
 */
export function createJsonlLedger(filePath: string): {
  append: (e: WorkflowEvent & { runId: string }) => void;
} {
  let directoryReady = false;
  return {
    append(event) {
      if (!directoryReady) {
        try {
          fs.mkdirSync(path.dirname(filePath), { recursive: true });
          directoryReady = true;
        } catch {
          // A failed mkdir surfaces on the append below.
        }
      }
      fs.appendFileSync(filePath, `${JSON.stringify(event)}\n`, "utf8");
    },
  };
}

/**
 * Read a JSONL ledger back. Missing file yields []; blank or corrupt
 * lines (e.g. a torn final write) are skipped.
 */
export function readWorkflowLedger(
  filePath: string,
): (WorkflowEvent & { runId?: string })[] {
  let content: string;
  try {
    content = fs.readFileSync(filePath, "utf8");
  } catch {
    return [];
  }
  const events: (WorkflowEvent & { runId?: string })[] = [];
  for (const line of content.split("\n")) {
    const trimmed = line.trim();
    if (!trimmed) {
      continue;
    }
    try {
      const parsed: unknown = JSON.parse(trimmed);
      if (
        typeof parsed === "object" &&
        parsed !== null &&
        typeof (parsed as { type?: unknown }).type === "string"
      ) {
        events.push(parsed as WorkflowEvent & { runId?: string });
      }
    } catch {
      // Tolerate corrupt lines.
    }
  }
  return events;
}
