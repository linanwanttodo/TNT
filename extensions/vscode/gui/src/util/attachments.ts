import type { AttachmentMessagePart, AttachmentRef, MessagePart } from "core";
import type { IIdeMessenger } from "../context/IdeMessenger";

export type { AttachmentMessagePart, AttachmentRef };

export const ATTACHMENT_URI_PREFIX = "tnt-attachment://";

/** Host protocol messages (see core/protocol/ideWebview.ts addition needed). */
export interface AttachmentsReferencePathRequest {
  path: string;
}
export interface AttachmentsReferencePathResponse {
  attachment: AttachmentRef;
}
export interface AttachmentsReadRequest {
  ref?: string;
  path?: string;
  mime?: string;
}
export interface AttachmentsReadResponse {
  dataUrl: string;
}

export function isAttachmentPart(part: unknown): part is AttachmentMessagePart {
  return (
    typeof part === "object" &&
    part !== null &&
    (part as { type?: unknown }).type === "attachment" &&
    typeof (part as { attachment?: unknown }).attachment === "object" &&
    (part as { attachment?: unknown }).attachment !== null
  );
}

export function formatBytes(bytes: number | undefined): string {
  if (!bytes || bytes <= 0 || !Number.isFinite(bytes)) {
    return "";
  }
  if (bytes < 1024) {
    return `${bytes} B`;
  }
  if (bytes < 1024 * 1024) {
    return `${(bytes / 1024).toFixed(1)} KB`;
  }
  return `${(bytes / 1024 / 1024).toFixed(1)} MB`;
}

function basename(path: string): string {
  const parts = path.split(/[\\/]/);
  return parts[parts.length - 1] || path;
}

/** Human-readable placeholder, e.g. "[Image: shot.png · 120.0 KB]". */
export function attachmentPlaceholderLabel(attachment: AttachmentRef): string {
  const name =
    attachment.name ??
    (attachment.path ? basename(attachment.path) : undefined) ??
    (attachment.ref ? attachment.ref.slice(0, 12) : "attachment");
  const size = formatBytes(attachment.size);
  const kindLabel = attachment.kind === "image" ? "Image" : "File";
  return size ? `[${kindLabel}: ${name} · ${size}]` : `[${kindLabel}: ${name}]`;
}

const IMAGE_MIME_BY_EXT: Record<string, string> = {
  png: "image/png",
  jpg: "image/jpeg",
  jpeg: "image/jpeg",
  gif: "image/gif",
  webp: "image/webp",
  svg: "image/svg+xml",
  bmp: "image/bmp",
  avif: "image/avif",
};

/**
 * Parse a `tnt-attachment://<hash>` editor image src (produced when core
 * externalizes editorState on save) back into an attachment reference, so
 * re-sending an edited old message emits an attachment part instead of an
 * imageUrl part pointing at a non-URL.
 */
export function attachmentRefFromUri(uri: string): AttachmentRef | undefined {
  if (!uri.startsWith(ATTACHMENT_URI_PREFIX)) {
    return undefined;
  }
  let ref: string;
  try {
    ref = decodeURIComponent(uri.slice(ATTACHMENT_URI_PREFIX.length));
  } catch {
    return undefined;
  }
  if (!ref) {
    return undefined;
  }
  const ext = ref.split(".").pop()?.toLowerCase() ?? "";
  return {
    kind: "image",
    ref,
    // GUI-produced images are downsized to JPEG before externalizing; if the
    // ref carries an extension, prefer that. Core resolves the real mime
    // from the store by ref.
    mime: IMAGE_MIME_BY_EXT[ext] ?? "image/jpeg",
    size: 0,
  };
}

export function attachmentUriForRef(ref: string): string {
  return `${ATTACHMENT_URI_PREFIX}${encodeURIComponent(ref)}`;
}

/**
 * Text parts only. Unlike core stripImages (which inlines
 * "[Image: name]"/"[File: name]" placeholders for attachment parts), this
 * leaves attachment rendering to MessageAttachmentParts so placeholders are
 * not duplicated next to thumbnails/chips.
 */
export function messageTextOnly(
  content: string | MessagePart[] | undefined,
): string {
  if (typeof content === "string") {
    return content;
  }
  if (!Array.isArray(content)) {
    return "";
  }
  return content
    .filter((part) => part?.type === "text")
    .map((part) => (part as { text: string }).text)
    .join("\n");
}

/** Non-text parts (imageUrl / attachment / audio) of a message content. */
export function nonTextParts(
  content: string | MessagePart[] | undefined,
): MessagePart[] {
  if (!Array.isArray(content)) {
    return [];
  }
  return content.filter((part) => part && part.type !== "text");
}

/**
 * Host requests for the attachment protocol (core/protocol/ideWebview.ts).
 * The generic helper keeps one cast because IIdeMessenger.request is keyed
 * by the full protocol union.
 */
async function requestHost<TReq, TRes>(
  ideMessenger: IIdeMessenger,
  messageType: string,
  data: TReq,
): Promise<TRes> {
  const result = await (ideMessenger as any).request(messageType, data);
  if (result?.status === "error") {
    throw new Error(result.error ?? `Request failed: ${messageType}`);
  }
  return result?.content as TRes;
}

export async function requestAttachmentReferencePath(
  ideMessenger: IIdeMessenger,
  path: string,
): Promise<AttachmentRef> {
  const response = await requestHost<
    AttachmentsReferencePathRequest,
    AttachmentsReferencePathResponse
  >(ideMessenger, "attachments/referencePath", { path });
  if (!response?.attachment) {
    throw new Error("Host did not return an attachment reference.");
  }
  return response.attachment;
}

export async function requestAttachmentDataUrl(
  ideMessenger: IIdeMessenger,
  attachment: AttachmentRef,
): Promise<string | undefined> {
  if (!attachment.ref && !attachment.path) {
    return undefined;
  }
  const response = await requestHost<
    AttachmentsReadRequest,
    AttachmentsReadResponse
  >(ideMessenger, "attachments/read", {
    ref: attachment.ref,
    path: attachment.path,
    mime: attachment.mime,
  });
  return response?.dataUrl;
}
