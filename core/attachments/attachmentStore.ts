// Namespace imports for node builtins only: if this module is ever pulled
// into the GUI browser bundle, rollup sees an external namespace rather
// than failing on named exports (createHash) that the browser stub lacks.
// The backend registration below is likewise guarded on the builtins
// actually existing, so in a browser this module is inert.
import * as crypto from "crypto";
import * as fs from "fs";
import * as os from "os";
import * as path from "path";

import type { AttachmentRef } from "../index.js";

import {
  attachmentUri,
  collectAttachmentRefs,
  isAttachmentHash,
  mimeForExtension,
  parseAttachmentUri,
} from "./attachmentRef.js";
import { setAttachmentStoreBackend } from "./materialize.js";

export {
  attachmentUri,
  collectAttachmentRefs,
  mimeForExtension,
  parseAttachmentUri,
};

/**
 * Content-addressed attachment store.
 *
 * Pasted images/files used to travel inside the session JSON as base64,
 * inflating every save and every history read. Instead the bytes live once
 * under ~/.tnt/attachments/<first 2 hex chars of sha256>/<sha256>.<ext> and
 * messages carry only an AttachmentRef. Identical content dedupes to one
 * file regardless of how many sessions reference it.
 *
 * This module deliberately does not import util/paths: that module pulls in
 * config loading and freezes TNT_GLOBAL_DIR at import time, while the store
 * must honour TNT_ATTACHMENTS_DIR / TNT_GLOBAL_DIR dynamically (tests point
 * them at temp dirs). The resolution rules mirror util/paths.
 */

export const MAX_IMAGE_ATTACHMENT_BYTES = 10 * 1024 * 1024;
export const MAX_FILE_ATTACHMENT_BYTES = 25 * 1024 * 1024;

export class AttachmentTooLargeError extends Error {
  readonly size: number;
  readonly limit: number;
  readonly kind: "image" | "file";

  constructor(size: number, limit: number, kind: "image" | "file") {
    const label = kind === "image" ? "Image" : "File";
    super(
      `${label} attachment is too large: ${(size / (1024 * 1024)).toFixed(1)} MB ` +
        `exceeds the ${Math.round(limit / (1024 * 1024))} MB limit.`,
    );
    this.name = "AttachmentTooLargeError";
    this.size = size;
    this.limit = limit;
    this.kind = kind;
  }
}

const MIME_TO_EXT: Record<string, string> = {
  "image/png": "png",
  "image/jpeg": "jpg",
  "image/gif": "gif",
  "image/webp": "webp",
  "image/bmp": "bmp",
  "image/svg+xml": "svg",
  "image/tiff": "tiff",
  "image/avif": "avif",
  "image/heic": "heic",
  "image/heif": "heif",
  "application/pdf": "pdf",
  "application/json": "json",
  "application/zip": "zip",
  "application/gzip": "gz",
  "application/octet-stream": "bin",
  "text/plain": "txt",
  "text/markdown": "md",
  "text/csv": "csv",
  "text/html": "html",
  "audio/wav": "wav",
  "audio/x-wav": "wav",
  "audio/mpeg": "mp3",
  "audio/ogg": "ogg",
  "video/mp4": "mp4",
  "video/webm": "webm",
};

function sanitizeExt(ext: string | undefined): string | undefined {
  if (!ext) {
    return undefined;
  }
  const cleaned = ext
    .toLowerCase()
    .replace(/^\./, "")
    .replace(/[^a-z0-9]/g, "");
  return cleaned.length > 0 && cleaned.length <= 10 ? cleaned : undefined;
}

function extFor(mime: string, name?: string): string {
  const fromMime = MIME_TO_EXT[mime.toLowerCase()];
  if (fromMime) {
    return fromMime;
  }
  if (name) {
    const fromName = sanitizeExt(path.extname(name));
    if (fromName) {
      return fromName;
    }
  }
  // e.g. application/vnd.foo-bar -> keep a readable tail if it is safe.
  const subtype = sanitizeExt(mime.split("/")[1]?.split("+")[0]);
  return subtype ?? "bin";
}

function kindForMime(mime: string): "image" | "file" {
  return mime.toLowerCase().startsWith("image/") ? "image" : "file";
}

function limitFor(kind: "image" | "file"): number {
  return kind === "image"
    ? MAX_IMAGE_ATTACHMENT_BYTES
    : MAX_FILE_ATTACHMENT_BYTES;
}

function assertWithinLimit(size: number, kind: "image" | "file"): void {
  const limit = limitFor(kind);
  if (size > limit) {
    throw new AttachmentTooLargeError(size, limit, kind);
  }
}

export function getAttachmentsRoot(): string {
  const override = process.env.TNT_ATTACHMENTS_DIR;
  if (override) {
    return path.isAbsolute(override)
      ? override
      : path.resolve(process.cwd(), override);
  }
  const globalDir = process.env.TNT_GLOBAL_DIR;
  const base = globalDir
    ? path.isAbsolute(globalDir)
      ? globalDir
      : path.resolve(process.cwd(), globalDir)
    : path.join(os.homedir(), ".tnt");
  return path.join(base, "attachments");
}

function shardDir(root: string, hash: string): string {
  return path.join(root, hash.slice(0, 2));
}

/**
 * Locate the stored file for a hash. The ref carries no extension, so scan
 * the (small) shard directory for "<hash>.<ext>".
 */
function locateByHash(hash: string): string | null {
  if (!isAttachmentHash(hash)) {
    return null;
  }
  const dir = shardDir(getAttachmentsRoot(), hash);
  let entries: string[];
  try {
    entries = fs.readdirSync(dir);
  } catch {
    return null;
  }
  const prefix = `${hash}.`;
  const match = entries.find(
    (entry) => entry.startsWith(prefix) && !entry.endsWith(".tmp"),
  );
  return match ? path.join(dir, match) : null;
}

function ensurePrivateDir(dir: string): void {
  fs.mkdirSync(dir, { recursive: true, mode: 0o700 });
  if (process.platform !== "win32") {
    try {
      fs.chmodSync(dir, 0o700);
    } catch {
      // Best effort: a pre-existing dir owned by the user is fine as-is.
    }
  }
}

export function putAttachment(
  data: Buffer,
  opts: { mime: string; name?: string; kind?: "image" | "file" },
): AttachmentRef {
  const mime = opts.mime || "application/octet-stream";
  const kind = opts.kind ?? kindForMime(mime);
  assertWithinLimit(data.length, kind);

  const hash = crypto.createHash("sha256").update(data).digest("hex");
  const root = getAttachmentsRoot();
  const dir = shardDir(root, hash);

  const existing = locateByHash(hash);
  if (existing) {
    // Dedupe: same content already stored (possibly under another ext).
    // Refresh mtime so prune-by-age treats it as recently used.
    try {
      const now = new Date();
      fs.utimesSync(existing, now, now);
    } catch {
      // Non-fatal.
    }
  } else {
    ensurePrivateDir(root);
    ensurePrivateDir(dir);
    const ext = extFor(mime, opts.name);
    const finalPath = path.join(dir, `${hash}.${ext}`);
    const tmpPath = path.join(dir, `.${hash}.${crypto.randomUUID()}.tmp`);
    try {
      fs.writeFileSync(tmpPath, data, { mode: 0o600 });
      fs.renameSync(tmpPath, finalPath);
      if (process.platform !== "win32") {
        fs.chmodSync(finalPath, 0o600);
      }
    } catch (e) {
      try {
        fs.unlinkSync(tmpPath);
      } catch {
        // Already gone.
      }
      // A concurrent writer may have landed the same content first.
      if (!locateByHash(hash)) {
        throw e;
      }
    }
  }

  const ref: AttachmentRef = {
    kind,
    ref: hash,
    mime,
    size: data.length,
    ...(opts.name ? { name: opts.name } : {}),
  };
  // Growth path drives cleanup: throttled inside, so this is a stat of
  // the prune state file on the common path. Never let housekeeping
  // fail the put that triggered it.
  try {
    maybePruneAttachments();
  } catch {
    // Prune is best-effort; the next put retries after the interval.
  }
  return ref;
}

export function putAttachmentDataUrl(
  dataUrl: string,
  opts?: { name?: string },
): AttachmentRef | null {
  if (typeof dataUrl !== "string" || !dataUrl.startsWith("data:")) {
    return null;
  }
  const comma = dataUrl.indexOf(",");
  if (comma < 0) {
    return null;
  }
  const header = dataUrl.slice("data:".length, comma);
  const payload = dataUrl.slice(comma + 1);
  const parts = header.split(";");
  const mime = parts[0] || "text/plain";
  const isBase64 = parts.some((p) => p.trim().toLowerCase() === "base64");
  const data = isBase64
    ? Buffer.from(payload, "base64")
    : Buffer.from(decodeURIComponent(payload), "utf8");
  return putAttachment(data, { mime, name: opts?.name });
}

/**
 * Validate a ref's `path` before anything reads through it. Refs come
 * from session JSON and webview messages, both of which can be crafted:
 * an unchecked path turned readAttachment into an arbitrary-file read
 * (the webview thumbnail endpoint returned any file as a data URL).
 * Rules: absolute, NUL-free, an existing regular file within the size
 * limit for its kind; and when a content hash is present the hash is
 * authoritative — a path outside the store is ignored in its favour.
 */
function validatedRefPath(ref: AttachmentRef): string | null {
  const candidate = ref.path;
  if (
    !candidate ||
    typeof candidate !== "string" ||
    candidate.includes("\0") ||
    !path.isAbsolute(candidate)
  ) {
    return null;
  }
  const resolved = path.resolve(candidate);
  if (ref.ref && isAttachmentHash(ref.ref)) {
    const root = path.resolve(getAttachmentsRoot());
    if (resolved !== root && !resolved.startsWith(root + path.sep)) {
      return null;
    }
  }
  let stat: fs.Stats;
  try {
    stat = fs.statSync(resolved);
  } catch {
    return null;
  }
  if (!stat.isFile() || stat.size > limitFor(ref.kind)) {
    return null;
  }
  return resolved;
}

export function attachmentFilePath(ref: AttachmentRef): string | null {
  if (ref.ref) {
    const located = locateByHash(ref.ref);
    if (located) {
      return located;
    }
  }
  return validatedRefPath(ref);
}

export function readAttachment(ref: AttachmentRef): Buffer | null {
  const candidates: string[] = [];
  if (ref.ref) {
    const located = locateByHash(ref.ref);
    if (located) {
      candidates.push(located);
    }
  }
  const validated = validatedRefPath(ref);
  if (validated && !candidates.includes(validated)) {
    candidates.push(validated);
  }
  const limit = limitFor(ref.kind);
  for (const candidate of candidates) {
    try {
      // Size first, then read: reading a multi-GB file fully into memory
      // just to discover it is over the limit is an OOM surface. A file
      // that grew past the limit since it was referenced is refused
      // (null -> placeholder) rather than loaded.
      const stat = fs.statSync(candidate);
      if (!stat.isFile() || stat.size > limit) {
        continue;
      }
      const data = fs.readFileSync(candidate);
      return data.length <= limit ? data : null;
    } catch {
      // Try the next candidate; missing attachments degrade, never throw.
    }
  }
  return null;
}

/**
 * Reference a file in place (no copy into the store). Used when the user
 * attaches a file that already lives on disk; the model reads it via tools.
 */
export function attachmentRefForPath(filePath: string): AttachmentRef {
  filePath = path.resolve(filePath);
  const stat = fs.statSync(filePath);
  if (!stat.isFile()) {
    throw new Error(`Attachment path is not a file: ${filePath}`);
  }
  const name = path.basename(filePath);
  const mime = mimeForExtension(path.extname(name));
  const kind = kindForMime(mime);
  assertWithinLimit(stat.size, kind);
  return { kind, path: filePath, mime, size: stat.size, name };
}

export function pruneAttachments(opts?: {
  maxAgeDays?: number;
  referenced?: Set<string>;
  now?: number;
}): { removed: number; bytesFreed: number } {
  const maxAgeDays = opts?.maxAgeDays ?? 90;
  const referenced = opts?.referenced ?? new Set<string>();
  const now = opts?.now ?? Date.now();
  const cutoff = now - maxAgeDays * 24 * 60 * 60 * 1000;
  const root = getAttachmentsRoot();

  let removed = 0;
  let bytesFreed = 0;

  let shards: string[];
  try {
    shards = fs.readdirSync(root);
  } catch {
    return { removed, bytesFreed };
  }

  for (const shard of shards) {
    if (!/^[a-f0-9]{2}$/.test(shard)) {
      continue;
    }
    const dir = path.join(root, shard);
    let entries: string[];
    try {
      entries = fs.readdirSync(dir);
    } catch {
      continue;
    }
    for (const entry of entries) {
      const filePath = path.join(dir, entry);
      const isTmp = entry.endsWith(".tmp");
      const hash = entry.split(".")[0].replace(/^\./, "");
      if (!isTmp && !isAttachmentHash(hash)) {
        continue;
      }
      if (!isTmp && referenced.has(hash)) {
        continue;
      }
      let stat: fs.Stats;
      try {
        stat = fs.statSync(filePath);
      } catch {
        continue;
      }
      if (!stat.isFile() || stat.mtimeMs > cutoff) {
        continue;
      }
      try {
        fs.unlinkSync(filePath);
        removed += 1;
        bytesFreed += stat.size;
      } catch {
        // Leave it for the next prune.
      }
    }
    try {
      if (fs.readdirSync(dir).length === 0) {
        fs.rmdirSync(dir);
      }
    } catch {
      // Non-empty or already gone.
    }
  }

  return { removed, bytesFreed };
}

/** How often the automatic prune may run. */
export const ATTACHMENT_PRUNE_INTERVAL_MS = 24 * 60 * 60 * 1000;

function sessionsDirForPrune(): string {
  const globalDir = process.env.TNT_GLOBAL_DIR;
  const base = globalDir
    ? path.isAbsolute(globalDir)
      ? globalDir
      : path.resolve(process.cwd(), globalDir)
    : path.join(os.homedir(), ".tnt");
  return path.join(base, "sessions");
}

/**
 * Hashes still referenced by stored sessions. Session files are scanned
 * as text for 64-hex tokens: that covers attachment parts, editor-state
 * tnt-attachment:// URIs and any future ref shape without parsing every
 * transcript. CLI session directories (transcript + meta) are scanned
 * one level deep as well.
 */
function referencedAttachmentHashes(): Set<string> | null {
  const dir = sessionsDirForPrune();
  let entries: string[];
  try {
    entries = fs.readdirSync(dir);
  } catch {
    return null; // Cannot know what is referenced; do not prune blind.
  }
  const referenced = new Set<string>();
  const scanFile = (filePath: string) => {
    try {
      const stat = fs.statSync(filePath);
      if (!stat.isFile() || stat.size > 64 * 1024 * 1024) {
        return;
      }
      const text = fs.readFileSync(filePath, "utf8");
      for (const match of text.matchAll(/[a-f0-9]{64}/g)) {
        referenced.add(match[0]);
      }
    } catch {
      // Unreadable session file: its refs are unknown, but one bad file
      // must not block pruning forever; age + the rest still protect.
    }
  };
  for (const entry of entries) {
    const full = path.join(dir, entry);
    try {
      const stat = fs.statSync(full);
      if (stat.isFile()) {
        scanFile(full);
      } else if (stat.isDirectory()) {
        for (const child of fs.readdirSync(full)) {
          scanFile(path.join(full, child));
        }
      }
    } catch {
      continue;
    }
  }
  return referenced;
}

/**
 * Automatic prune, throttled to once per interval via a state file in
 * the store root. pruneAttachments previously had no caller at all, so
 * the store only grew. Referenced hashes are collected from session
 * files first; when they cannot be collected, nothing is pruned.
 */
export function maybePruneAttachments(opts?: {
  now?: number;
  intervalMs?: number;
  maxAgeDays?: number;
}): { ran: boolean; removed: number; bytesFreed: number } {
  const now = opts?.now ?? Date.now();
  const intervalMs = opts?.intervalMs ?? ATTACHMENT_PRUNE_INTERVAL_MS;
  const root = getAttachmentsRoot();
  const statePath = path.join(root, ".prune-state.json");
  try {
    const state = JSON.parse(fs.readFileSync(statePath, "utf8")) as {
      lastRunAt?: number;
    };
    if (
      typeof state.lastRunAt === "number" &&
      now - state.lastRunAt < intervalMs
    ) {
      return { ran: false, removed: 0, bytesFreed: 0 };
    }
  } catch {
    // No state yet (or unreadable): due.
  }
  const referenced = referencedAttachmentHashes();
  if (referenced === null) {
    return { ran: false, removed: 0, bytesFreed: 0 };
  }
  const result = pruneAttachments({
    maxAgeDays: opts?.maxAgeDays,
    referenced,
    now,
  });
  try {
    ensurePrivateDir(root);
    fs.writeFileSync(statePath, JSON.stringify({ lastRunAt: now, ...result }), {
      mode: 0o600,
    });
  } catch {
    // State write failure just means the next put retries sooner.
  }
  return { ran: true, ...result };
}

/**
 * Wire this store into materialize's pure logic. Called on import; the
 * guard keeps the module inert if it is ever bundled for the browser,
 * where fs/crypto are empty externals.
 */
export function registerAttachmentStoreBackend(): void {
  if (
    typeof fs.readFileSync !== "function" ||
    typeof crypto.createHash !== "function"
  ) {
    return;
  }
  setAttachmentStoreBackend({
    filePathIfExists(ref) {
      const filePath = attachmentFilePath(ref);
      return filePath && fs.existsSync(filePath) ? filePath : null;
    },
    readAsDataUrl(ref) {
      const data = readAttachment(ref);
      if (!data) {
        return null;
      }
      const filePath = attachmentFilePath(ref);
      const mime =
        ref.mime ||
        (filePath
          ? mimeForExtension(path.extname(filePath))
          : "application/octet-stream");
      return `data:${mime};base64,${data.toString("base64")}`;
    },
    putDataUrl(dataUrl) {
      return putAttachmentDataUrl(dataUrl);
    },
  });
}

registerAttachmentStoreBackend();
