import { describe, expect, test } from "vitest";
import {
  attachmentPlaceholderLabel,
  attachmentRefFromUri,
  formatBytes,
  isAttachmentPart,
  messageTextOnly,
  nonTextParts,
} from "./attachments";

describe("attachments util", () => {
  test("formatBytes", () => {
    expect(formatBytes(0)).toBe("");
    expect(formatBytes(undefined)).toBe("");
    expect(formatBytes(512)).toBe("512 B");
    expect(formatBytes(2048)).toBe("2.0 KB");
    expect(formatBytes(3 * 1024 * 1024)).toBe("3.0 MB");
  });

  test("placeholder labels", () => {
    expect(
      attachmentPlaceholderLabel({
        kind: "image",
        ref: "abc",
        mime: "image/png",
        size: 2048,
        name: "shot.png",
      }),
    ).toBe("[Image: shot.png · 2.0 KB]");
    expect(
      attachmentPlaceholderLabel({
        kind: "file",
        path: "/tmp/dir/report.pdf",
        mime: "application/pdf",
        size: 0,
      }),
    ).toBe("[File: report.pdf]");
    expect(
      attachmentPlaceholderLabel({
        kind: "image",
        ref: "0123456789abcdef",
        mime: "image/jpeg",
        size: 0,
      }),
    ).toBe("[Image: 0123456789ab]");
  });

  test("attachmentRefFromUri", () => {
    const hash = "b".repeat(64);
    expect(attachmentRefFromUri(`tnt-attachment://${hash}`)).toEqual({
      kind: "image",
      ref: hash,
      mime: "image/jpeg",
      size: 0,
    });
    expect(attachmentRefFromUri("data:image/png;base64,abc")).toBeUndefined();
    expect(attachmentRefFromUri("tnt-attachment://")).toBeUndefined();
  });

  test("isAttachmentPart / nonTextParts / messageTextOnly", () => {
    const content = [
      { type: "text", text: "hi" },
      {
        type: "attachment",
        attachment: { kind: "file", mime: "text/plain", size: 1 },
      },
      { type: "imageUrl", imageUrl: { url: "data:image/png;base64,x" } },
    ] as any;
    expect(isAttachmentPart(content[1])).toBe(true);
    expect(isAttachmentPart(content[0])).toBe(false);
    expect(isAttachmentPart(null)).toBe(false);
    expect(nonTextParts(content)).toHaveLength(2);
    expect(nonTextParts("plain")).toEqual([]);
    expect(messageTextOnly(content)).toBe("hi");
    expect(messageTextOnly("plain")).toBe("plain");
    expect(messageTextOnly(undefined)).toBe("");
  });
});
