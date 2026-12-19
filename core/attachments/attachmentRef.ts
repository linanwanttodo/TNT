/**
 * Pure, browser-safe attachment helpers: URIs, reference collection and
 * mime lookup. No fs/crypto here — the GUI bundle reaches this module (via
 * materialize/messageConversion), while the node-only store lives in
 * attachmentStore.ts and registers itself as materialize's backend.
 */

const HASH_RE = /^[a-f0-9]{64}$/;
const URI_SCHEME = "tnt-attachment://";

export function isAttachmentHash(value: string): boolean {
  return HASH_RE.test(value);
}

export function attachmentUri(hash: string): string {
  return `${URI_SCHEME}${hash}`;
}

export function parseAttachmentUri(uri: string): string | null {
  if (typeof uri !== "string" || !uri.startsWith(URI_SCHEME)) {
    return null;
  }
  const hash = uri.slice(URI_SCHEME.length).trim();
  return HASH_RE.test(hash) ? hash : null;
}

/**
 * Deep-walk arbitrary JSON (session history, editor state, ...) collecting
 * every attachment hash it references, so prune never deletes live content.
 */
export function collectAttachmentRefs(value: unknown): Set<string> {
  const found = new Set<string>();
  const seen = new Set<unknown>();
  const uriRe = /tnt-attachment:\/\/([a-f0-9]{64})/g;

  const walk = (node: unknown): void => {
    if (typeof node === "string") {
      for (const match of node.matchAll(uriRe)) {
        found.add(match[1]);
      }
      return;
    }
    if (!node || typeof node !== "object" || seen.has(node)) {
      return;
    }
    seen.add(node);
    if (Array.isArray(node)) {
      for (const item of node) {
        walk(item);
      }
      return;
    }
    const record = node as Record<string, unknown>;
    const attachment = record.attachment;
    if (attachment && typeof attachment === "object") {
      const ref = (attachment as Record<string, unknown>).ref;
      if (typeof ref === "string" && HASH_RE.test(ref)) {
        found.add(ref);
      }
    }
    for (const item of Object.values(record)) {
      walk(item);
    }
  };

  walk(value);
  return found;
}

const EXT_TO_MIME: Record<string, string> = {
  png: "image/png",
  jpg: "image/jpeg",
  jpeg: "image/jpeg",
  gif: "image/gif",
  webp: "image/webp",
  bmp: "image/bmp",
  svg: "image/svg+xml",
  tiff: "image/tiff",
  tif: "image/tiff",
  avif: "image/avif",
  heic: "image/heic",
  heif: "image/heif",
  pdf: "application/pdf",
  json: "application/json",
  zip: "application/zip",
  gz: "application/gzip",
  txt: "text/plain",
  md: "text/markdown",
  csv: "text/csv",
  html: "text/html",
  htm: "text/html",
  wav: "audio/wav",
  mp3: "audio/mpeg",
  ogg: "audio/ogg",
  mp4: "video/mp4",
  webm: "video/webm",
  ts: "text/typescript",
  tsx: "text/typescript",
  js: "text/javascript",
  jsx: "text/javascript",
  py: "text/x-python",
  rs: "text/rust",
  go: "text/x-go",
  java: "text/x-java",
  c: "text/x-c",
  h: "text/x-c",
  cpp: "text/x-c++",
  sh: "application/x-sh",
  yaml: "application/yaml",
  yml: "application/yaml",
  toml: "application/toml",
  xml: "application/xml",
};

export function mimeForExtension(ext: string): string {
  return (
    EXT_TO_MIME[ext.toLowerCase().replace(/^\./, "")] ??
    "application/octet-stream"
  );
}
