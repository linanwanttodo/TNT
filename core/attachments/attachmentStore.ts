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
  const cleaned = ext.toLowerCase().replace(/^\./, "").replace(/[^a-z0-9]/g, "");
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

function assertWithinLimit(
  size: number,
  kind: "image" | "file",
): void {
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

  return {
    kind,
    ref: hash,
    mime,
    size: data.length,
    ...(opts.name ? { name: opts.name } : {}),
  };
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

export function attachmentFilePath(ref: AttachmentRef): string | null {
  if (ref.path) {
    return ref.path;
  }
  if (ref.ref) {
    return locateByHash(ref.ref);
  }
  return null;
}

export function readAttachment(ref: AttachmentRef): Buffer | null {
  const candidates: string[] = [];
  if (ref.path) {
    candidates.push(ref.path);
  }
  if (ref.ref) {
    const located = locateByHash(ref.ref);
    if (located && !candidates.includes(located)) {
      candidates.push(located);
    }
  }
  for (const candidate of candidates) {
    try {
      return fs.readFileSync(candidate);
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
