import { describe, expect, test, vi } from "vitest";
import { handleFileAttachment } from "./fileAttachment";
import { validateImageFile } from "./imageUtils";

function fakeMessenger(requestImpl?: (type: string, data: any) => any) {
  return {
    post: vi.fn(),
    request: vi.fn(async (type: string, data: any) =>
      requestImpl
        ? requestImpl(type, data)
        : { status: "success", content: {}, done: true },
    ),
  } as any;
}

function makeFile(name: string, type: string, size: number, path?: string) {
  const file = new File(["x"], name, { type });
  Object.defineProperty(file, "size", { value: size });
  if (path) {
    Object.defineProperty(file, "path", { value: path });
  }
  return file;
}

describe("validateImageFile", () => {
  test("unsupported type is distinguished from too large", () => {
    const result = validateImageFile(makeFile("a.bmp", "image/bmp", 100));
    expect(result.ok).toBe(false);
    if (!result.ok) {
      expect(result.reason).toBe("unsupported-type");
      expect(result.message).toContain("image/bmp");
    }
  });

  test("too large includes actual size", () => {
    const result = validateImageFile(
      makeFile("big.png", "image/png", 12 * 1024 * 1024),
    );
    expect(result.ok).toBe(false);
    if (!result.ok) {
      expect(result.reason).toBe("too-large");
      expect(result.message).toContain("12.0 MB");
      expect(result.message).toContain("10 MB");
    }
  });

  test("svg+xml mime is accepted", () => {
    expect(
      validateImageFile(makeFile("a.svg", "image/svg+xml", 100)).ok,
    ).toBe(true);
  });
});

describe("handleFileAttachment", () => {
  const handlers = () => ({
    insertImage: vi.fn(),
    insertAttachment: vi.fn(),
  });

  test("non-image file without path toasts and does not insert", async () => {
    const messenger = fakeMessenger();
    const h = handlers();
    const result = await handleFileAttachment(
      messenger,
      makeFile("notes.txt", "text/plain", 100),
      { modelSupportsImages: true },
      h,
    );
    expect(result).toBe("rejected");
    expect(h.insertAttachment).not.toHaveBeenCalled();
    expect(messenger.post).toHaveBeenCalledWith(
      "showToast",
      expect.arrayContaining([
        "error",
        expect.stringContaining("Use @ to reference"),
      ]),
    );
  });

  test("non-image file with path exchanges for attachment reference", async () => {
    const attachment = {
      kind: "file",
      path: "/tmp/notes.txt",
      mime: "text/plain",
      size: 100,
      name: "notes.txt",
    };
    const messenger = fakeMessenger(() => ({
      status: "success",
      content: { attachment },
      done: true,
    }));
    const h = handlers();
    const result = await handleFileAttachment(
      messenger,
      makeFile("notes.txt", "text/plain", 100, "/tmp/notes.txt"),
      { modelSupportsImages: false },
      h,
    );
    expect(result).toBe("attachment-inserted");
    expect(messenger.request).toHaveBeenCalledWith(
      "attachments/referencePath",
      { path: "/tmp/notes.txt" },
    );
    expect(h.insertAttachment).toHaveBeenCalledWith(attachment);
  });

  test("host rejection surfaces as toast with host message", async () => {
    const messenger = fakeMessenger(() => ({
      status: "error",
      error: "File is 30.0 MB, exceeds the 25 MB limit.",
      done: true,
    }));
    const h = handlers();
    const result = await handleFileAttachment(
      messenger,
      makeFile("big.zip", "application/zip", 100, "/tmp/big.zip"),
      { modelSupportsImages: true },
      h,
    );
    expect(result).toBe("rejected");
    expect(messenger.post).toHaveBeenCalledWith(
      "showToast",
      expect.arrayContaining([
        "error",
        expect.stringContaining("25 MB"),
      ]),
    );
  });

  test("image when model does not support images toasts explicitly", async () => {
    const messenger = fakeMessenger();
    const h = handlers();
    const result = await handleFileAttachment(
      messenger,
      makeFile("shot.png", "image/png", 100),
      { modelSupportsImages: false },
      h,
    );
    expect(result).toBe("rejected");
    expect(h.insertImage).not.toHaveBeenCalled();
    expect(messenger.post).toHaveBeenCalledWith(
      "showToast",
      expect.arrayContaining([
        "error",
        expect.stringContaining("does not support images"),
      ]),
    );
  });
});
