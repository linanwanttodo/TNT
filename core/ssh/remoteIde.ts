import path from "path";
import { fileURLToPath, pathToFileURL } from "url";

import type { FileStatsMap, FileType, IdeInfo } from "../index.js";
import FileSystemIde from "../util/filesystem.js";

import type { SshMaster } from "./master.js";

const DEFAULT_MAX_READ_BYTES = 2 * 1024 * 1024;

export interface SshIdeOptions {
  master: SshMaster;
  remoteRoot: string;
  maxReadBytes?: number;
  maxResults?: number;
}

interface RemoteResult {
  code: number | null;
  stdout: string;
  stderr: string;
}

export function checkRemotePath(value: string): string {
  if (/[\u0000-\u001f\u007f]/.test(value)) {
    throw new Error("Remote paths with control characters are not allowed.");
  }
  return value;
}

/**
 * Normalizes a remote path and refuses anything that leaves the workspace root.
 * Relative paths resolve against the root; absolute paths are only accepted
 * when they already point inside it.
 */
export function ensureRemotePathWithinRoot(
  remoteRoot: string,
  target: string,
): string {
  const checked = checkRemotePath(target);
  const root = path.posix.resolve("/", remoteRoot);
  const normalizedRoot = root === "/" ? "/" : root.replace(/\/+$/, "");
  const normalized = path.posix.resolve(normalizedRoot, checked);
  const relative = path.posix.relative(normalizedRoot, normalized);
  if (
    relative === ".." ||
    relative.startsWith("../") ||
    path.posix.isAbsolute(relative)
  ) {
    throw new Error(
      `Remote path ${target} is outside the SSH workspace root ${normalizedRoot}.`,
    );
  }
  return normalized;
}

function shQuote(value: string): string {
  if (value.includes("\u0000")) {
    throw new Error("Remote commands cannot contain NUL bytes.");
  }
  return `'${value.replace(/'/g, `'\\''`)}'`;
}

const READ_SCRIPT = `
p=$1
limit=$2
if [ ! -e "$p" ]; then printf 'tnt:missing' >&2; exit 3; fi
if [ -d "$p" ]; then printf 'tnt:directory' >&2; exit 4; fi
size=$(wc -c < "$p" 2>/dev/null | tr -d ' ')
if [ -n "$size" ] && [ "$size" -gt "$limit" ]; then printf 'tnt:too-large %s' "$size" >&2; exit 5; fi
cat -- "$p"
`;

const WRITE_SCRIPT = `
target=$1
if [ -d "$target" ]; then printf 'tnt:is-a-directory' >&2; exit 6; fi
dir=$(dirname -- "$target")
mkdir -p -- "$dir" || exit 1
tmp=$(mktemp "$dir/.tnt-write.XXXXXX") || exit 1
if ! cat > "$tmp"; then rm -f -- "$tmp"; exit 1; fi
mode=""
if [ -e "$target" ]; then
  mode=$(stat -c %a -- "$target" 2>/dev/null || stat -f %Lp -- "$target" 2>/dev/null || true)
fi
if [ -n "$mode" ]; then chmod "$mode" -- "$tmp" 2>/dev/null || true; else chmod 0644 -- "$tmp"; fi
if ! mv -f -- "$tmp" "$target"; then rm -f -- "$tmp"; exit 1; fi
`;

const STATS_SCRIPT = `
for f in "$@"; do
  if [ -f "$f" ]; then kind=f; elif [ -d "$f" ]; then kind=d; elif [ -L "$f" ]; then kind=l; else continue; fi
  size=$(wc -c < "$f" 2>/dev/null | tr -d ' ')
  mtime=$(stat -c %Y -- "$f" 2>/dev/null || stat -f %m -- "$f" 2>/dev/null || printf 0)
  printf '%s\\t%s\\t%s\\t%s\\n' "$f" "$kind" "$size" "$mtime"
done
`;

const LIST_DIR_SCRIPT = `
dir=$1
if [ ! -d "$dir" ]; then printf 'tnt:missing' >&2; exit 3; fi
for entry in "$dir"/* "$dir"/.[!.]* "$dir"/..?*; do
  if [ ! -e "$entry" ] && [ ! -L "$entry" ]; then continue; fi
  name=\${entry##*/}
  if [ -L "$entry" ]; then kind=l; elif [ -d "$entry" ]; then kind=d; else kind=f; fi
  printf '%s\\t%s\\n' "$name" "$kind"
done
`;

const GLOB_SCRIPT = `
cd -- "$1" || exit 3
pattern=$2
limit=$3
if command -v rg >/dev/null 2>&1; then
  rg --files --glob="$pattern" -- . 2>/dev/null | head -n "$limit"
else
  find . -type f 2>/dev/null | sed 's#^\\./##' | head -n "$limit"
fi
`;

const SEARCH_SCRIPT = `
cd -- "$1" || exit 3
pattern=$2
limit=$3
file_pattern=$4
if command -v rg >/dev/null 2>&1; then
  if [ -n "$file_pattern" ]; then
    rg -n --no-heading --color never --glob="$file_pattern" -e "$pattern" -- . 2>/dev/null | head -n "$limit"
  else
    rg -n --no-heading --color never -e "$pattern" -- . 2>/dev/null | head -n "$limit"
  fi
else
  if [ -n "$file_pattern" ]; then
    grep -rn --include="$file_pattern" -e "$pattern" -- . 2>/dev/null | head -n "$limit"
  else
    grep -rn -e "$pattern" -- . 2>/dev/null | head -n "$limit"
  fi
fi
`;

function globToRegExp(pattern: string): RegExp {
  let out = "^";
  for (let i = 0; i < pattern.length; i++) {
    const ch = pattern[i];
    if (ch === "*") {
      if (pattern[i + 1] === "*") {
        if (pattern[i + 2] === "/") {
          out += "(?:.*/)?";
          i += 2;
        } else {
          out += ".*";
          i += 1;
        }
      } else {
        out += "[^/]*";
      }
    } else if (ch === "?") {
      out += "[^/]";
    } else if ("\\^$+?.()|{}[]".includes(ch)) {
      out += `\\${ch}`;
    } else {
      out += ch;
    }
  }
  return new RegExp(`${out}$`);
}

function matchesRemoteGlob(rel: string, pattern: string): boolean {
  const candidate = pattern.includes("/") ? rel : path.posix.basename(rel);
  return globToRegExp(pattern).test(candidate);
}

function fileTypeFor(kind: string): FileType {
  if (kind === "d") return 2 as FileType;
  if (kind === "l") return 64 as FileType;
  return 1 as FileType;
}

/**
 * Remote file operations over independent ssh channels on the session's shared
 * master connection. Scripts are POSIX sh and every path argument is quoted
 * locally before OpenSSH concatenates them for the remote shell.
 */
export class SshIde extends FileSystemIde {
  readonly master: SshMaster;
  readonly remoteRoot: string;
  private readonly maxReadBytes: number;
  private readonly defaultMaxResults: number;

  constructor(options: SshIdeOptions) {
    super(options.remoteRoot, "cli");
    this.master = options.master;
    this.remoteRoot = options.remoteRoot;
    this.maxReadBytes = options.maxReadBytes ?? DEFAULT_MAX_READ_BYTES;
    this.defaultMaxResults = options.maxResults ?? 1000;
  }

  private async runScript(
    script: string,
    args: string[],
    options: {
      input?: string | Buffer;
      maxBytes?: number;
      timeoutMs?: number;
    } = {},
  ): Promise<RemoteResult> {
    const command = `sh -c ${shQuote(script)} sh${args
      .map((arg) => ` ${shQuote(arg)}`)
      .join("")}`;
    return this.master.channel(command, options);
  }

  async readPath(filePath: string): Promise<string> {
    const target = ensureRemotePathWithinRoot(this.remoteRoot, filePath);
    const result = await this.runScript(
      READ_SCRIPT,
      [target, String(this.maxReadBytes)],
      { maxBytes: this.maxReadBytes + 65_536 },
    );
    if (result.code === 0) return result.stdout;
    if (result.code === 3) throw new Error(`File does not exist: ${target}`);
    if (result.code === 4) throw new Error(`Not a file: ${target}`);
    if (result.code === 5) {
      const size = result.stderr.replace("tnt:too-large", "").trim();
      throw new Error(
        `File is too large: ${target} (${size} bytes exceeds the ${this.maxReadBytes}-byte remote read limit)`,
      );
    }
    throw new Error(
      `Could not read ${target} over SSH: ${
        result.stderr.trim() || `exit code ${result.code}`
      }`,
    );
  }

  async writePath(filePath: string, contents: string): Promise<void> {
    const target = ensureRemotePathWithinRoot(this.remoteRoot, filePath);
    const result = await this.runScript(WRITE_SCRIPT, [target], {
      input: contents,
    });
    if (result.code !== 0) {
      throw new Error(
        `Could not write ${target} over SSH: ${
          result.stderr.trim() || `exit code ${result.code}`
        }`,
      );
    }
  }

  async existsPath(filePath: string): Promise<boolean> {
    const target = ensureRemotePathWithinRoot(this.remoteRoot, filePath);
    const result = await this.runScript(
      'if [ -e "$1" ]; then exit 0; else exit 1; fi',
      [target],
    );
    return result.code === 0;
  }

  async readFile(fileUri: string): Promise<string> {
    return this.readPath(fileURLToPath(fileUri));
  }

  async writeFile(fileUri: string, contents: string): Promise<void> {
    return this.writePath(fileURLToPath(fileUri), contents);
  }

  async fileExists(fileUri: string): Promise<boolean> {
    return this.existsPath(fileURLToPath(fileUri));
  }

  async removeFile(fileUri: string): Promise<void> {
    const target = ensureRemotePathWithinRoot(
      this.remoteRoot,
      fileURLToPath(fileUri),
    );
    const result = await this.runScript('rm -f -- "$1"', [target]);
    if (result.code !== 0) {
      throw new Error(
        `Could not remove ${target} over SSH: ${result.stderr.trim()}`,
      );
    }
  }

  async getFileStats(fileUris: string[]): Promise<FileStatsMap> {
    if (fileUris.length === 0) return {};
    const paths = fileUris.map((uri) =>
      ensureRemotePathWithinRoot(this.remoteRoot, fileURLToPath(uri)),
    );
    const result = await this.runScript(STATS_SCRIPT, paths);
    if (result.code !== 0) return {};
    const byPath = new Map(fileUris.map((uri) => [fileURLToPath(uri), uri]));
    const stats: FileStatsMap = {};
    for (const line of result.stdout.split("\n")) {
      if (!line) continue;
      const [filePath, , size, mtime] = line.split("\t");
      const uri = filePath ? byPath.get(filePath) : undefined;
      if (!uri) continue;
      stats[uri] = {
        size: Number(size) || 0,
        lastModified: (Number(mtime) || 0) * 1000,
      };
    }
    return stats;
  }

  async listDir(dir: string): Promise<[string, FileType][]> {
    const target = ensureRemotePathWithinRoot(
      this.remoteRoot,
      fileURLToPath(dir),
    );
    const result = await this.runScript(LIST_DIR_SCRIPT, [target]);
    if (result.code === 3) {
      throw new Error(`Directory does not exist: ${target}`);
    }
    if (result.code !== 0) {
      throw new Error(
        `Could not list ${target} over SSH: ${result.stderr.trim() || `exit code ${result.code}`}`,
      );
    }
    const entries: [string, FileType][] = [];
    for (const line of result.stdout.split("\n")) {
      if (!line) continue;
      const [name, kind] = line.split("\t");
      if (!name || !kind) continue;
      entries.push([name, fileTypeFor(kind)]);
    }
    return entries;
  }

  async globFiles(
    pattern: string,
    options: { baseDir?: string; maxResults?: number } = {},
  ): Promise<string[]> {
    const base = ensureRemotePathWithinRoot(
      this.remoteRoot,
      options.baseDir ?? this.remoteRoot,
    );
    const limit = options.maxResults ?? this.defaultMaxResults;
    const result = await this.runScript(GLOB_SCRIPT, [
      base,
      pattern,
      String(Math.max(limit * 4, 100)),
    ]);
    if (result.code === 3) {
      throw new Error(`Path does not exist: ${base}`);
    }
    const rows = result.stdout
      .split("\n")
      .map((line) => line.replace(/^\.\//, "").replace(/\r$/, ""))
      .filter(Boolean)
      .filter((rel) => matchesRemoteGlob(rel, pattern) || !pattern);
    const unique = [...new Set(rows)].sort();
    return unique.slice(0, limit).map((rel) => path.posix.join(base, rel));
  }

  async searchText(
    pattern: string,
    options: {
      baseDir?: string;
      filePattern?: string;
      maxResults?: number;
    } = {},
  ): Promise<string> {
    const base = ensureRemotePathWithinRoot(
      this.remoteRoot,
      options.baseDir ?? this.remoteRoot,
    );
    const limit = options.maxResults ?? this.defaultMaxResults;
    const result = await this.runScript(SEARCH_SCRIPT, [
      base,
      pattern,
      String(limit),
      options.filePattern ?? "",
    ]);
    if (result.code === 3) {
      throw new Error(`Path does not exist: ${base}`);
    }
    return result.stdout
      .split("\n")
      .map((line) => line.replace(/^\.\//, "").replace(/\r$/, ""))
      .filter(Boolean)
      .join("\n");
  }

  async getFileResults(
    pattern: string,
    maxResults?: number,
  ): Promise<string[]> {
    return this.globFiles(pattern, { maxResults });
  }

  async getSearchResults(query: string, maxResults?: number): Promise<string> {
    return this.searchText(query, { maxResults });
  }

  async getWorkspaceDirs(): Promise<string[]> {
    return [pathToFileURL(this.remoteRoot).toString()];
  }

  async isWorkspaceRemote(): Promise<boolean> {
    return true;
  }

  getIdeInfo(): Promise<IdeInfo> {
    return Promise.resolve({
      ideType: "cli",
      name: "ssh",
      version: "0.1",
      remoteName: this.master.destination,
      extensionVersion: "na",
      isPrerelease: false,
    });
  }
}
