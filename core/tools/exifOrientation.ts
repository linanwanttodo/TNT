/**
 * Pure-JavaScript reader for the EXIF Orientation tag (0x0112) in JPEG
 * files. It walks only the JPEG marker segments and the first TIFF IFD, so
 * cost is bounded by a few hundred bytes of the file header regardless of
 * image dimensions.
 */

export type ExifOrientation = 1 | 2 | 3 | 4 | 5 | 6 | 7 | 8;

export interface ExifOrientationInfo {
  /** Canonical EXIF description. */
  description: string;
  /** Mirror across the vertical axis before rotating. */
  mirrored: boolean;
  /** Clockwise rotation, in degrees, to display the stored pixels upright. */
  rotateClockwise: 0 | 90 | 180 | 270;
  /** Whether width and height are exchanged once upright. */
  swapsDimensions: boolean;
}

export const EXIF_ORIENTATION_INFO: Record<
  ExifOrientation,
  ExifOrientationInfo
> = {
  1: {
    description: "upright (identity)",
    mirrored: false,
    rotateClockwise: 0,
    swapsDimensions: false,
  },
  2: {
    description: "mirror horizontal",
    mirrored: true,
    rotateClockwise: 0,
    swapsDimensions: false,
  },
  3: {
    description: "rotate 180 degrees",
    mirrored: false,
    rotateClockwise: 180,
    swapsDimensions: false,
  },
  4: {
    description: "mirror vertical",
    mirrored: true,
    rotateClockwise: 180,
    swapsDimensions: false,
  },
  5: {
    description: "mirror horizontal and rotate 270 degrees clockwise",
    mirrored: true,
    rotateClockwise: 270,
    swapsDimensions: true,
  },
  6: {
    description: "rotate 90 degrees clockwise",
    mirrored: false,
    rotateClockwise: 90,
    swapsDimensions: true,
  },
  7: {
    description: "mirror horizontal and rotate 90 degrees clockwise",
    mirrored: true,
    rotateClockwise: 90,
    swapsDimensions: true,
  },
  8: {
    description: "rotate 270 degrees clockwise",
    mirrored: false,
    rotateClockwise: 270,
    swapsDimensions: true,
  },
};

export function isExifOrientation(value: number): value is ExifOrientation {
  return Number.isInteger(value) && value >= 1 && value <= 8;
}

/** The orientation as a 1..8 value; anything absent or malformed is 1. */
export function describeExifOrientation(
  orientation: ExifOrientation,
): ExifOrientationInfo {
  return EXIF_ORIENTATION_INFO[orientation];
}

/**
 * Text handed to a model when the pixels could not be rotated in place. The
 * instruction is explicit about which transform makes the image upright and
 * whether the stored width and height are swapped.
 */
export function exifOrientationNote(
  orientation: ExifOrientation,
): string | undefined {
  if (orientation === 1) return undefined;
  const info = EXIF_ORIENTATION_INFO[orientation];
  const transform = info.description;
  const sizeHint = info.swapsDimensions
    ? " Width and height are swapped in the stored pixels."
    : "";
  return (
    `EXIF orientation is ${orientation}: the stored pixels need "${transform}" to appear upright.${sizeHint} ` +
    "The pixels were returned as stored, so apply that transform when interpreting the image."
  );
}

function hasExifHeader(
  bytes: Uint8Array,
  offset: number,
  end: number,
): boolean {
  return (
    offset + 6 <= end &&
    bytes[offset] === 0x45 &&
    bytes[offset + 1] === 0x78 &&
    bytes[offset + 2] === 0x69 &&
    bytes[offset + 3] === 0x66 &&
    bytes[offset + 4] === 0x00 &&
    bytes[offset + 5] === 0x00
  );
}

function readTiffOrientation(
  bytes: Uint8Array,
  start: number,
  end: number,
): ExifOrientation {
  if (start < 0 || start + 8 > end) return 1;
  const littleEndian =
    bytes[start] === 0x49 && bytes[start + 1] === 0x49
      ? true
      : bytes[start] === 0x4d && bytes[start + 1] === 0x4d
        ? false
        : null;
  if (littleEndian === null) return 1;

  const read16 = (pos: number): number =>
    littleEndian
      ? bytes[pos] | (bytes[pos + 1] << 8)
      : (bytes[pos] << 8) | bytes[pos + 1];
  const read32 = (pos: number): number =>
    littleEndian
      ? (bytes[pos] |
          (bytes[pos + 1] << 8) |
          (bytes[pos + 2] << 16) |
          (bytes[pos + 3] << 24)) >>>
        0
      : ((bytes[pos] << 24) |
          (bytes[pos + 1] << 16) |
          (bytes[pos + 2] << 8) |
          bytes[pos + 3]) >>>
        0;

  if (read16(start + 2) !== 42) return 1;
  const ifdOffset = read32(start + 4);
  const ifdStart = start + ifdOffset;
  if (ifdStart < start || ifdStart + 2 > end) return 1;

  const entryCount = read16(ifdStart);
  for (let index = 0; index < entryCount; index++) {
    const entry = ifdStart + 2 + index * 12;
    if (entry + 12 > end) return 1;
    const tag = read16(entry);
    if (tag === 0x0112) {
      const type = read16(entry + 2);
      const count = read32(entry + 4);
      if (type !== 3 || count !== 1) return 1;
      const value = read16(entry + 8);
      return isExifOrientation(value) ? value : 1;
    }
    // IFD entries are ascending by tag; orientation sorts before the rest.
    if (tag > 0x0112) return 1;
  }
  return 1;
}

/**
 * Read the EXIF Orientation tag from JPEG bytes. Returns 1 when the input is
 * not a JPEG, has no EXIF APP1 segment, or carries a corrupt tag: callers can
 * treat every non-1 value as requiring correction and 1 as already upright.
 */
export function readExifOrientation(bytes: Uint8Array): ExifOrientation {
  if (bytes.length < 4 || bytes[0] !== 0xff || bytes[1] !== 0xd8) {
    return 1;
  }
  let offset = 2;
  while (offset + 1 < bytes.length) {
    if (bytes[offset] !== 0xff) return 1;
    while (offset < bytes.length && bytes[offset] === 0xff) offset++;
    if (offset >= bytes.length) return 1;
    const marker = bytes[offset++];

    // Start of scan or end of image: no metadata after this point matters.
    if (marker === 0xda || marker === 0xd9) return 1;
    // Standalone markers carry no length.
    if (marker === 0x01 || (marker >= 0xd0 && marker <= 0xd7)) continue;

    if (offset + 2 > bytes.length) return 1;
    const length = (bytes[offset] << 8) | bytes[offset + 1];
    if (length < 2) return 1;
    const dataStart = offset + 2;
    const segmentEnd = offset + length;
    if (segmentEnd > bytes.length) return 1;

    if (marker === 0xe1 && hasExifHeader(bytes, dataStart, segmentEnd)) {
      const orientation = readTiffOrientation(bytes, dataStart + 6, segmentEnd);
      if (orientation !== 1) return orientation;
    }
    offset = segmentEnd;
  }
  return 1;
}
