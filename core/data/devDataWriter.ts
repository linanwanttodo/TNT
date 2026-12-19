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
}

export const DEV_DATA_MAX_FILE_BYTES = 10 * 1024 * 1024;
export const DEV_DATA_MAX_FILES = 3;
export const DEV_DATA_MAX_TOTAL_BYTES = 100 * 1024 * 1024;
export const DEV_DATA_FLUSH_INTERVAL_MS = 1000;
export const DEV_DATA_FLUSH_BYTES = 64 * 1024;

export class BatchedRotatingAppendWriter {
  private readonly maxFileBytes: number;
  private readonly maxFiles: number;
  private readonly maxTotalBytes: number;
  private readonly flushIntervalMs: number;
  private readonly flushBytes: number;

  private queues = new Map<string, string[]>();
  private queuedBytes = new Map<string, number>();
  private timer: ReturnType<typeof setTimeout> | null = null;
  private flushChain: Promise<void> = Promise.resolve();

  constructor(options: DevDataWriterOptions = {}) {
    this.maxFileBytes = options.maxFileBytes ?? DEV_DATA_MAX_FILE_BYTES;
    this.maxFiles = Math.max(1, options.maxFiles ?? DEV_DATA_MAX_FILES);
    this.maxTotalBytes = options.maxTotalBytes ?? DEV_DATA_MAX_TOTAL_BYTES;
    this.flushIntervalMs =
      options.flushIntervalMs ?? DEV_DATA_FLUSH_INTERVAL_MS;
    this.flushBytes = options.flushBytes ?? DEV_DATA_FLUSH_BYTES;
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
    this.flushChain = this.flushChain.then(async () => {
      for (const [filepath, lines] of pending) {
        await this.appendBatch(filepath, lines);
      }
    });
    return this.flushChain;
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

  private async appendBatch(filepath: string, lines: string[]): Promise<void> {
    try {
      const payload = lines.map((line) => `${line}\n`).join("");
      await fs.promises.mkdir(path.dirname(filepath), { recursive: true });
      await this.rotateIfNeeded(filepath, Buffer.byteLength(payload));
      await fs.promises.appendFile(filepath, payload, "utf8");
      await this.enforceTotalCap(path.dirname(path.dirname(filepath)));
    } catch (error) {
      console.error("Error writing local dev data:", error);
    }
  }

  private async rotateIfNeeded(
    filepath: string,
    incomingBytes: number,
  ): Promise<void> {
    let size = 0;
    try {
      size = (await fs.promises.stat(filepath)).size;
    } catch {
      return; // File does not exist yet; nothing to rotate.
    }
    if (size === 0 || size + incomingBytes <= this.maxFileBytes) {
      return;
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
