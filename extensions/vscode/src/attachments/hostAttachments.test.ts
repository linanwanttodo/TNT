import * as fs from "fs";
import * as os from "os";
import * as path from "path";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";

import {
  AttachmentStoreLike,
  readAttachmentDataUrl,
  referenceAttachmentPath,
} from "./hostAttachments";

describe("hostAttachments", () => {
  let dir: string;
  let store: AttachmentStoreLike;

  beforeEach(() => {
    dir = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-host-attachments-"));
    store = {
      attachmentRefForPath: vi.fn((filePath: string) => ({
        kind: "file" as const,
        path: filePath,
        mime: "text/plain",
        size: fs.statSync(filePath).size,
        name: path.basename(filePath),
      })),
      readAttachment: vi.fn((ref) =>
        ref.path && fs.existsSync(ref.path)
          ? fs.readFileSync(ref.path)
          : ref.ref === "known-hash"
            ? Buffer.from("png-bytes")
            : null,
      ),
    };
  });

  afterEach(() => {
    fs.rmSync(dir, { recursive: true, force: true });
  });

  test("referencePath references an existing file without copying", () => {
    const filePath = path.join(dir, "notes.txt");
    fs.writeFileSync(filePath, "hello");
    const { attachment } = referenceAttachmentPath({ path: filePath }, store);
    expect(attachment.path).toBe(filePath);
    expect(attachment.ref).toBeUndefined();
    expect(store.attachmentRefForPath).toHaveBeenCalledWith(filePath);
  });

  test("referencePath rejects paths outside the workspace roots", () => {
    const inside = path.join(dir, "inside.txt");
    fs.writeFileSync(inside, "ok");
    expect(
      referenceAttachmentPath({ path: inside }, store, [dir]).attachment.path,
    ).toBe(inside);
    vi.mocked(store.attachmentRefForPath).mockClear();
    const sibling = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-outside-"));
    const outside = path.join(sibling, "secret.txt");
    try {
      fs.writeFileSync(outside, "secret");
      expect(() =>
        referenceAttachmentPath({ path: outside }, store, [dir]),
      ).toThrow(/outside the workspace/);
      expect(store.attachmentRefForPath).not.toHaveBeenCalled();
    } finally {
      fs.rmSync(sibling, { recursive: true, force: true });
    }
  });

  test("referencePath rejects missing files", () => {
    expect(() =>
      referenceAttachmentPath({ path: path.join(dir, "nope.txt") }, store),
    ).toThrow(/does not exist/);
    expect(store.attachmentRefForPath).not.toHaveBeenCalled();
  });

  test("referencePath rejects directories", () => {
    expect(() => referenceAttachmentPath({ path: dir }, store)).toThrow(
      /not a file/,
    );
  });

  test("referencePath rejects files over 25 MB with actual size", () => {
    const filePath = path.join(dir, "big.bin");
    const fd = fs.openSync(filePath, "w");
    fs.ftruncateSync(fd, 26 * 1024 * 1024);
    fs.closeSync(fd);
    expect(() => referenceAttachmentPath({ path: filePath }, store)).toThrow(
      /26\.0 MB.*25 MB/,
    );
    expect(store.attachmentRefForPath).not.toHaveBeenCalled();
  });

  test("read returns a data URL by path and by ref", () => {
    const filePath = path.join(dir, "img.png");
    fs.writeFileSync(filePath, "png-bytes");
    expect(
      readAttachmentDataUrl({ path: filePath, mime: "image/png" }, store)
        .dataUrl,
    ).toBe(
      `data:image/png;base64,${Buffer.from("png-bytes").toString("base64")}`,
    );
    expect(
      readAttachmentDataUrl({ ref: "known-hash", mime: "image/png" }, store)
        .dataUrl,
    ).toContain("data:image/png;base64,");
  });

  test("read throws for unknown attachment (webview degrades)", () => {
    expect(() =>
      readAttachmentDataUrl({ ref: "missing", mime: "image/png" }, store),
    ).toThrow(/not found/);
    expect(() => readAttachmentDataUrl({}, store)).toThrow(/ref or a path/);
  });
});
