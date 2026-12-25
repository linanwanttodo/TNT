import * as fs from "fs";
import * as os from "os";
import * as path from "path";

import {
  afterAll,
  beforeAll,
  beforeEach,
  describe,
  expect,
  it,
  vi,
} from "vitest";

import {
  AttachmentTooLargeError,
  MAX_FILE_ATTACHMENT_BYTES,
  MAX_IMAGE_ATTACHMENT_BYTES,
  attachmentFilePath,
  attachmentRefForPath,
  attachmentUri,
  collectAttachmentRefs,
  getAttachmentsRoot,
  maybePruneAttachments,
  parseAttachmentUri,
  pruneAttachments,
  putAttachment,
  putAttachmentDataUrl,
  readAttachment,
  setAttachmentWorkspaceRoots,
} from "./attachmentStore.js";

const noop = () => {};

let root: string;
let savedEnv: string | undefined;

function storedFiles(): string[] {
  const out: string[] = [];
  if (!fs.existsSync(root)) {
    return out;
  }
  for (const shard of fs.readdirSync(root)) {
    const dir = path.join(root, shard);
    if (!fs.statSync(dir).isDirectory()) {
      continue;
    }
    for (const entry of fs.readdirSync(dir)) {
      out.push(path.join(dir, entry));
    }
  }
  return out;
}

beforeAll(() => {
  savedEnv = process.env.TNT_ATTACHMENTS_DIR;
});

beforeEach(() => {
  root = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-attachments-"));
  process.env.TNT_ATTACHMENTS_DIR = root;
  setAttachmentWorkspaceRoots(null);
});

afterAll(() => {
  if (savedEnv === undefined) {
    delete process.env.TNT_ATTACHMENTS_DIR;
  } else {
    process.env.TNT_ATTACHMENTS_DIR = savedEnv;
  }
});

describe("attachmentStore", () => {
  it("honours TNT_ATTACHMENTS_DIR", () => {
    expect(getAttachmentsRoot()).toBe(root);
  });

  it("round-trips bytes and dedupes identical content", () => {
    const data = Buffer.from("fake-png-bytes");
    const first = putAttachment(data, { mime: "image/png", name: "a.png" });
    const second = putAttachment(data, { mime: "image/png", name: "b.png" });

    expect(first.kind).toBe("image");
    expect(first.ref).toMatch(/^[a-f0-9]{64}$/);
    expect(second.ref).toBe(first.ref);
    expect(first.size).toBe(data.length);

    const files = storedFiles();
    expect(files).toHaveLength(1);
    expect(files[0]).toContain(
      path.join(first.ref!.slice(0, 2), `${first.ref}.png`),
    );
    expect(readAttachment(first)).toEqual(data);
    expect(attachmentFilePath(first)).toBe(files[0]);
    if (process.platform !== "win32") {
      expect(fs.statSync(files[0]).mode & 0o777).toBe(0o600);
      expect(fs.statSync(path.dirname(files[0])).mode & 0o777).toBe(0o700);
    }
  });

  it("dedupes across extensions for the same content", () => {
    const data = Buffer.from("same-bytes");
    const a = putAttachment(data, { mime: "image/png" });
    const b = putAttachment(data, { mime: "application/octet-stream" });
    expect(b.ref).toBe(a.ref);
    expect(storedFiles()).toHaveLength(1);
    expect(readAttachment(b)).toEqual(data);
  });

  it("defaults kind from mime and picks ext from mime, then name", () => {
    const pdf = putAttachment(Buffer.from("%PDF"), {
      mime: "application/pdf",
      name: "doc.whatever",
    });
    expect(pdf.kind).toBe("file");
    expect(attachmentFilePath(pdf)).toMatch(/\.pdf$/);

    const weird = putAttachment(Buffer.from("x"), {
      mime: "application/x-custom-thing",
      name: "thing.weird-ext!",
    });
    expect(path.basename(attachmentFilePath(weird)!)).toMatch(
      /^[a-f0-9]{64}\.[a-z0-9]+$/,
    );
  });

  it("throws AttachmentTooLargeError over the image and file limits", () => {
    const bigImage = Buffer.alloc(MAX_IMAGE_ATTACHMENT_BYTES + 1);
    expect(() => putAttachment(bigImage, { mime: "image/png" })).toThrow(
      AttachmentTooLargeError,
    );
    try {
      putAttachment(bigImage, { mime: "image/png" });
    } catch (e) {
      const err = e as AttachmentTooLargeError;
      expect(err.size).toBe(MAX_IMAGE_ATTACHMENT_BYTES + 1);
      expect(err.limit).toBe(MAX_IMAGE_ATTACHMENT_BYTES);
      expect(err.kind).toBe("image");
      expect(err.message).toContain("10 MB");
    }

    const bigFile = Buffer.alloc(MAX_FILE_ATTACHMENT_BYTES + 1);
    expect(() => putAttachment(bigFile, { mime: "application/pdf" })).toThrow(
      /25 MB/,
    );
  });

  it("parses data URLs and returns null for other URLs", () => {
    const data = Buffer.from("hello");
    const ref = putAttachmentDataUrl(
      `data:image/png;base64,${data.toString("base64")}`,
      { name: "hi.png" },
    );
    expect(ref?.kind).toBe("image");
    expect(ref?.name).toBe("hi.png");
    expect(readAttachment(ref!)).toEqual(data);

    expect(putAttachmentDataUrl("https://example.com/a.png")).toBeNull();
    expect(putAttachmentDataUrl("tnt-attachment://abc")).toBeNull();
    expect(putAttachmentDataUrl("data:text/plain,%ZZ")).toBeNull();
  });

  it("references a path in place without copying", () => {
    const filePath = path.join(root, "notes.md");
    fs.writeFileSync(filePath, "# hi");
    const before = storedFiles().length;

    const ref = attachmentRefForPath(filePath);
    expect(ref.path).toBe(filePath);
    // The ref binds the path to the content hash so later reads through
    // craftable session/webview refs must present matching bytes.
    expect(ref.ref).toMatch(/^[a-f0-9]{64}$/);
    expect(ref.kind).toBe("file");
    expect(ref.mime).toBe("text/markdown");
    expect(ref.name).toBe("notes.md");
    expect(ref.size).toBe(4);
    expect(storedFiles()).toHaveLength(before);
    expect(readAttachment(ref)?.toString()).toBe("# hi");
    expect(attachmentFilePath(ref)).toBe(filePath);
  });

  it("attachmentRefForPath throws over the limit", () => {
    const filePath = path.join(root, "big.png");
    fs.writeFileSync(filePath, Buffer.alloc(MAX_IMAGE_ATTACHMENT_BYTES + 1));
    expect(() => attachmentRefForPath(filePath)).toThrow(
      AttachmentTooLargeError,
    );
  });

  it("returns null for missing attachments instead of throwing", () => {
    const missing = {
      kind: "image" as const,
      ref: "a".repeat(64),
      mime: "image/png",
      size: 3,
    };
    expect(readAttachment(missing)).toBeNull();
    expect(attachmentFilePath(missing)).toBeNull();
    expect(
      readAttachment({
        kind: "file",
        path: path.join(root, "nope.txt"),
        mime: "text/plain",
        size: 1,
      }),
    ).toBeNull();
  });

  it("round-trips attachment URIs", () => {
    const hash = "b".repeat(64);
    expect(attachmentUri(hash)).toBe(`tnt-attachment://${hash}`);
    expect(parseAttachmentUri(attachmentUri(hash))).toBe(hash);
    expect(parseAttachmentUri("data:image/png;base64,xx")).toBeNull();
    expect(parseAttachmentUri("tnt-attachment://not-a-hash")).toBeNull();
  });

  it("collects refs from nested JSON and URIs", () => {
    const h1 = "c".repeat(64);
    const h2 = "d".repeat(64);
    const value = {
      history: [
        {
          message: {
            content: [
              { type: "attachment", attachment: { kind: "image", ref: h1 } },
              { type: "text", text: `see tnt-attachment://${h2} please` },
            ],
          },
          editorState: {
            content: [
              { type: "image", attrs: { src: `tnt-attachment://${h1}` } },
            ],
          },
        },
      ],
    };
    expect(collectAttachmentRefs(value)).toEqual(new Set([h1, h2]));
    expect(collectAttachmentRefs(null)).toEqual(new Set());
    expect(collectAttachmentRefs("plain")).toEqual(new Set());
  });

  describe("pruneAttachments", () => {
    const DAY = 24 * 60 * 60 * 1000;

    function age(filePath: string, days: number) {
      const when = new Date(Date.now() - days * DAY);
      fs.utimesSync(filePath, when, when);
    }

    it("removes expired, keeps referenced and fresh, cleans empty shards", () => {
      const expired = putAttachment(Buffer.from("expired"), {
        mime: "image/png",
      });
      const referenced = putAttachment(Buffer.from("referenced"), {
        mime: "image/png",
      });
      const fresh = putAttachment(Buffer.from("fresh"), {
        mime: "image/png",
      });
      age(attachmentFilePath(expired)!, 100);
      age(attachmentFilePath(referenced)!, 100);

      const result = pruneAttachments({
        maxAgeDays: 90,
        referenced: new Set([referenced.ref!]),
      });

      expect(result.removed).toBe(1);
      expect(result.bytesFreed).toBe("expired".length);
      expect(readAttachment(expired)).toBeNull();
      expect(readAttachment(referenced)).not.toBeNull();
      expect(readAttachment(fresh)).not.toBeNull();
      // Expired file's shard dir is gone if it held nothing else.
      const expiredShard = path.join(root, expired.ref!.slice(0, 2));
      if (
        expired.ref!.slice(0, 2) !== referenced.ref!.slice(0, 2) &&
        expired.ref!.slice(0, 2) !== fresh.ref!.slice(0, 2)
      ) {
        expect(fs.existsSync(expiredShard)).toBe(false);
      }
    });

    it("defaults to 90 days and tolerates a missing root", () => {
      const ref = putAttachment(Buffer.from("old"), { mime: "image/png" });
      age(attachmentFilePath(ref)!, 91);
      expect(pruneAttachments().removed).toBe(1);

      process.env.TNT_ATTACHMENTS_DIR = path.join(root, "does-not-exist");
      expect(pruneAttachments()).toEqual({ removed: 0, bytesFreed: 0 });
    });
  });
  it("readAttachment refuses oversize and unvalidated paths without reading them", () => {
    const big = path.join(root, "big.png");
    fs.writeFileSync(big, Buffer.alloc(MAX_IMAGE_ATTACHMENT_BYTES + 1));
    expect(
      readAttachment({
        kind: "image",
        path: big,
        mime: "image/png",
        size: MAX_IMAGE_ATTACHMENT_BYTES + 1,
      }),
    ).toBeNull();

    // Relative paths and paths escaping the store behind a hash ref are
    // not read, however valid the file at the end of them is.
    const secret = path.join(root, "secret.txt");
    fs.writeFileSync(secret, "secret");
    expect(
      readAttachment({
        kind: "file",
        path: "secret.txt",
        mime: "text/plain",
        size: 6,
      }),
    ).toBeNull();
    const stored = putAttachment(Buffer.from("stored"), {
      mime: "text/plain",
    });
    expect(readAttachment({ ...stored, path: secret })?.toString()).toBe(
      "stored",
    );
  });

  it("maybePruneAttachments prunes old unreferenced files, keeps referenced, and throttles", () => {
    const globalDir = fs.mkdtempSync(
      path.join(os.tmpdir(), "tnt-attach-global-"),
    );
    const previousGlobal = process.env.TNT_GLOBAL_DIR;
    process.env.TNT_GLOBAL_DIR = globalDir;
    try {
      const referenced = putAttachment(Buffer.from("keep me"), {
        mime: "image/png",
      });
      const orphan = putAttachment(Buffer.from("drop me"), {
        mime: "image/png",
      });
      const sessions = path.join(globalDir, "sessions");
      fs.mkdirSync(sessions, { recursive: true });
      fs.writeFileSync(
        path.join(sessions, "s1.json"),
        JSON.stringify({ ref: referenced.ref }),
      );
      const old = new Date(Date.now() - 100 * 24 * 60 * 60 * 1000);
      for (const file of storedFiles()) {
        fs.utimesSync(file, old, old);
      }
      // Clear the throttle state the puts above may have written.
      fs.rmSync(path.join(root, ".prune-state.json"), { force: true });

      const first = maybePruneAttachments();
      expect(first.ran).toBe(true);
      expect(first.removed).toBe(1);
      expect(readAttachment(referenced)?.toString()).toBe("keep me");
      expect(readAttachment(orphan)).toBeNull();

      const second = maybePruneAttachments();
      expect(second.ran).toBe(false);
    } finally {
      if (previousGlobal === undefined) {
        delete process.env.TNT_GLOBAL_DIR;
      } else {
        process.env.TNT_GLOBAL_DIR = previousGlobal;
      }
      fs.rmSync(globalDir, { recursive: true, force: true });
    }
  });

  describe("path ref validation (reaudit #13)", () => {
    function tmpDir(prefix: string): string {
      return fs.mkdtempSync(path.join(os.tmpdir(), prefix));
    }

    it("hash-less path refs outside the store/workspace are refused", () => {
      const workspace = tmpDir("tnt-attach-ws-");
      const outside = tmpDir("tnt-attach-outside-");
      try {
        setAttachmentWorkspaceRoots([workspace]);
        const secret = path.join(outside, "secret.txt");
        fs.writeFileSync(secret, "top secret");
        const crafted = {
          kind: "file" as const,
          path: secret,
          mime: "text/plain",
          size: 10,
        };
        expect(readAttachment(crafted)).toBeNull();
        expect(attachmentFilePath(crafted)).toBeNull();

        // The same shape inside the workspace (legacy path-only ref)
        // and inside the store still resolves.
        const inWorkspace = path.join(workspace, "notes.txt");
        fs.writeFileSync(inWorkspace, "workspace notes");
        expect(
          readAttachment({ ...crafted, path: inWorkspace })?.toString(),
        ).toBe("workspace notes");
        const inStore = path.join(root, "loose.txt");
        fs.writeFileSync(inStore, "store notes");
        expect(readAttachment({ ...crafted, path: inStore })?.toString()).toBe(
          "store notes",
        );
      } finally {
        fs.rmSync(workspace, { recursive: true, force: true });
        fs.rmSync(outside, { recursive: true, force: true });
      }
    });

    it("symlinks cannot smuggle an outside file into the workspace", () => {
      if (process.platform === "win32") return;
      const workspace = tmpDir("tnt-attach-ws-");
      const outside = tmpDir("tnt-attach-outside-");
      try {
        setAttachmentWorkspaceRoots([workspace]);
        const secret = path.join(outside, "secret.txt");
        fs.writeFileSync(secret, "top secret");
        const link = path.join(workspace, "innocent.txt");
        fs.symlinkSync(secret, link);
        expect(
          readAttachment({
            kind: "file",
            path: link,
            mime: "text/plain",
            size: 10,
          }),
        ).toBeNull();
        // A `..` traversal out of the workspace is judged at realpath too.
        expect(
          readAttachment({
            kind: "file",
            path: path.join(
              workspace,
              "..",
              path.basename(outside),
              "secret.txt",
            ),
            mime: "text/plain",
            size: 10,
          }),
        ).toBeNull();
      } finally {
        fs.rmSync(workspace, { recursive: true, force: true });
        fs.rmSync(outside, { recursive: true, force: true });
      }
    });

    it("user-attached outside files read via hash match, and only then", () => {
      const workspace = tmpDir("tnt-attach-ws-");
      const outside = tmpDir("tnt-attach-outside-");
      try {
        setAttachmentWorkspaceRoots([workspace]);
        const photo = path.join(outside, "photo.txt");
        fs.writeFileSync(photo, "attached bytes");
        const ref = attachmentRefForPath(photo);
        expect(ref.ref).toMatch(/^[a-f0-9]{64}$/);
        expect(readAttachment(ref)?.toString()).toBe("attached bytes");
        expect(attachmentFilePath(ref)).toBe(fs.realpathSync(photo));

        // Crafted ref: same path, someone else's hash. The path bytes
        // must not leak; an unstored hash resolves to nothing, and a
        // stored hash resolves to the store's bytes, never the path's.
        expect(readAttachment({ ...ref, ref: "e".repeat(64) })).toBeNull();
        const other = putAttachment(Buffer.from("other"), {
          mime: "text/plain",
        });
        expect(readAttachment({ ...ref, ref: other.ref })?.toString()).toBe(
          "other",
        );
        // Crafted ref: hash present but not a hash at all -> path-only
        // rules apply, and the path is outside every allowed root.
        expect(readAttachment({ ...ref, ref: "not-a-hash" })).toBeNull();

        // The file changed after attaching: the ref must not serve the
        // new bytes under the old attachment's identity.
        fs.writeFileSync(photo, "swapped bytes!");
        expect(readAttachment(ref)).toBeNull();
        expect(attachmentFilePath(ref)).toBeNull();
      } finally {
        fs.rmSync(workspace, { recursive: true, force: true });
        fs.rmSync(outside, { recursive: true, force: true });
      }
    });

    it("a mismatched hash is refused even inside the workspace", () => {
      const workspace = tmpDir("tnt-attach-ws-");
      try {
        setAttachmentWorkspaceRoots([workspace]);
        const file = path.join(workspace, "doc.txt");
        fs.writeFileSync(file, "real content");
        expect(
          readAttachment({
            kind: "file",
            ref: "e".repeat(64),
            path: file,
            mime: "text/plain",
            size: 12,
          }),
        ).toBeNull();
      } finally {
        fs.rmSync(workspace, { recursive: true, force: true });
      }
    });

    it("registered roots are authoritative over the cwd fallback", () => {
      const inCwd = path.join(
        process.cwd(),
        `.tnt-attach-cwd-test-${process.pid}.txt`,
      );
      fs.writeFileSync(inCwd, "cwd file");
      try {
        const hashless = {
          kind: "file" as const,
          path: inCwd,
          mime: "text/plain",
          size: 8,
        };
        // No host registration: cwd is the CLI workspace.
        setAttachmentWorkspaceRoots(null);
        expect(readAttachment(hashless)?.toString()).toBe("cwd file");
        // Host registered no folders: cwd must not widen the range.
        setAttachmentWorkspaceRoots([]);
        expect(readAttachment(hashless)).toBeNull();
      } finally {
        fs.rmSync(inCwd, { force: true });
      }
    });
  });

  describe("prune reference scan reporting (reaudit #13)", () => {
    function withGlobalDir(fn: (globalDir: string) => void) {
      const globalDir = fs.mkdtempSync(
        path.join(os.tmpdir(), "tnt-attach-global-"),
      );
      const previousGlobal = process.env.TNT_GLOBAL_DIR;
      process.env.TNT_GLOBAL_DIR = globalDir;
      try {
        fn(globalDir);
      } finally {
        if (previousGlobal === undefined) {
          delete process.env.TNT_GLOBAL_DIR;
        } else {
          process.env.TNT_GLOBAL_DIR = previousGlobal;
        }
        fs.rmSync(globalDir, { recursive: true, force: true });
      }
    }

    function ageStoredFiles() {
      const old = new Date(Date.now() - 100 * 24 * 60 * 60 * 1000);
      for (const file of storedFiles()) {
        fs.utimesSync(file, old, old);
      }
      fs.rmSync(path.join(root, ".prune-state.json"), { force: true });
    }

    it("scans sessions over 64MB instead of skipping them", () => {
      withGlobalDir((globalDir) => {
        const referenced = putAttachment(Buffer.from("keep me"), {
          mime: "image/png",
        });
        const orphan = putAttachment(Buffer.from("drop me"), {
          mime: "image/png",
        });
        const sessions = path.join(globalDir, "sessions");
        fs.mkdirSync(sessions, { recursive: true });
        // >64MB of filler with the only reference after the old cap,
        // plus a hash straddling the 1MB chunk boundary in s2.
        const filler = Buffer.alloc(65 * 1024 * 1024, "x");
        fs.writeFileSync(
          path.join(sessions, "big.json"),
          Buffer.concat([
            filler,
            Buffer.from(JSON.stringify({ ref: referenced.ref })),
          ]),
        );
        const boundary = Buffer.alloc(1024 * 1024 - 10, "y");
        fs.writeFileSync(
          path.join(sessions, "boundary.json"),
          Buffer.concat([boundary, Buffer.from(orphan.ref!)]),
        );
        ageStoredFiles();

        const result = maybePruneAttachments();
        expect(result.skippedSessions).toEqual([]);
        expect(result.ran).toBe(true);
        expect(result.removed).toBe(0);
        expect(readAttachment(referenced)?.toString()).toBe("keep me");
        expect(readAttachment(orphan)?.toString()).toBe("drop me");
      });
    });

    it("reports skipped session files and prunes nothing", () => {
      if (process.platform === "win32") return;
      withGlobalDir((globalDir) => {
        const orphan = putAttachment(Buffer.from("drop me"), {
          mime: "image/png",
        });
        const sessions = path.join(globalDir, "sessions");
        fs.mkdirSync(sessions, { recursive: true });
        // Dangling symlink: present in the listing, unscannable.
        const dangling = path.join(sessions, "gone.json");
        fs.symlinkSync(path.join(sessions, "no-such-target"), dangling);
        ageStoredFiles();

        const warn = vi.spyOn(console, "warn").mockImplementation(noop);
        try {
          const result = maybePruneAttachments();
          expect(result.ran).toBe(false);
          expect(result.removed).toBe(0);
          expect(result.skippedSessions).toEqual([dangling]);
          expect(warn).toHaveBeenCalledWith(
            expect.stringContaining("gone.json"),
          );
        } finally {
          warn.mockRestore();
        }
        // Nothing was pruned blind, and the skip is persisted for audit.
        expect(readAttachment(orphan)?.toString()).toBe("drop me");
        const state = JSON.parse(
          fs.readFileSync(path.join(root, ".prune-state.json"), "utf8"),
        );
        expect(state.skippedSessions).toEqual([dangling]);
      });
    });
  });
});
