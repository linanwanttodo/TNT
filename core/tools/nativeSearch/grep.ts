import fs from "fs";
import { Worker } from "node:worker_threads";
import os from "os";

import { InvalidSearchPatternError } from "./errors.js";
import { walkFiles } from "./walk.js";

export { InvalidSearchPatternError } from "./errors.js";

export interface NativeGrepOptions {
  root: string;
  workspaceRoot?: string;
  pattern: string;
  filePattern?: string;
  excludeGlobs?: string[];
  deniedGlobs?: string[];
  signal?: AbortSignal;
}

const WORKER_SOURCE = `
const { parentPort } = require("node:worker_threads");
const fs = require("node:fs");
parentPort.on("message", (job) => {
  const { id, files, pattern, literal } = job;
  let regex;
  if (literal === undefined) {
    try {
      regex = new RegExp(pattern);
    } catch (error) {
      parentPort.postMessage({ id, error: String(error) });
      return;
    }
  }
  const needle = literal === undefined ? undefined : Buffer.from(literal);
  const matches = [];
  for (const file of files) {
    let buffer;
    try {
      buffer = fs.readFileSync(file);
    } catch {
      continue;
    }
    if (buffer.indexOf(0) !== -1) continue;
    if (needle !== undefined && buffer.indexOf(needle) === -1) continue;
    const lines = buffer.toString("utf8").split("\\n");
    for (let index = 0; index < lines.length; index++) {
      const line = lines[index];
      const hit =
        literal !== undefined ? line.includes(literal) : regex.test(line);
      if (hit) matches.push(file + ":" + (index + 1) + ":" + line);
    }
  }
  parentPort.postMessage({ id, matches });
});
`;

interface PendingJob {
  resolve: (matches: string[]) => void;
  reject: (error: Error) => void;
  payload: { id: number; files: string[]; pattern: string; literal?: string };
}

function poolSize(): number {
  const cpus =
    typeof os.availableParallelism === "function"
      ? os.availableParallelism()
      : os.cpus().length;
  return Math.max(1, Math.min(8, cpus - 1));
}

class GrepWorkerPool {
  private workers: Worker[] = [];
  private idle: Worker[] = [];
  private pending = new Map<number, PendingJob>();
  private queue: number[] = [];
  private nextId = 0;

  constructor(private readonly size: number) {}

  private spawn(): Worker {
    const worker = new Worker(WORKER_SOURCE, { eval: true });
    worker.unref();
    worker.on("message", (message: { id: number; matches?: string[] }) => {
      const pending = this.pending.get(message.id);
      this.pending.delete(message.id);
      this.idle.push(worker);
      this.updateRefs();
      pending?.resolve(message.matches ?? []);
      this.pump();
    });
    const fail = (error: Error): void => {
      this.workers = this.workers.filter((entry) => entry !== worker);
      this.idle = this.idle.filter((entry) => entry !== worker);
      for (const [id, pending] of this.pending) {
        if (pending.payload.id >= 0 && this.owner.get(id) === worker) {
          this.pending.delete(id);
          this.owner.delete(id);
          pending.reject(error);
        }
      }
      worker.terminate().catch(() => undefined);
      this.pump();
    };
    worker.on("error", fail);
    worker.on("exit", (code) => {
      if (code !== 0) fail(new Error(`search worker exited with code ${code}`));
    });
    this.workers.push(worker);
    this.idle.push(worker);
    return worker;
  }

  private owner = new Map<number, Worker>();

  run(
    files: string[],
    pattern: string,
    literal: string | undefined,
  ): Promise<string[]> {
    while (this.workers.length < this.size) this.spawn();
    return new Promise<string[]>((resolve, reject) => {
      const id = this.nextId++;
      this.pending.set(id, {
        resolve,
        reject,
        payload: { id, files, pattern, literal },
      });
      this.queue.push(id);
      this.pump();
    });
  }

  private pump(): void {
    while (this.queue.length > 0 && this.idle.length > 0) {
      const id = this.queue.shift()!;
      const worker = this.idle.pop()!;
      const pending = this.pending.get(id);
      if (!pending) continue;
      this.owner.set(id, worker);
      worker.ref();
      worker.postMessage(pending.payload);
    }
    this.updateRefs();
  }

  private updateRefs(): void {
    const busy = this.queue.length > 0 || this.pending.size > 0;
    for (const worker of this.workers) {
      if (busy) worker.ref();
      else if (this.idle.includes(worker)) worker.unref();
    }
  }

  dispose(): void {
    for (const worker of this.workers)
      worker.terminate().catch(() => undefined);
    this.workers = [];
    this.idle = [];
    this.pending.clear();
    this.queue = [];
    this.owner.clear();
  }
}

let pool: GrepWorkerPool | undefined;

function getPool(): GrepWorkerPool {
  pool ??= new GrepWorkerPool(poolSize());
  return pool;
}

export function resetGrepPoolForTests(): void {
  pool?.dispose();
  pool = undefined;
}

function isLiteralPattern(pattern: string): boolean {
  return !/[.*+?^${}()|[\]\\]/.test(pattern);
}

function grepPathsInline(
  files: string[],
  pattern: string,
  literal: string | undefined,
  signal?: AbortSignal,
): string[] {
  const regex = literal === undefined ? new RegExp(pattern) : undefined;
  const needle = literal === undefined ? undefined : Buffer.from(literal);
  const matches: string[] = [];
  for (const file of files) {
    if (signal?.aborted) break;
    let buffer: Buffer;
    try {
      buffer = fs.readFileSync(file);
    } catch {
      continue;
    }
    if (buffer.indexOf(0) !== -1) continue;
    if (needle !== undefined && buffer.indexOf(needle) === -1) continue;
    const lines = buffer.toString("utf8").split("\n");
    for (let index = 0; index < lines.length; index++) {
      const line = lines[index];
      const hit =
        literal === undefined ? regex!.test(line) : line.includes(literal);
      if (hit) matches.push(`${file}:${index + 1}:${line}`);
    }
  }
  return matches;
}

async function grepPaths(
  files: string[],
  pattern: string,
  literal: string | undefined,
  signal?: AbortSignal,
): Promise<string[]> {
  if (signal?.aborted) return [];
  if (files.length < 64 || poolSize() === 1) {
    return grepPathsInline(files, pattern, literal, signal);
  }
  try {
    const workerCount = poolSize();
    const chunks: string[][] = Array.from({ length: workerCount }, () => []);
    files.forEach((file, index) => chunks[index % workerCount].push(file));
    const workerPool = getPool();
    const results = await Promise.all(
      chunks.map((chunk) => workerPool.run(chunk, pattern, literal)),
    );
    if (signal?.aborted) return [];
    return results.flat();
  } catch {
    return grepPathsInline(files, pattern, literal, signal);
  }
}

/**
 * Searches file contents in-process: walk the tree with the repository's own
 * ignore rules, skip binary files, and split the reads across a small pool of
 * Node worker threads so a large tree still scans in parallel.
 */
export async function grepFiles(options: NativeGrepOptions): Promise<string[]> {
  try {
    new RegExp(options.pattern);
  } catch (error) {
    throw new InvalidSearchPatternError(options.pattern, error);
  }
  const literal = isLiteralPattern(options.pattern)
    ? options.pattern
    : undefined;

  const files = walkFiles({
    root: options.root,
    workspaceRoot: options.workspaceRoot,
    includeGlobs: options.filePattern ? [options.filePattern] : undefined,
    excludeGlobs: options.excludeGlobs,
    deniedGlobs: options.deniedGlobs,
    includeHiddenFiles: false,
    includeHiddenDirs: false,
    respectIgnoreFiles: true,
    signal: options.signal,
  });

  return grepPaths(
    files.map((file) => file.path),
    options.pattern,
    literal,
    options.signal,
  );
}
