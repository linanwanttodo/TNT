import fs from "fs";
import path from "path";

/**
 * Batched, rotating append writer for local dev-data event logs.
 *
 * The previous implementation appended every event with a synchronous
 * `writeFileSync` and had no size bound at all: autocomplete events fire
 * many times a minute while typing, so the log both blocked the event
 * loop on every keystroke burst and grew forever under `~/.tnt/dev_data`.
 *
 * This writer keeps the same on-disk format (one JSON object per line,
 * one file per event name) but:
 * - queues lines in memory and flushes asynchronously, at most once per
 *   `flushIntervalMs` or when `flushBytes` are queued;
 * - rotates a file at `maxFileBytes`, keeping `maxFiles` files in total
 *   (the active file plus `maxFiles - 1` rotated siblings);
 * - enforces a total cap across the dev-data directory by deleting the
 *   oldest rotated files first. Active files are never deleted to meet
 *   the cap, so a burst can exceed it briefly but cannot grow unboundedly
 *   across restarts.
 *
 * All failures are swallowed after a console error: dev data is
 * best-effort telemetry and must never break the caller.
 */
export interface DevDataWriterOptions {
  /** Rotate a single event file once it would exceed this size. */
  maxFileBytes?: number;
  /** Total files kept per event, including the active one. */
  maxFiles?: number;
  /** Cap on the whole dev-data directory (rotated files deleted first). */
  maxTotalBytes?: number;
  /** Flush queued lines at least this often. */
  flushIntervalMs?: number;
  /** Flush early once this many bytes are queued for one file. */
  flushBytes?: number;
  /**
   * Minimum interval between whole-directory total-cap scans. The scan
   * walks and stats every dev-data file; running it on every flush made
   * each 1s batch pay for the whole tree. It now runs on the first
   * flush, after a rotation (the only moment rotated files appear), and
   * at most once per this interval otherwise.
   */
  capScanIntervalMs?: number;
}

export const DEV_DATA_MAX_FILE_BYTES = 10 * 1024 * 1024;
export const DEV_DATA_MAX_FILES = 3;
export const DEV_DATA_MAX_TOTAL_BYTES = 100 * 1024 * 1024;
export const DEV_DATA_FLUSH_INTERVAL_MS = 1000;
export const DEV_DATA_FLUSH_BYTES = 64 * 1024;
export const DEV_DATA_CAP_SCAN_INTERVAL_MS = 60_000;

export class BatchedRotatingAppendWriter {
  private readonly maxFileBytes: number;
  private readonly maxFiles: number;
  private readonly maxTotalBytes: number;
  private readonly flushIntervalMs: number;
  private readonly flushBytes: number;
  private readonly capScanIntervalMs: number;
  private lastCapScanAt = 0;

  private queues = new Map<string, string[]>();
  private queuedBytes = new Map<string, number>();
  private timer: ReturnType<typeof setTimeout> | null = null;
  private flushChain: Promise<void> = Promise.resolve();
  /**
   * Batches an async flush has taken off the queue but not finished.
   * flushSync/discard must account for these too: lines only in a batch
   * are invisible to the queue, so an exit flush that read the queue
   * alone would lose them, and a discard that ignored them would let the
   * chain write them anyway. `cancelled` tells the chain to skip whatever
   * it has not appended yet; an append already handed to the OS cannot
   * be recalled, so flushSync may duplicate that one entry rather than
   * lose it, and discard cannot unwrite it.
   */
  private inFlight = new Set<{
    entries: { filepath: string; lines: string[]; done: boolean }[];
    cancelled: boolean;
  }>();

  constructor(options: DevDataWriterOptions = {}) {
    this.maxFileBytes = options.maxFileBytes ?? DEV_DATA_MAX_FILE_BYTES;
    this.maxFiles = Math.max(1, options.maxFiles ?? DEV_DATA_MAX_FILES);
    this.maxTotalBytes = options.maxTotalBytes ?? DEV_DATA_MAX_TOTAL_BYTES;
    this.flushIntervalMs =
      options.flushIntervalMs ?? DEV_DATA_FLUSH_INTERVAL_MS;
    this.flushBytes = options.flushBytes ?? DEV_DATA_FLUSH_BYTES;
    this.capScanIntervalMs =
      options.capScanIntervalMs ?? DEV_DATA_CAP_SCAN_INTERVAL_MS;
  }

  /** Queue one line (without trailing newline) for `filepath`. */
  append(filepath: string, line: string): void {
    const queue = this.queues.get(filepath) ?? [];
    queue.push(line);
    this.queues.set(filepath, queue);
    const bytes =
      (this.queuedBytes.get(filepath) ?? 0) + Buffer.byteLength(line) + 1;
    this.queuedBytes.set(filepath, bytes);

    if (bytes >= this.flushBytes) {
      void this.flush();
    } else {
      this.scheduleFlush();
    }
  }

  /** Flush every queued line now. Safe to call concurrently. */
  flush(): Promise<void> {
    if (this.timer) {
      clearTimeout(this.timer);
      this.timer = null;
    }
    const pending = this.queues;
    this.queues = new Map();
    this.queuedBytes = new Map();
    if (pending.size === 0) {
      return this.flushChain;
    }
    const batch = {
      entries: [...pending].map(([filepath, lines]) => ({
        filepath,
        lines,
        done: false,
      })),
      cancelled: false,
    };
    this.inFlight.add(batch);
    this.flushChain = this.flushChain.then(async () => {
      try {
        for (const entry of batch.entries) {
          if (batch.cancelled || entry.done) {
            continue;
          }
          await this.appendBatch(entry, batch);
        }
      } finally {
        this.inFlight.delete(batch);
      }
    });
    return this.flushChain;
  }

  /**
   * Synchronous flush for process-exit hooks, where awaiting the async
   * chain is impossible. Appends everything not yet on disk — queued
   * lines and the unfinished entries of in-flight async batches, in
   * order — with the same rotation rule, and cancels those batches so
   * the chain does not write them again. The total-cap scan is skipped:
   * it is a periodic cleanup, not something to walk the tree for while
   * exiting.
   */
  flushSync(): void {
    if (this.timer) {
      clearTimeout(this.timer);
      this.timer = null;
    }
    const pending = new Map<string, string[]>();
    const collect = (filepath: string, lines: string[]) => {
      const existing = pending.get(filepath) ?? [];
      existing.push(...lines);
      pending.set(filepath, existing);
    };
    for (const batch of this.inFlight) {
      batch.cancelled = true;
      for (const entry of batch.entries) {
        if (!entry.done) {
          entry.done = true;
          collect(entry.filepath, entry.lines);
        }
      }
    }
    for (const [filepath, lines] of this.queues) {
      collect(filepath, lines);
    }
    this.queues = new Map();
    this.queuedBytes = new Map();
    for (const [filepath, lines] of pending) {
      try {
        const payload = lines.map((line) => `${line}\n`).join("");
        fs.mkdirSync(path.dirname(filepath), { recursive: true });
        this.rotateIfNeededSync(filepath, Buffer.byteLength(payload));
        fs.appendFileSync(filepath, payload, "utf8");
      } catch (error) {
        console.error("Error writing local dev data:", error);
      }
    }
  }

  /**
   * Drop queued and in-flight lines without writing them (e.g. telemetry
   * opt-out). Cancelling the in-flight batches stops the async chain
   * from appending anything it has not handed to the OS yet.
   */
  discard(): void {
    if (this.timer) {
      clearTimeout(this.timer);
      this.timer = null;
    }
    for (const batch of this.inFlight) {
      batch.cancelled = true;
    }
    this.queues = new Map();
    this.queuedBytes = new Map();
  }

  private scheduleFlush(): void {
    if (this.timer) {
      return;
    }
    this.timer = setTimeout(() => {
      this.timer = null;
      void this.flush();
    }, this.flushIntervalMs);
    // Never keep the process alive just to write telemetry.
    this.timer.unref?.();
  }

  private async appendBatch(
    entry: { filepath: string; lines: string[]; done: boolean },
    batch: { cancelled: boolean },
  ): Promise<void> {
    const { filepath, lines } = entry;
    try {
      const payload = lines.map((line) => `${line}\n`).join("");
      await fs.promises.mkdir(path.dirname(filepath), { recursive: true });
      if (batch.cancelled) {
        return;
      }
      const rotated = await this.rotateIfNeeded(
        filepath,
        Buffer.byteLength(payload),
      );
      if (batch.cancelled) {
        return;
      }
      await fs.promises.appendFile(filepath, payload, "utf8");
      entry.done = true;
      // Whole-tree cap scan: first flush, after rotation, or once per
      // interval — not on every batch (see capScanIntervalMs).
      if (
        !batch.cancelled &&
        (rotated || Date.now() - this.lastCapScanAt >= this.capScanIntervalMs)
      ) {
        this.lastCapScanAt = Date.now();
        await this.enforceTotalCap(path.dirname(path.dirname(filepath)));
      }
    } catch (error) {
      console.error("Error writing local dev data:", error);
    }
  }

  private async rotateIfNeeded(
    filepath: string,
    incomingBytes: number,
  ): Promise<boolean> {
    let size = 0;
    try {
      size = (await fs.promises.stat(filepath)).size;
    } catch {
      return false; // File does not exist yet; nothing to rotate.
    }
    if (size === 0 || size + incomingBytes <= this.maxFileBytes) {
      return false;
    }
    // Shift rotated siblings up, dropping the oldest beyond maxFiles.
    for (let index = this.maxFiles - 1; index >= 1; index--) {
      const from = index === 1 ? filepath : `${filepath}.${index - 1}`;
      const to = `${filepath}.${index}`;
      try {
        await fs.promises.rename(from, to);
      } catch {
        // Missing sibling is fine; rotation is best-effort.
      }
    }
    if (this.maxFiles === 1) {
      await fs.promises.rm(filepath, { force: true });
    }
    return true;
  }

  private rotateIfNeededSync(filepath: string, incomingBytes: number): void {
    let size = 0;
    try {
      size = fs.statSync(filepath).size;
    } catch {
      return;
    }
    if (size === 0 || size + incomingBytes <= this.maxFileBytes) {
      return;
    }
    for (let index = this.maxFiles - 1; index >= 1; index--) {
      const from = index === 1 ? filepath : `${filepath}.${index - 1}`;
      const to = `${filepath}.${index}`;
      try {
        fs.renameSync(from, to);
      } catch {
        // Missing sibling is fine; rotation is best-effort.
      }
    }
    if (this.maxFiles === 1) {
      fs.rmSync(filepath, { force: true });
    }
  }

  /**
   * Delete oldest rotated files under `rootDir` (the dev-data directory,
   * whose children are schema-version directories) until the total size
   * fits the cap. Active `.jsonl` files are left alone.
   */
  private async enforceTotalCap(rootDir: string): Promise<void> {
    const rotated: { filepath: string; size: number; mtimeMs: number }[] = [];
    let total = 0;

    const scan = async (dir: string, depth: number): Promise<void> => {
      let entries: fs.Dirent[];
      try {
        entries = await fs.promises.readdir(dir, { withFileTypes: true });
      } catch {
        return;
      }
      for (const entry of entries) {
        const entryPath = path.join(dir, entry.name);
        if (entry.isDirectory() && depth < 2) {
          await scan(entryPath, depth + 1);
        } else if (entry.isFile()) {
          try {
            const stat = await fs.promises.stat(entryPath);
            total += stat.size;
            if (/\.jsonl\.\d+$/.test(entry.name)) {
              rotated.push({
                filepath: entryPath,
                size: stat.size,
                mtimeMs: stat.mtimeMs,
              });
            }
          } catch {
            // Raced with another cleanup; ignore.
          }
        }
      }
    };

    await scan(rootDir, 0);
    if (total <= this.maxTotalBytes) {
      return;
    }
    rotated.sort((a, b) => a.mtimeMs - b.mtimeMs);
    for (const file of rotated) {
      if (total <= this.maxTotalBytes) {
        break;
      }
      try {
        await fs.promises.rm(file.filepath, { force: true });
        total -= file.size;
      } catch {
        // Best-effort.
      }
    }
  }
}
