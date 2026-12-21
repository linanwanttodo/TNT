import * as fs from "fs";
import * as path from "path";

export interface PruneOldestOptions {
  /**
   * Restrict pruning to entries this predicate accepts. Rejected entries
   * stay in place and do not count toward `keep`; a directory is not yet
   * known here, so callers match on the entry name.
   */
  filter?: (file: string) => boolean;
}

/**
 * Keep only the newest `keep` matching regular files in a directory,
 * deleting the rest by modification time. Best effort: an entry that
 * cannot be inspected or removed is skipped rather than failing the
 * write that triggered the prune.
 */
export function pruneOldest(
  dir: string,
  keep: number,
  options: PruneOldestOptions = {},
): void {
  const files = fs
    .readdirSync(dir)
    .filter((file) => !options.filter || options.filter(file))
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
  for (const { full } of files.slice(keep)) {
    try {
      fs.rmSync(full, { force: true });
    } catch {}
  }
}
