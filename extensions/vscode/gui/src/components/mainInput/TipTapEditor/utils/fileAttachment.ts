import { IIdeMessenger } from "../../../../context/IdeMessenger";
import {
  AttachmentRef,
  formatBytes,
  requestAttachmentReferencePath,
} from "../../../../util/attachments";
import { handleImageFile, isSupportedImageFile } from "./imageUtils";

export interface FileAttachmentHandlers {
  /** Insert a downsized image (data URL) into the editor. */
  insertImage: (dataUrl: string) => void;
  /** Insert an attachment chip referencing the given attachment. */
  insertAttachment: (attachment: AttachmentRef) => void;
}

export type FileAttachmentResult =
  | "image-inserted"
  | "attachment-inserted"
  | "rejected";

/**
 * Electron/VS Code may expose a filesystem path on dropped File objects;
 * the plain webview File API does not. Returns undefined when unavailable.
 */
export function filePathOf(file: File): string | undefined {
  const path = (file as File & { path?: unknown }).path;
  return typeof path === "string" && path.length > 0 ? path : undefined;
}

/**
 * Handle a dropped / pasted / picked file:
 * - supported image -> existing downscale-to-data-URL flow (only when the
 *   model supports images; otherwise an explicit toast);
 * - other file with a filesystem path -> host `attachments/referencePath`
 *   exchanges it for an attachment reference (reference only, no copy) and
 *   an attachment chip is inserted;
 * - other file without a path -> explicit toast; we do not pretend the
 *   file was attached. Suggest @-referencing the file instead.
 */
export async function handleFileAttachment(
  ideMessenger: IIdeMessenger,
  file: File,
  options: { modelSupportsImages: boolean },
  handlers: FileAttachmentHandlers,
): Promise<FileAttachmentResult> {
  if (isSupportedImageFile(file)) {
    if (!options.modelSupportsImages) {
      ideMessenger.post("showToast", [
        "error",
        `The current model does not support images, so "${file.name}" was not attached.`,
      ]);
      return "rejected";
    }
    const result = await handleImageFile(ideMessenger, file);
    if (!result) {
      return "rejected";
    }
    handlers.insertImage(result[1]);
    return "image-inserted";
  }

  const path = filePathOf(file);
  if (!path) {
    const reason = file.type.startsWith("image/")
      ? `unsupported image format "${file.type}" (supported: JPG, PNG, GIF, SVG, WebP), and dropped files do not expose a filesystem path here`
      : "dropped files do not expose a filesystem path here, and only images can be attached directly";
    ideMessenger.post("showToast", [
      "error",
      `Cannot attach "${file.name}" (${formatBytes(file.size) || "unknown size"}): ${reason}. Use @ to reference the file instead.`,
    ]);
    return "rejected";
  }

  try {
    const attachment = await requestAttachmentReferencePath(
      ideMessenger,
      path,
    );
    handlers.insertAttachment(attachment);
    return "attachment-inserted";
  } catch (error) {
    ideMessenger.post("showToast", [
      "error",
      `Could not attach "${file.name}": ${
        error instanceof Error ? error.message : String(error)
      }`,
    ]);
    return "rejected";
  }
}
