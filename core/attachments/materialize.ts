import type {
  AttachmentRef,
  ChatHistoryItem,
  ChatMessage,
  MessagePart,
} from "../index.js";

import { attachmentUri, parseAttachmentUri } from "./attachmentRef.js";

/**
 * Bridges between stored references and what each consumer needs:
 * - materializeMessages: refs -> sendable content right before sending.
 * - externalizeHistoryAttachments: inline base64 -> refs before persisting.
 * - rehydrateEditorStateAttachments: editor-state URIs -> data URLs on load
 *   so the editor can render thumbnails again.
 *
 * Following pi, attachments are referenced by path by default: the model
 * reads the file itself with its Read tool (which returns image content
 * for png/jpg/webp/gif up to 3 MB), so requests stay small and the image
 * is only paid for when the model actually looks at it. Base64 is inlined
 * only as a fallback: when the caller says there is no Read tool
 * (inlineImages), or when an image exceeds the Read tool's 3 MB inline
 * cap and inlining is the only way the model can see it.
 *
 * This module is browser-safe (the GUI bundle reaches it via
 * messageConversion / llm): it never imports fs/crypto. The node-only
 * attachmentStore registers itself as the backend below when imported;
 * node entry points that send or persist messages (llm/index,
 * util/history) import it for that side effect. Without a backend (GUI),
 * path references still render, hash references degrade to placeholders,
 * and externalize leaves content inline — the host does the real work.
 *
 * Missing attachment bytes always degrade to a placeholder / untouched URI,
 * never an exception: a pruned or moved file must not break a conversation.
 */

/** Mirrors the CLI Read tool's inline image cap (readFile.ts). */
export const READ_TOOL_INLINE_IMAGE_LIMIT_BYTES = 3 * 1024 * 1024;

export interface AttachmentStoreBackend {
  /** Absolute path of the stored/referenced file, or null if missing. */
  filePathIfExists(ref: AttachmentRef): string | null;
  /** File bytes as a data URL (mime from ref or file extension), or null. */
  readAsDataUrl(ref: AttachmentRef): string | null;
  /** Store a data URL, returning its ref; null if not a data URL. */
  putDataUrl(dataUrl: string): AttachmentRef | null;
}

let backend: AttachmentStoreBackend | null = null;

export function setAttachmentStoreBackend(
  next: AttachmentStoreBackend | null,
): void {
  backend = next;
}

function formatSize(bytes: number): string {
  if (bytes < 1024) {
    return `${bytes} B`;
  }
  if (bytes < 1024 * 1024) {
    return `${(bytes / 1024).toFixed(1)} KB`;
  }
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

function basename(filePath: string): string {
  return filePath.split(/[\\/]/).pop() ?? filePath;
}

function displayName(ref: AttachmentRef): string {
  return (
    ref.name ??
    (ref.path ? basename(ref.path) : undefined) ??
    ref.ref ??
    "attachment"
  );
}

/**
 * Resolve a ref to a path for display/reference. With a backend the file
 * must exist; without one (browser) a path ref is trusted as-is and a hash
 * ref cannot be located.
 */
function resolveFilePath(ref: AttachmentRef): string | null {
  if (backend) {
    return backend.filePathIfExists(ref);
  }
  return ref.path ?? null;
}

function materializePart(
  part: MessagePart,
  inlineImages: boolean,
): MessagePart {
  if (part.type !== "attachment") {
    return part;
  }
  const ref = part.attachment;

  if (ref.kind === "image") {
    // Inline only when asked (no Read tool) or when the image is too big
    // for the Read tool to return inline (>3 MB); otherwise reference the
    // path and let the model decide whether to look at it.
    const shouldInline =
      inlineImages || ref.size > READ_TOOL_INLINE_IMAGE_LIMIT_BYTES;
    if (shouldInline) {
      const dataUrl = backend?.readAsDataUrl(ref) ?? null;
      if (!dataUrl) {
        return {
          type: "text",
          text: `[Image attachment unavailable: ${displayName(ref)}]`,
        };
      }
      return { type: "imageUrl", imageUrl: { url: dataUrl } };
    }
    const filePath = resolveFilePath(ref);
    if (!filePath) {
      return {
        type: "text",
        text: `[Image attachment unavailable: ${displayName(ref)}]`,
      };
    }
    return { type: "text", text: `[Image: ${filePath}]` };
  }

  const filePath = resolveFilePath(ref);
  if (!filePath) {
    return {
      type: "text",
      text: `[File attachment unavailable: ${displayName(ref)}]`,
    };
  }
  const name = displayName(ref);
  return {
    type: "text",
    text:
      name && name !== basename(filePath)
        ? `[File: ${name} (${filePath}, ${formatSize(ref.size)})]`
        : `[File: ${filePath}]`,
  };
}

function messageHasAttachment(message: ChatMessage): boolean {
  return (
    Array.isArray(message.content) &&
    message.content.some((part) => part.type === "attachment")
  );
}

/**
 * Replace attachment parts with sendable content. By default images and
 * files become path references (`[Image: /abs/path]`, `[File: /abs/path]`)
 * for the model to Read; pass inlineImages when no Read tool is available
 * to inline images as base64 data URLs instead. Images over the Read
 * tool's 3 MB cap inline automatically in both modes. Missing files
 * degrade to placeholder text. Returns the input array untouched (same
 * reference) when nothing needs materializing.
 */
/**
 * Whether images must inline as base64 for this request: only when the
 * model can see images and no Read tool is offered for it to open the
 * path reference with. Every conversion path that materializes
 * attachments takes this decision from the caller instead of assuming
 * a Read tool exists.
 */
export function shouldInlineImages(
  tools: readonly unknown[] | undefined,
  supportsImages: boolean,
): boolean {
  if (!supportsImages) {
    return false;
  }
  const hasReadTool = (tools ?? []).some((tool) => {
    const record = tool as {
      name?: unknown;
      function?: { name?: unknown };
    };
    const name = record.function?.name ?? record.name;
    return name === "Read" || name === "read" || name === "read_file";
  });
  return !hasReadTool;
}

export function materializeMessages(
  messages: ChatMessage[],
  opts?: { inlineImages?: boolean },
): ChatMessage[] {
  if (!messages.some(messageHasAttachment)) {
    return messages;
  }
  const inlineImages = opts?.inlineImages ?? false;
  return messages.map((message) => {
    if (!messageHasAttachment(message)) {
      return message;
    }
    const content = (message.content as MessagePart[]).map((part) =>
      materializePart(part, inlineImages),
    );
    return { ...message, content } as ChatMessage;
  });
}

function deepClone<T>(value: T): T {
  if (Array.isArray(value)) {
    return value.map((item) => deepClone(item)) as T;
  }
  if (value && typeof value === "object") {
    const out: Record<string, unknown> = {};
    for (const [key, item] of Object.entries(value)) {
      out[key] = deepClone(item);
    }
    return out as T;
  }
  return value;
}

/** Walk an editor-state tree, rewriting image node srcs via `rewrite`. */
function rewriteEditorImageSrcs(
  node: unknown,
  rewrite: (src: string) => string,
): void {
  if (!node || typeof node !== "object") {
    return;
  }
  if (Array.isArray(node)) {
    for (const item of node) {
      rewriteEditorImageSrcs(item, rewrite);
    }
    return;
  }
  const record = node as Record<string, unknown>;
  const attrs = record.attrs as Record<string, unknown> | undefined;
  if (record.type === "image" && attrs && typeof attrs.src === "string") {
    attrs.src = rewrite(attrs.src);
  }
  for (const item of Object.values(record)) {
    rewriteEditorImageSrcs(item, rewrite);
  }
}

/**
 * Copy of the history with inline base64 images moved into the attachment
 * store: message imageUrl data URLs become attachment parts, editor-state
 * image srcs become tnt-attachment:// URIs. The input is not modified.
 * A part that cannot be stored (e.g. over the size limit, or no backend
 * in the browser) is left inline.
 */
export function externalizeHistoryAttachments(
  history: ChatHistoryItem[],
): ChatHistoryItem[] {
  const copy = deepClone(history);
  if (!backend) {
    return copy;
  }
  const store = backend;
  for (const item of copy) {
    const content = item.message?.content;
    if (Array.isArray(content)) {
      item.message.content = content.map((part): MessagePart => {
        if (
          part.type !== "imageUrl" ||
          !part.imageUrl.url.startsWith("data:")
        ) {
          return part;
        }
        try {
          const ref = store.putDataUrl(part.imageUrl.url);
          return ref ? { type: "attachment", attachment: ref } : part;
        } catch (e) {
          console.warn(
            `Failed to externalize image attachment, keeping it inline: ${e}`,
          );
          return part;
        }
      });
    }
    if (item.editorState) {
      rewriteEditorImageSrcs(item.editorState, (src) => {
        if (!src.startsWith("data:")) {
          return src;
        }
        try {
          const ref = store.putDataUrl(src);
          return ref?.ref ? attachmentUri(ref.ref) : src;
        } catch (e) {
          console.warn(
            `Failed to externalize editor image, keeping it inline: ${e}`,
          );
          return src;
        }
      });
    }
  }
  return copy;
}

/**
 * Copy of the history with editor-state tnt-attachment:// image srcs turned
 * back into data URLs for rendering. Missing files (or no backend) keep
 * their URI. Message parts are left as references (materialized at send
 * time).
 */
export function rehydrateEditorStateAttachments(
  history: ChatHistoryItem[],
): ChatHistoryItem[] {
  const copy = deepClone(history);
  if (!backend) {
    return copy;
  }
  const store = backend;
  for (const item of copy) {
    if (!item.editorState) {
      continue;
    }
    rewriteEditorImageSrcs(item.editorState, (src) => {
      const hash = parseAttachmentUri(src);
      if (!hash) {
        return src;
      }
      const dataUrl = store.readAsDataUrl({
        kind: "image",
        ref: hash,
        mime: "",
        size: 0,
      });
      return dataUrl ?? src;
    });
  }
  return copy;
}
