import fs from "fs";
import os from "os";
import path from "path";

import { imageCompressionDeps } from "core/tools/imageCompression.js";
import { readFileTool } from "core/tools/readFile.js";
import { afterEach, beforeEach, describe, expect, it } from "vitest";

let dir: string;

const previous = {
  runner: imageCompressionDeps.runner,
  hasCommand: imageCompressionDeps.hasCommand,
};

function orientedJpeg(orientation: number): Buffer {
  const tiff = Buffer.alloc(26);
  tiff.write("MM", 0, "ascii");
  tiff.writeUInt16BE(42, 2);
  tiff.writeUInt32BE(8, 4);
  tiff.writeUInt16BE(1, 8);
  tiff.writeUInt16BE(0x0112, 10);
  tiff.writeUInt16BE(3, 12);
  tiff.writeUInt32BE(1, 14);
  tiff.writeUInt16BE(orientation, 18);
  const payload = Buffer.concat([Buffer.from("Exif\0\0", "binary"), tiff]);
  const segment = Buffer.alloc(4);
  segment[0] = 0xff;
  segment[1] = 0xe1;
  segment.writeUInt16BE(payload.length + 2, 2);
  return Buffer.concat([
    Buffer.from([0xff, 0xd8]),
    segment,
    payload,
    Buffer.from([0xff, 0xd9]),
  ]);
}

function png(width = 1, height = 1): Buffer {
  const buffer = Buffer.alloc(24);
  Buffer.from("89504e470d0a1a0a", "hex").copy(buffer, 0);
  buffer.write("IHDR", 12, "ascii");
  buffer.writeUInt32BE(width, 16);
  buffer.writeUInt32BE(height, 20);
  return buffer;
}

beforeEach(() => {
  dir = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-read-image-"));
});

afterEach(() => {
  fs.rmSync(dir, { recursive: true, force: true });
  imageCompressionDeps.runner = previous.runner;
  imageCompressionDeps.hasCommand = previous.hasCommand;
});

describe("Read on an image", () => {
  it("returns the bytes as image content instead of text", async () => {
    const file = path.join(dir, "shot.png");
    const bytes = png(800, 600);
    fs.writeFileSync(file, bytes);

    const result = await readFileTool.run!({ filepath: file });

    expect(typeof result).toBe("object");
    if (typeof result === "string") return;
    expect(result.images).toEqual([
      { mimeType: "image/png", data: bytes.toString("base64") },
    ]);
    expect(result.content).toContain("image/png");
  });

  it("refuses an image too large for an inline request", async () => {
    const file = path.join(dir, "huge.png");
    fs.writeFileSync(file, Buffer.alloc(3 * 1024 * 1024 + 1));

    const result = await readFileTool.run!({ filepath: file });

    expect(typeof result).toBe("string");
    expect(result).toContain("too large");
    expect(result).toContain("3 MB");
  });

  it("keeps text files as text", async () => {
    const file = path.join(dir, "note.txt");
    fs.writeFileSync(file, "hello\n");

    const result = await readFileTool.run!({ filepath: file });

    expect(typeof result).toBe("string");
  });

  it("describes EXIF orientation when no image processor is available", async () => {
    imageCompressionDeps.hasCommand = () => false;
    const file = path.join(dir, "rotated.jpg");
    const bytes = orientedJpeg(6);
    fs.writeFileSync(file, bytes);

    const result = await readFileTool.run!({ filepath: file });

    expect(typeof result).toBe("object");
    if (typeof result === "string") return;
    expect(result.images).toEqual([
      { mimeType: "image/jpeg", data: bytes.toString("base64") },
    ]);
    expect(result.content).toContain("EXIF orientation is 6");
  });

  it("auto-orients a rotated JPEG before returning the bytes", async () => {
    const upright = orientedJpeg(1);
    imageCompressionDeps.hasCommand = () => true;
    imageCompressionDeps.runner = {
      run: async () => upright,
    };
    const file = path.join(dir, "rotated.jpg");
    fs.writeFileSync(file, orientedJpeg(6));

    const result = await readFileTool.run!({ filepath: file });

    expect(typeof result).toBe("object");
    if (typeof result === "string") return;
    expect(result.images).toEqual([
      { mimeType: "image/jpeg", data: upright.toString("base64") },
    ]);
    expect(result.content).toContain("Auto-oriented from EXIF orientation 6");
  });
});
