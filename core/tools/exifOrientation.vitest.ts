import { describe, expect, it } from "vitest";

import {
  describeExifOrientation,
  exifOrientationNote,
  readExifOrientation,
  type ExifOrientation,
} from "./exifOrientation.js";

function tiff(orientation: number, littleEndian = false): Buffer {
  const header = littleEndian ? "II" : "MM";
  const buffer = Buffer.alloc(26);
  buffer.write(header, 0, "ascii");
  if (littleEndian) {
    buffer.writeUInt16LE(42, 2);
    buffer.writeUInt32LE(8, 4);
    buffer.writeUInt16LE(1, 8);
    buffer.writeUInt16LE(0x0112, 10);
    buffer.writeUInt16LE(3, 12);
    buffer.writeUInt32LE(1, 14);
    buffer.writeUInt16LE(orientation, 18);
    buffer.writeUInt32LE(0, 22);
  } else {
    buffer.writeUInt16BE(42, 2);
    buffer.writeUInt32BE(8, 4);
    buffer.writeUInt16BE(1, 8);
    buffer.writeUInt16BE(0x0112, 10);
    buffer.writeUInt16BE(3, 12);
    buffer.writeUInt32BE(1, 14);
    buffer.writeUInt16BE(orientation, 18);
    buffer.writeUInt32BE(0, 22);
  }
  return buffer;
}

function app1(payload: Buffer): Buffer {
  const header = Buffer.alloc(4);
  header[0] = 0xff;
  header[1] = 0xe1;
  header.writeUInt16BE(payload.length + 2, 2);
  return Buffer.concat([header, payload]);
}

function exifApp1(orientation: number, littleEndian = false): Buffer {
  return app1(
    Buffer.concat([
      Buffer.from("Exif\0\0", "binary"),
      tiff(orientation, littleEndian),
    ]),
  );
}

function jpeg(...segments: Buffer[]): Buffer {
  return Buffer.concat([
    Buffer.from([0xff, 0xd8]),
    ...segments,
    Buffer.from([0xff, 0xd9]),
  ]);
}

describe("readExifOrientation", () => {
  const orientations: ExifOrientation[] = [1, 2, 3, 4, 5, 6, 7, 8];

  for (const littleEndian of [false, true]) {
    it(`reads every orientation from a ${littleEndian ? "little" : "big"}-endian TIFF`, () => {
      for (const orientation of orientations) {
        expect(
          readExifOrientation(jpeg(exifApp1(orientation, littleEndian))),
        ).toBe(orientation);
      }
    });
  }

  it("skips JFIF and non-EXIF APP1 segments before the EXIF APP1", () => {
    const jfif = app1(Buffer.from("JFIF", "binary"));
    const xmp = app1(Buffer.from("http://ns.adobe.com/xap/1.0/\0"));
    expect(readExifOrientation(jpeg(jfif, xmp, exifApp1(6)))).toBe(6);
  });

  it("skips fill bytes between markers", () => {
    const bytes = Buffer.concat([
      Buffer.from([0xff, 0xd8, 0xff, 0xff]),
      exifApp1(8),
      Buffer.from([0xff, 0xd9]),
    ]);
    expect(readExifOrientation(bytes)).toBe(8);
  });

  it("returns 1 for a JPEG without EXIF", () => {
    expect(readExifOrientation(jpeg(app1(Buffer.from("JFIF", "binary"))))).toBe(
      1,
    );
  });

  it("returns 1 for non-JPEG input", () => {
    const png = Buffer.from("89504e470d0a1a0a", "hex");
    expect(readExifOrientation(png)).toBe(1);
    expect(readExifOrientation(Buffer.alloc(0))).toBe(1);
    expect(readExifOrientation(Buffer.from([0xff, 0xd8]))).toBe(1);
    expect(readExifOrientation(Buffer.from("not a jpeg at all"))).toBe(1);
  });

  it("returns 1 for out-of-range or wrong-type orientation values", () => {
    expect(readExifOrientation(jpeg(exifApp1(0)))).toBe(1);
    expect(readExifOrientation(jpeg(exifApp1(9)))).toBe(1);
    const wrongType = tiff(6);
    wrongType.writeUInt16BE(4, 12);
    expect(
      readExifOrientation(
        jpeg(
          app1(Buffer.concat([Buffer.from("Exif\0\0", "binary"), wrongType])),
        ),
      ),
    ).toBe(1);
  });

  it("returns 1 instead of throwing on corrupt EXIF", () => {
    const truncatedApp1 = app1(Buffer.from("Exif\0\0MM\0*\0\0", "binary"));
    expect(readExifOrientation(jpeg(truncatedApp1))).toBe(1);

    const badMagic = tiff(6);
    badMagic.writeUInt16BE(41, 2);
    expect(
      readExifOrientation(
        jpeg(
          app1(Buffer.concat([Buffer.from("Exif\0\0", "binary"), badMagic])),
        ),
      ),
    ).toBe(1);

    const badOrder = tiff(6);
    badOrder.write("ZZ", 0, "ascii");
    expect(
      readExifOrientation(
        jpeg(
          app1(Buffer.concat([Buffer.from("Exif\0\0", "binary"), badOrder])),
        ),
      ),
    ).toBe(1);

    const hugeIfd = tiff(6);
    hugeIfd.writeUInt32BE(0xfffffff0, 4);
    expect(
      readExifOrientation(
        jpeg(app1(Buffer.concat([Buffer.from("Exif\0\0", "binary"), hugeIfd]))),
      ),
    ).toBe(1);

    const badLength = Buffer.from([0xff, 0xd8, 0xff, 0xe1, 0x00, 0x01]);
    expect(readExifOrientation(badLength)).toBe(1);
  });

  it("stops scanning at the start of scan marker", () => {
    const sos = Buffer.from([0xff, 0xda, 0x00, 0x02]);
    expect(readExifOrientation(jpeg(sos, exifApp1(6)))).toBe(1);
  });

  it("reads a large image header in constant time", () => {
    const large = Buffer.concat([
      jpeg(exifApp1(6)),
      Buffer.alloc(32 * 1024 * 1024, 0xaa),
    ]);
    const started = performance.now();
    for (let i = 0; i < 1000; i++) {
      expect(readExifOrientation(large)).toBe(6);
    }
    const elapsed = performance.now() - started;
    expect(elapsed).toBeLessThan(200);
  });
});

describe("orientation definitions", () => {
  it("describes which orientations swap dimensions", () => {
    const swapped = ([1, 2, 3, 4, 5, 6, 7, 8] as ExifOrientation[]).filter(
      (o) => describeExifOrientation(o).swapsDimensions,
    );
    expect(swapped).toEqual([5, 6, 7, 8]);
  });

  it("produces no note for upright images and names the transform otherwise", () => {
    expect(exifOrientationNote(1)).toBeUndefined();
    expect(exifOrientationNote(6)).toContain("rotate 90 degrees clockwise");
    expect(exifOrientationNote(6)).toContain("swapped");
    expect(exifOrientationNote(2)).toContain("mirror horizontal");
    expect(exifOrientationNote(2)).not.toContain("swapped");
  });
});
