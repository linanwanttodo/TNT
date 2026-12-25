import fs from "fs";
import path from "path";

import { writeFileAtomically } from "../util/atomicWrite.js";
import { env } from "../util/env.js";
import { withFileMutexSync } from "../util/fileMutex.js";

const MAX_HISTORY_SIZE = 1000;

/**
 * Compact the append log once it holds this many lines. The cap keeps at
 * most MAX_HISTORY_SIZE entries, so a rewrite at twice that is rare (every
 * thousand submissions or so) and the log never grows without bound.
 */
const COMPACT_LINE_THRESHOLD = MAX_HISTORY_SIZE * 2;

/**
 * The file this process records submitted lines in. Tests set
 * TNT_INPUT_HISTORY_DIR per case so concurrent cases on one worker never
 * share a file; unset, it is the user's global dir.
 */
function resolveHistoryFile(): string {
  const dir = process.env.TNT_INPUT_HISTORY_DIR;
  return dir
    ? path.join(dir, "input_history.json")
    : path.join(env.continueHome, "input_history.json");
}

export interface InputHistoryEntry {
  text: string;
  timestamp: number;
}

function isEntry(value: unknown): value is InputHistoryEntry {
  return (
    typeof value === "object" &&
    value !== null &&
    typeof (value as InputHistoryEntry).text === "string" &&
    typeof (value as InputHistoryEntry).timestamp === "number"
  );
}

/**
 * Submitted lines, newest first in memory.
 *
 * On disk this is an append-only JSONL log (`input_history.jsonl`, one
 * entry per line): submitting a line appends that line instead of
 * atomically rewriting up to a thousand entries. The pre-JSONL file
 * (`input_history.json`, a JSON array) is still read and merged, so an
 * upgrade - or an older CLI window still writing the old format - loses
 * nothing; the next compaction folds the legacy entries into the log and
 * removes the old file. A crash can tear at most the last appended line,
 * which load skips; every earlier entry survives.
 */
export class InputHistory {
  private history: InputHistoryEntry[] = [];
  private currentIndex: number = -1;
  private originalInput: string = "";
  /** The append-only log. */
  private readonly historyFile: string;
  /** The legacy JSON array, read and merged until compaction removes it. */
  private readonly legacyFile: string;
  /** Lines currently in the log, as far as this instance knows. */
  private logLineCount = 0;
  /**
   * The log's byte size and the legacy file's size/mtime at the last
   * merge. A submit only re-reads the files when another instance changed
   * them; the common case is one append and two stats.
   */
  private knownLogSize = 0;
  private knownLegacySignature = "";
  /** False when the log ends mid-line (a torn append); the next append
   * starts with a newline so the new entry is not glued to the fragment. */
  private logEndsWithNewline = true;

  constructor(historyFile: string = resolveHistoryFile()) {
    if (historyFile.endsWith(".jsonl")) {
      this.historyFile = historyFile;
      this.legacyFile = `${historyFile.slice(0, -".jsonl".length)}.json`;
    } else {
      this.legacyFile = historyFile;
      this.historyFile = historyFile.endsWith(".json")
        ? `${historyFile.slice(0, -".json".length)}.jsonl`
        : `${historyFile}.jsonl`;
    }
    this.loadHistory();
  }

  private loadHistory(): void {
    try {
      const dir = path.dirname(this.historyFile);
      if (!fs.existsSync(dir)) {
        fs.mkdirSync(dir, { recursive: true });
      }
      this.history = this.readMergedFromDisk();
      this.refreshDiskState();
    } catch (error) {
      console.error("Failed to load input history:", error);
      this.history = [];
    }
  }

  /**
   * Both files merged into one newest-first list. Entries are ordered by
   * timestamp; ties break by write order (legacy array order, then log
   * line order), and a repeated text keeps only its newest occurrence -
   * the same dedup the in-memory list applies on submit.
   */
  private readLegacyEntries(): InputHistoryEntry[] {
    try {
      if (!fs.existsSync(this.legacyFile)) return [];
      const parsed: unknown = JSON.parse(
        fs.readFileSync(this.legacyFile, "utf8"),
      );
      if (!Array.isArray(parsed)) return [];
      // The legacy array is newest first; walk it oldest first so
      // sequence numbers follow write order.
      return [...parsed].reverse().filter(isEntry);
    } catch {
      // A damaged legacy file must not hide the log's entries.
      return [];
    }
  }

  private parseLogEntry(line: string): InputHistoryEntry | null {
    try {
      const parsed: unknown = JSON.parse(line);
      return isEntry(parsed) ? parsed : null;
    } catch {
      // A torn final line from a crash mid-append; skip it alone.
      return null;
    }
  }

  private readMergedFromDisk(): InputHistoryEntry[] {
    const sequenced: Array<{ entry: InputHistoryEntry; seq: number }> = [];
    let seq = 0;

    for (const entry of this.readLegacyEntries()) {
      sequenced.push({ entry, seq: seq++ });
    }

    this.logLineCount = 0;
    this.logEndsWithNewline = true;
    try {
      if (fs.existsSync(this.historyFile)) {
        const raw = fs.readFileSync(this.historyFile, "utf8");
        this.logEndsWithNewline = raw.length === 0 || raw.endsWith("\n");
        for (const line of raw.split("\n")) {
          if (!line.trim()) continue;
          this.logLineCount += 1;
          const entry = this.parseLogEntry(line);
          if (entry) sequenced.push({ entry, seq: seq++ });
        }
      }
    } catch {
      // An unreadable log leaves whatever the legacy file held.
    }

    sequenced.sort(
      (a, b) => b.entry.timestamp - a.entry.timestamp || b.seq - a.seq,
    );
    const seen = new Set<string>();
    const merged: InputHistoryEntry[] = [];
    for (const { entry } of sequenced) {
      if (seen.has(entry.text)) continue;
      seen.add(entry.text);
      merged.push(entry);
      if (merged.length >= MAX_HISTORY_SIZE) break;
    }
    return merged;
  }

  private logSizeOnDisk(): number {
    try {
      return fs.statSync(this.historyFile).size;
    } catch {
      return 0;
    }
  }

  private legacySignatureOnDisk(): string {
    try {
      const { size, mtimeMs } = fs.statSync(this.legacyFile);
      return `${size}:${mtimeMs}`;
    } catch {
      return "absent";
    }
  }

  private refreshDiskState(): void {
    this.knownLogSize = this.logSizeOnDisk();
    this.knownLegacySignature = this.legacySignatureOnDisk();
  }

  /** Whether another instance wrote either file since our last merge. */
  private diskChangedUnderUs(): boolean {
    return (
      this.logSizeOnDisk() !== this.knownLogSize ||
      this.legacySignatureOnDisk() !== this.knownLegacySignature
    );
  }

  /**
   * Fold the merged, capped history back into the log as one atomic
   * rewrite, oldest first, and drop the legacy file it now subsumes.
   * Entries another instance appended are re-read first so they survive;
   * only an append racing the rename itself can be lost, the same window
   * the old full-rewrite save had on every submit.
   */
  private compact(): void {
    this.history = this.readMergedFromDisk();
    const body = [...this.history]
      .reverse()
      .map((entry) => JSON.stringify(entry))
      .join("\n");
    writeFileAtomically(this.historyFile, body ? `${body}\n` : "");
    this.logEndsWithNewline = true;
    this.logLineCount = this.history.length;
    try {
      fs.rmSync(this.legacyFile, { force: true });
    } catch {
      // The legacy entries are in the log now; a leftover file only
      // re-merges the same entries next load.
    }
    this.refreshDiskState();
  }

  addEntry(text: string): void {
    if (!text.trim()) return;

    const entry: InputHistoryEntry = { text, timestamp: Date.now() };
    // Remove duplicate if it exists, then the new entry leads.
    this.history = this.history.filter((existing) => existing.text !== text);
    this.history.unshift(entry);
    if (this.history.length > MAX_HISTORY_SIZE) {
      this.history = this.history.slice(0, MAX_HISTORY_SIZE);
    }

    try {
      const dir = path.dirname(this.historyFile);
      if (!fs.existsSync(dir)) {
        fs.mkdirSync(dir, { recursive: true });
      }
      // Appends and compaction take the same cross-process lock so a
      // rewrite cannot overwrite a line another window submits between
      // the read and the rename.
      withFileMutexSync(`${this.historyFile}.lock`, () => {
        const otherWriter = this.diskChangedUnderUs();
        const line = `${this.logEndsWithNewline ? "" : "\n"}${JSON.stringify(entry)}\n`;
        fs.appendFileSync(this.historyFile, line, { mode: 0o600 });
        this.logEndsWithNewline = true;
        this.logLineCount += 1;
        this.knownLogSize += Buffer.byteLength(line);

        if (this.logLineCount > COMPACT_LINE_THRESHOLD) {
          this.compact();
        } else if (otherWriter) {
          // Another instance wrote since our last merge; its entries belong
          // in this list too, not just in the file.
          this.history = this.readMergedFromDisk();
          this.refreshDiskState();
        }
      });
    } catch (error) {
      console.error("Failed to save input history:", error);
      // The append may have landed before the failure (compaction); resync
      // the known sizes so the next submit merges against current data. A
      // failed compaction retries after a hundred more lines, not on every
      // submit against a full disk.
      this.refreshDiskState();
      if (this.logLineCount > COMPACT_LINE_THRESHOLD) {
        this.logLineCount = COMPACT_LINE_THRESHOLD - 100;
      }
    }
    this.resetNavigation();
  }

  navigateUp(currentInput: string): string | null {
    if (this.history.length === 0) return null;

    // Store original input on first navigation
    if (this.currentIndex === -1) {
      this.originalInput = currentInput;
      this.currentIndex = 0;
    } else if (this.currentIndex < this.history.length - 1) {
      this.currentIndex++;
    }

    return this.history[this.currentIndex]?.text || null;
  }

  navigateDown(): string | null {
    if (this.currentIndex === -1) return null;

    if (this.currentIndex > 0) {
      this.currentIndex--;
      return this.history[this.currentIndex]?.text || null;
    } else {
      // Return to original input
      const originalInput = this.originalInput;
      this.resetNavigation();
      return originalInput;
    }
  }

  resetNavigation(): void {
    this.currentIndex = -1;
    this.originalInput = "";
  }

  /**
   * The entries containing `query`, case-insensitive, newest first. The
   * caller owns the position within the result; this only answers what the
   * result set is.
   */
  searchMatches(query: string): InputHistoryEntry[] {
    const needle = query.trim().toLowerCase();
    if (!needle) return [];
    return this.history.filter((entry) =>
      entry.text.toLowerCase().includes(needle),
    );
  }

  getHistory(): InputHistoryEntry[] {
    return [...this.history];
  }

  clearHistory(): void {
    this.history = [];
    this.resetNavigation();
    try {
      const dir = path.dirname(this.historyFile);
      if (!fs.existsSync(dir)) {
        fs.mkdirSync(dir, { recursive: true });
      }
      writeFileAtomically(this.historyFile, "");
      fs.rmSync(this.legacyFile, { force: true });
      this.logEndsWithNewline = true;
      this.logLineCount = 0;
      this.refreshDiskState();
    } catch (error) {
      console.error("Failed to save input history:", error);
    }
  }
}
