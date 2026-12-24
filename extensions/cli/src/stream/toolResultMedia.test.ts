import { describe, expect, it, vi } from "vitest";

vi.mock("core/attachments/attachmentStore.js", () => ({
  putAttachment: (data: Buffer, opts: { mime: string; name?: string }) => ({
    kind: opts.mime.startsWith("image/") ? "image" : "file",
    ref: `test-ref-${data.length}`,
    mime: opts.mime,
    size: data.length,
    ...(opts.name ? { name: opts.name } : {}),
  }),
  putAttachmentDataUrl: () => {
    throw new Error("not used in this test");
  },
  readAttachment: () => null,
  attachmentRefForPath: (filePath: string) => ({
    kind: "image",
    path: filePath,
    mime: "image/png",
    size: 123,
    name: filePath.split("/").pop(),
  }),
  AttachmentTooLargeError: class extends Error {},
}));

import {
  imageObservationContent,
  normalizeToolResult,
} from "core/stream/toolResultMedia.js";

const png = { mimeType: "image/png", data: "aGVsbG8=" };

describe("normalizeToolResult", () => {
  it("passes a plain string through as text", () => {
    expect(normalizeToolResult("done")).toEqual({
      content: "done",
      images: [],
    });
  });

  it("keeps the text and the images of an object result", () => {
    expect(normalizeToolResult({ content: "captured", images: [png] })).toEqual(
      { content: "captured", images: [png] },
    );
  });

  it("keeps the first images and says so when a result carries too many", () => {
    const result = normalizeToolResult({
      content: "too many",
      images: Array.from({ length: 5 }, () => png),
    });
    expect(result.images).toHaveLength(4);
    expect(result.content).toContain("only the first 4 are shown");
  });

  it("omits an oversize image with an explicit note instead of losing the result", () => {
    const big = {
      mimeType: "image/png",
      data: "A".repeat(Math.ceil((9 * 1024 * 1024 * 4) / 3)),
    };
    const result = normalizeToolResult({
      content: "screenshot taken",
      images: [big, png],
    });
    expect(result.images).toEqual([png]);
    expect(result.content).toContain("screenshot taken");
    expect(result.content).toContain("exceeded the 8 MB limit and was omitted");
    expect(result.content).toContain("you did not see it");
  });

  it("refuses a payload that is not an image", () => {
    expect(() =>
      normalizeToolResult({
        content: "bad",
        images: [{ mimeType: "text/plain", data: "aGVsbG8=" }],
      }),
    ).toThrow(/image\/\*/);
    expect(() =>
      normalizeToolResult({
        content: "bad",
        images: [{ mimeType: "image/png", data: "  " }],
      }),
    ).toThrow(/image\/\*/);
  });

  it("refuses a malformed object result", () => {
    expect(() => normalizeToolResult({ images: [png] } as any)).toThrow(
      /string content/,
    );
  });
});

describe("imageObservationContent", () => {
  it("attaches every image as an attachment reference, never base64", () => {
    const content = imageObservationContent("Computer", [png]);
    expect(Array.isArray(content)).toBe(true);
    if (!Array.isArray(content)) {
      return;
    }

    expect(content[0]).toEqual({
      type: "text",
      text: "1 image from Computer.",
    });
    expect(content[1]).toEqual({
      type: "attachment",
      attachment: {
        kind: "image",
        ref: "test-ref-5",
        mime: "image/png",
        size: 5,
      },
    });
    expect(JSON.stringify(content)).not.toContain("base64");
  });

  it("pluralizes the caption and keeps image order", () => {
    const content = imageObservationContent("Computer", [
      png,
      { mimeType: "image/jpeg", data: "d29ybGQ=" },
    ]);
    if (!Array.isArray(content)) {
      throw new Error("expected message parts");
    }

    expect(content[0]).toMatchObject({
      text: expect.stringContaining("2 images"),
    });
    expect(
      content.slice(1).map((part) => (part as any).attachment.mime),
    ).toEqual(["image/png", "image/jpeg"]);
  });

  it("returns empty content when there is nothing to show", () => {
    expect(imageObservationContent("Computer", [])).toBe("");
  });
});
