import * as fs from "fs";
import * as path from "path";

/**
 * Keep only the newest `keep` files in a directory, deleting the rest by
 * modification time. Best effort: a file that cannot be removed is left
 * for the next prune rather than failing the write that triggered it.
 */
export function pruneOldest(dir: string, keep: number): void {
  const files = fs
    .readdirSync(dir)
    .map((file) => ({
      file,
      mtimeMs: fs.statSync(path.join(dir, file)).mtimeMs,
    }))
    .sort((a, b) => b.mtimeMs - a.mtimeMs);
  for (const { file } of files.slice(keep)) {
    try {
      fs.rmSync(path.join(dir, file), { force: true });
    } catch {}
  }
}
