import { IIdeMessenger } from "../../../../context/IdeMessenger";
import { formatBytes } from "../../../../util/attachments";

const IMAGE_RESOLUTION = 1024;

export const MAX_IMAGE_FILE_SIZE_BYTES = 10 * 1024 * 1024;

export const SUPPORTED_IMAGE_TYPES = [
  "image/jpeg",
  "image/jpg",
  "image/png",
  "image/gif",
  "image/svg",
  "image/svg+xml",
  "image/webp",
];

export type ImageFileValidation =
  | { ok: true }
  | { ok: false; reason: "unsupported-type" | "too-large"; message: string };

export function isSupportedImageFile(file: File): boolean {
  return SUPPORTED_IMAGE_TYPES.includes(file.type);
}

export function validateImageFile(file: File): ImageFileValidation {
  if (!isSupportedImageFile(file)) {
    return {
      ok: false,
      reason: "unsupported-type",
      message: `Unsupported image type${file.type ? ` "${file.type}"` : ""} for "${file.name}". Supported formats: JPG, PNG, GIF, SVG, WebP.`,
    };
  }
  if (file.size >= MAX_IMAGE_FILE_SIZE_BYTES) {
    return {
      ok: false,
      reason: "too-large",
      message: `Image "${file.name}" is ${formatBytes(file.size)}, which exceeds the 10 MB limit. Please resize or compress it first.`,
    };
  }
  return { ok: true };
}

export function getDataUrlForFile(
  file: File,
  img: HTMLImageElement,
): string | undefined {
  const targetWidth = IMAGE_RESOLUTION;
  const targetHeight = IMAGE_RESOLUTION;
  const scaleFactor = Math.min(
    targetWidth / img.width,
    targetHeight / img.height,
  );

  const canvas = document.createElement("canvas");
  canvas.width = img.width * scaleFactor;
  canvas.height = img.height * scaleFactor;

  const ctx = canvas.getContext("2d");
  if (!ctx) {
    console.error("Error getting image data url: 2d context not found");
    return;
  }
  ctx.drawImage(img, 0, 0, canvas.width, canvas.height);

  const downsizedDataUrl = canvas.toDataURL("image/jpeg", 0.7);
  return downsizedDataUrl;
}

export async function handleImageFile(
  ideMessenger: IIdeMessenger,
  file: File,
): Promise<[HTMLImageElement, string] | undefined> {
  const validation = validateImageFile(file);
  if (!validation.ok) {
    ideMessenger.post("showToast", ["error", validation.message]);
    return undefined;
  }

  const _URL = window.URL || window.webkitURL;
  const objectUrl = _URL.createObjectURL(file);
  const img = new window.Image();
  img.src = objectUrl;

  return await new Promise((resolve) => {
    img.onload = function () {
      _URL.revokeObjectURL(objectUrl);
      const dataUrl = getDataUrlForFile(file, img);
      if (!dataUrl) {
        ideMessenger.post("showToast", [
          "error",
          `Could not process image "${file.name}".`,
        ]);
        resolve(undefined);
        return;
      }

      const image = new window.Image();
      image.src = dataUrl;
      image.onload = function () {
        resolve([image, dataUrl]);
      };
      image.onerror = function () {
        ideMessenger.post("showToast", [
          "error",
          `Could not process image "${file.name}".`,
        ]);
        resolve(undefined);
      };
    };
    img.onerror = function () {
      _URL.revokeObjectURL(objectUrl);
      ideMessenger.post("showToast", [
        "error",
        `Could not read image "${file.name}". The file may be corrupted or in an unsupported format.`,
      ]);
      resolve(undefined);
    };
  });
}
