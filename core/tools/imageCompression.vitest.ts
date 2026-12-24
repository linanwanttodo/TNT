import { afterEach, beforeEach, describe, expect, it } from "vitest";

import type { CommandRunner } from "./computerDriver.js";
import {
  autoOrientImage,
  compressScreenshot,
  DEFAULT_IMAGE_LIMITS,
  imageCompressionDeps,
  pngSize,
  type ImageLimits,
} from "./imageCompression.js";

function png(width: number, height: number, bytes = 24): Buffer {
  const header = Buffer.alloc(24);
  Buffer.from("89504e470d0a1a0a", "hex").copy(header, 0);
  header.write("IHDR", 12, "ascii");
  header.writeUInt32BE(width, 16);
  header.writeUInt32BE(height, 20);
  return Buffer.concat([header, Buffer.alloc(Math.max(0, bytes - 24))]);
}

function fakeRunner(options: { pngBytes?: number; jpegBytes?: number } = {}) {
  const calls: Array<{
    file: string;
    args: string[];
    input?: string | Buffer;
  }> = [];
  const run: CommandRunner["run"] = async (file, args, input) => {
    calls.push({ file, args, input });
    const at = args.indexOf("-resize");
    const [width, height] = args[at + 1].split("x").map(Number);
    const jpeg = args.includes("jpeg:-");
    return png(
      width,
      height,
      jpeg ? (options.jpegBytes ?? 300) : (options.pngBytes ?? 24),
    );
  };
  return { calls, run };
}

function limits(overrides: Partial<ImageLimits> = {}): ImageLimits {
  return { ...DEFAULT_IMAGE_LIMITS, ...overrides };
}

const previous = {
  runner: imageCompressionDeps.runner,
  hasCommand: imageCompressionDeps.hasCommand,
};

beforeEach(() => {
  imageCompressionDeps.hasCommand = () => true;
});

afterEach(() => {
  imageCompressionDeps.runner = previous.runner;
  imageCompressionDeps.hasCommand = previous.hasCommand;
});

describe("compressScreenshot", () => {
  it("leaves an image that already fits untouched", async () => {
    const commands = fakeRunner();
    imageCompressionDeps.runner = { run: commands.run };
    const image = png(1000, 800);

    const result = await compressScreenshot(image);

    expect(result).toMatchObject({
      width: 1000,
      height: 800,
      mimeType: "image/png",
      resized: false,
    });
    expect(result.buffer).toBe(image);
    expect(commands.calls).toEqual([]);
  });

  it("shrinks the longest edge and preserves the aspect ratio", async () => {
    const commands = fakeRunner();
    imageCompressionDeps.runner = { run: commands.run };

    const result = await compressScreenshot(
      png(400, 200),
      limits({ maxWidth: 200, maxHeight: 200 }),
    );

    expect(result).toMatchObject({
      width: 200,
      height: 100,
      mimeType: "image/png",
      resized: true,
    });
    expect(commands.calls[0]).toMatchObject({
      file: "magick",
      args: ["png:-", "-resize", "200x100", "png:-"],
    });
    expect(commands.calls[0].input).toBeDefined();
  });

  it("clamps the taller edge too", async () => {
    const commands = fakeRunner();
    imageCompressionDeps.runner = { run: commands.run };

    const result = await compressScreenshot(
      png(1000, 4000),
      limits({ maxWidth: 2000, maxHeight: 2000 }),
    );

    expect(result.width).toBe(500);
    expect(result.height).toBe(2000);
  });

  it("falls back to jpeg when the png is still over the payload cap", async () => {
    const commands = fakeRunner({ pngBytes: 900, jpegBytes: 300 });
    imageCompressionDeps.runner = { run: commands.run };

    const result = await compressScreenshot(
      png(400, 200),
      limits({ maxWidth: 200, maxBytes: 500 }),
    );

    expect(result).toMatchObject({
      mimeType: "image/jpeg",
      width: 200,
      height: 100,
      resized: true,
    });
    const jpegCall = commands.calls.find((call) =>
      call.args.includes("jpeg:-"),
    );
    expect(jpegCall?.args).toContain("-quality");
    expect(jpegCall?.args).toContain("80");
  });

  it("uses convert when magick is not installed", async () => {
    const commands = fakeRunner();
    imageCompressionDeps.runner = { run: commands.run };
    imageCompressionDeps.hasCommand = (name) => name === "convert";

    await compressScreenshot(
      png(400, 200),
      limits({ maxWidth: 200, maxHeight: 200 }),
    );

    expect(commands.calls[0].file).toBe("convert");
  });

  it("keeps a moderately large capture when no resizer is available", async () => {
    imageCompressionDeps.hasCommand = () => false;

    const result = await compressScreenshot(
      png(4000, 3000),
      limits({ maxWidth: 100 }),
    );

    expect(result).toMatchObject({ width: 4000, height: 3000, resized: false });
  });

  it("names the missing tool when the capture is too large to attach", async () => {
    imageCompressionDeps.hasCommand = () => false;
    const huge = png(4000, 3000, 7 * 1024 * 1024);

    await expect(
      compressScreenshot(huge, limits({ maxWidth: 100 })),
    ).rejects.toThrow(/ImageMagick/);
  });

  it("rejects bytes that are not a PNG", async () => {
    await expect(compressScreenshot(Buffer.alloc(30))).rejects.toThrow(/PNG/);
  });
});

describe("pngSize", () => {
  it("reads the IHDR dimensions", () => {
    expect(pngSize(png(1280, 720))).toEqual({ width: 1280, height: 720 });
  });
});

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

describe("autoOrientImage", () => {
  it("leaves upright images alone without invoking a tool", async () => {
    const commands = fakeRunner();
    imageCompressionDeps.runner = { run: commands.run };
    const image = orientedJpeg(1);

    const result = await autoOrientImage(image);

    expect(result).toEqual({
      buffer: image,
      orientation: 1,
      corrected: false,
    });
    expect(commands.calls).toEqual([]);
  });

  it("rewrites rotated JPEGs with ImageMagick -auto-orient", async () => {
    const calls: string[][] = [];
    imageCompressionDeps.runner = {
      run: async (file, args) => {
        calls.push([file, ...args]);
        return orientedJpeg(1);
      },
    };
    const image = orientedJpeg(6);

    const result = await autoOrientImage(image);

    expect(result.corrected).toBe(true);
    expect(result.orientation).toBe(6);
    expect(calls[0]).toEqual([
      "magick",
      "jpeg:-",
      "-auto-orient",
      "-quality",
      "92",
      "jpeg:-",
    ]);
    expect(result.buffer).not.toBe(image);
  });

  it("falls back to an orientation note when ImageMagick is missing", async () => {
    imageCompressionDeps.hasCommand = () => false;
    const image = orientedJpeg(6);

    const result = await autoOrientImage(image);

    expect(result.corrected).toBe(false);
    expect(result.buffer).toBe(image);
    expect(result.note).toContain("EXIF orientation is 6");
  });

  it("falls back to an orientation note when the tool fails", async () => {
    imageCompressionDeps.runner = {
      run: async () => {
        throw new Error("not an image");
      },
    };
    const image = orientedJpeg(8);

    const result = await autoOrientImage(image);

    expect(result.corrected).toBe(false);
    expect(result.note).toContain("EXIF orientation is 8");
  });

  it("passes non-JPEG bytes through untouched", async () => {
    const image = png(10, 10);
    const result = await autoOrientImage(image);

    expect(result).toEqual({
      buffer: image,
      orientation: 1,
      corrected: false,
    });
  });
});
