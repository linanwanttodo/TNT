import { putAttachment } from "core/attachments/attachmentStore.js";
import type { MessageContent } from "core/index.js";
import type { ToolImage, ToolRunResult } from "core/tools/types.js";
import { TntError, TntErrorReason } from "core/util/errors.js";

/** A single observation is a perception step, not a photo album. */
const MAX_IMAGES = 4;
const MAX_IMAGE_BYTES = 8 * 1024 * 1024;

export interface NormalizedToolResult {
  content: string;
  images: ToolImage[];
}

/**
 * Old tools return a string and must keep working unchanged. A tool that
 * returns images is normalized here so every downstream consumer - the spill
 * check, the post-tool hook, the result text - reads text, while the host is
 * the only one that has to know about the attachments.
 */
export function normalizeToolResult(
  result: ToolRunResult,
): NormalizedToolResult {
  if (typeof result === "string") {
    return { content: result, images: [] };
  }
  if (
    !result ||
    typeof result !== "object" ||
    typeof result.content !== "string"
  ) {
    throw new TntError(
      TntErrorReason.Unspecified,
      "A tool result must be a string or an object with string content.",
    );
  }
  const images = result.images ?? [];
  if (!Array.isArray(images)) {
    throw new TntError(
      TntErrorReason.Unspecified,
      "A tool result's images must be an array.",
    );
  }
  // Over-limit images are dropped with an explicit note in the result
  // text, not by throwing the whole tool result away (which lost the
  // text too) and not silently (the model then reasoned as if it had
  // seen an image it never received).
  const notes: string[] = [];
  const kept: ToolImage[] = [];
  for (const image of images) {
    if (
      typeof image?.mimeType !== "string" ||
      !image.mimeType.startsWith("image/") ||
      typeof image.data !== "string" ||
      image.data.trim() === ""
    ) {
      throw new TntError(
        TntErrorReason.Unspecified,
        "Every tool image needs an image/* mime type and base64 data.",
      );
    }
    const bytes = (image.data.length * 3) / 4;
    if (bytes > MAX_IMAGE_BYTES) {
      notes.push(
        `[A tool image (${(bytes / (1024 * 1024)).toFixed(1)} MB) exceeded the ${MAX_IMAGE_BYTES / (1024 * 1024)} MB limit and was omitted; you did not see it. Ask for a smaller or cropped image if it matters.]`,
      );
      continue;
    }
    if (kept.length >= MAX_IMAGES) {
      notes.push(
        `[Tool returned more than ${MAX_IMAGES} images; only the first ${MAX_IMAGES} are shown and the rest were omitted.]`,
      );
      break;
    }
    kept.push(image);
  }
  return {
    content: notes.length
      ? `${result.content}\n${notes.join("\n")}`
      : result.content,
    images: kept,
  };
}

/**
 * Images travel as a user message rather than as tool-result content: the
 * provider that accepts images inside a tool result and the one that does not
 * would otherwise need two host paths, and only the user role is read as
 * image input by every adapter.
 */
export function imageObservationContent(
  toolName: string,
  images: ToolImage[],
): MessageContent {
  if (images.length === 0) {
    return "";
  }
  const noun = images.length === 1 ? "image" : "images";
  return [
    {
      type: "text",
      text: `${images.length} ${noun} from ${toolName}.`,
    },
    // Bytes go to the attachment store; the session keeps only the
    // reference. Inlining base64 here was the transcript-bloat source.
    ...images.map((image) => ({
      type: "attachment" as const,
      attachment: putAttachment(Buffer.from(image.data, "base64"), {
        mime: image.mimeType,
      }),
    })),
  ];
}
