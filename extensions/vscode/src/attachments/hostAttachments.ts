import * as fs from "fs";
import * as path from "path";

import type { AttachmentRef } from "core";

/**
 * Host-side attachment protocol handlers (webview -> extension host):
 *
 *   "attachments/referencePath"  { path }                 -> { attachment }
 *   "attachments/read"           { ref?, path?, mime? }   -> { dataUrl }
 *
 * These message types are not yet in core/protocol's
 * ToIdeFromWebviewProtocol; VsCodeMessenger registers them through the
 * loose channel. Needed core/protocol addition (ideWebview.ts):
 *
 *   "attachments/referencePath": [{ path: string }, { attachment: AttachmentRef }];
 *   "attachments/read": [
 *     { ref?: string; path?: string; mime?: string },
 *     { dataUrl: string },
 *   ];
 *
 * The store functions are injected so this module stays unit-testable
 * without the core attachment store; VsCodeMessenger passes the real
 * core/attachments/attachmentStore implementations.
 */
export interface AttachmentStoreLike {
  attachmentRefForPath: (filePath: string) => AttachmentRef;
  readAttachment: (ref: AttachmentRef) => Buffer | null;
}

export const MAX_REFERENCE_FILE_BYTES = 25 * 1024 * 1024;

export interface ReferencePathRequest {
  path: string;
}
export interface ReferencePathResponse {
  attachment: AttachmentRef;
}
export interface ReadAttachmentRequest {
  ref?: string;
  path?: string;
  mime?: string;
}
export interface ReadAttachmentResponse {
  dataUrl: string;
}

function formatMB(bytes: number): string {
  return `${(bytes / 1024 / 1024).toFixed(1)} MB`;
}

/**
 * Validate and reference a file in place (no copy into the store).
 * Throws with a user-facing message on missing/oversized/non-file paths;
 * the webview surfaces it as a toast.
 */
export function referenceAttachmentPath(
  request: ReferencePathRequest,
  store: AttachmentStoreLike,
): ReferencePathResponse {
  const filePath = request?.path;
  if (!filePath || typeof filePath !== "string") {
    throw new Error("attachments/referencePath requires a file path.");
  }

  let stat: fs.Stats;
  try {
    stat = fs.statSync(filePath);
  } catch {
    throw new Error(`File does not exist: ${filePath}`);
  }
  if (!stat.isFile()) {
    throw new Error(`Attachment path is not a file: ${filePath}`);
  }
  if (stat.size > MAX_REFERENCE_FILE_BYTES) {
    throw new Error(
      `File "${path.basename(filePath)}" is ${formatMB(stat.size)}, which exceeds the 25 MB attachment limit.`,
    );
  }

  // attachmentRefForPath re-validates (including the tighter 10 MB image
  // limit) and only references the file; it does not copy it.
  const attachment = store.attachmentRefForPath(filePath);
  return { attachment };
}

/**
 * Read an attachment (by store ref and/or path) as a data URL, for history
 * image thumbnails in the webview. Throws when the attachment cannot be
 * found; the webview degrades to a placeholder.
 */
export function readAttachmentDataUrl(
  request: ReadAttachmentRequest,
  store: AttachmentStoreLike,
): ReadAttachmentResponse {
  if (!request?.ref && !request?.path) {
    throw new Error("attachments/read requires a ref or a path.");
  }

  const ref: AttachmentRef = {
    kind: request.mime?.startsWith("image/") ? "image" : "file",
    ref: request.ref,
    path: request.path,
    mime: request.mime ?? "application/octet-stream",
    size: 0,
    name: request.path ? path.basename(request.path) : undefined,
  };

  const data = store.readAttachment(ref);
  if (!data) {
    throw new Error(
      `Attachment not found: ${request.ref ?? request.path ?? "unknown"}`,
    );
  }
  if (data.length > MAX_REFERENCE_FILE_BYTES) {
    throw new Error(
      `Attachment is ${formatMB(data.length)}, which exceeds the 25 MB limit.`,
    );
  }

  const mime = request.mime ?? "application/octet-stream";
  return { dataUrl: `data:${mime};base64,${data.toString("base64")}` };
}
