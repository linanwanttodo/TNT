import * as fs from "fs";
import * as os from "os";
import * as path from "path";

import { afterAll, beforeAll, beforeEach, describe, expect, it } from "vitest";

import type { ChatHistoryItem, ChatMessage } from "../index.js";

import {
  attachmentRefForPath,
  attachmentUri,
  putAttachment,
  registerAttachmentStoreBackend,
} from "./attachmentStore.js";
import {
  externalizeHistoryAttachments,
  materializeMessages,
  shouldInlineImages,
  rehydrateEditorStateAttachments,
  setAttachmentStoreBackend,
} from "./materialize.js";

let root: string;
let savedEnv: string | undefined;

const PNG = Buffer.from("fake-png");
const PNG_DATA_URL = `data:image/png;base64,${PNG.toString("base64")}`;

beforeAll(() => {
  savedEnv = process.env.TNT_ATTACHMENTS_DIR;
});

beforeEach(() => {
  root = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-attachments-"));
  process.env.TNT_ATTACHMENTS_DIR = root;
});

afterAll(() => {
  if (savedEnv === undefined) {
    delete process.env.TNT_ATTACHMENTS_DIR;
  } else {
    process.env.TNT_ATTACHMENTS_DIR = savedEnv;
  }
});

function historyWithImage(): ChatHistoryItem[] {
  return [
    {
      message: {
        role: "user",
        content: [
          { type: "text", text: "look" },
          { type: "imageUrl", imageUrl: { url: PNG_DATA_URL } },
        ],
      },
      contextItems: [],
      editorState: {
        type: "doc",
        content: [
          {
            type: "paragraph",
            content: [
              { type: "text", text: "look " },
              { type: "image", attrs: { src: PNG_DATA_URL, alt: "shot" } },
            ],
          },
        ],
      },
    },
  ];
}

describe("shouldInlineImages", () => {
  it("inlines only when the model sees images and no Read tool is offered", () => {
    expect(shouldInlineImages(undefined, true)).toBe(true);
    expect(shouldInlineImages([], true)).toBe(true);
    expect(shouldInlineImages([{ function: { name: "Write" } }], true)).toBe(
      true,
    );
    expect(shouldInlineImages([{ function: { name: "Read" } }], true)).toBe(
      false,
    );
    expect(shouldInlineImages([{ name: "read_file" }], true)).toBe(false);
    expect(shouldInlineImages(undefined, false)).toBe(false);
  });
});

describe("materializeMessages", () => {
  it("returns the same array when there are no attachments", () => {
    const messages: ChatMessage[] = [{ role: "user", content: "hi" }];
    expect(materializeMessages(messages)).toBe(messages);
  });

  it("references an image by absolute path by default (model Reads it)", () => {
    const ref = putAttachment(PNG, { mime: "image/png", name: "shot.png" });
    const [message] = materializeMessages([
      {
        role: "user",
        content: [
          { type: "text", text: "look" },
          { type: "attachment", attachment: ref },
        ],
      },
    ]);
    const content = message.content as any[];
    expect(content[0]).toEqual({ type: "text", text: "look" });
    expect(content[1].type).toBe("text");
    expect(content[1].text).toMatch(
      new RegExp(`^\\[Image: ${root.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")}/`),
    );
    expect(content[1].text).toContain(`${ref.ref}.png]`);
    expect(JSON.stringify(message)).not.toContain("base64");
  });

  it("inlines an image as a data URL when inlineImages is set", () => {
    const ref = putAttachment(PNG, { mime: "image/png", name: "shot.png" });
    const [message] = materializeMessages(
      [{ role: "user", content: [{ type: "attachment", attachment: ref }] }],
      { inlineImages: true },
    );
    expect(message.content).toEqual([
      { type: "imageUrl", imageUrl: { url: PNG_DATA_URL } },
    ]);
  });

  it("auto-inlines images over the Read tool's 3 MB cap even by default", () => {
    const big = Buffer.alloc(3 * 1024 * 1024 + 1, 7);
    const ref = putAttachment(big, { mime: "image/png", name: "big.png" });
    const [message] = materializeMessages([
      { role: "user", content: [{ type: "attachment", attachment: ref }] },
    ]);
    const content = message.content as any[];
    expect(content[0].type).toBe("imageUrl");
    expect(content[0].imageUrl.url.startsWith("data:image/png;base64,")).toBe(
      true,
    );
  });

  it("turns a file attachment into a path reference", () => {
    const filePath = path.join(root, "report.pdf");
    fs.writeFileSync(filePath, Buffer.alloc(2048));
    const ref = attachmentRefForPath(filePath);
    const [message] = materializeMessages([
      { role: "user", content: [{ type: "attachment", attachment: ref }] },
    ]);
    expect(message.content).toEqual([
      { type: "text", text: `[File: ${filePath}]` },
    ]);
  });

  it("degrades missing attachments to placeholders, never throws", () => {
    const [message] = materializeMessages([
      {
        role: "user",
        content: [
          {
            type: "attachment",
            attachment: {
              kind: "image",
              ref: "e".repeat(64),
              mime: "image/png",
              size: 10,
              name: "gone.png",
            },
          },
          {
            type: "attachment",
            attachment: {
              kind: "file",
              path: path.join(root, "gone.txt"),
              mime: "text/plain",
              size: 10,
              name: "gone.txt",
            },
          },
        ],
      },
    ]);
    expect(message.content).toEqual([
      { type: "text", text: "[Image attachment unavailable: gone.png]" },
      { type: "text", text: "[File attachment unavailable: gone.txt]" },
    ]);

    const [inline] = materializeMessages(
      [
        {
          role: "user",
          content: [
            {
              type: "attachment",
              attachment: {
                kind: "image",
                ref: "e".repeat(64),
                mime: "image/png",
                size: 10,
                name: "gone.png",
              },
            },
          ],
        },
      ],
      { inlineImages: true },
    );
    expect(inline.content).toEqual([
      { type: "text", text: "[Image attachment unavailable: gone.png]" },
    ]);
  });
});

describe("externalize / rehydrate", () => {
  it("externalizes message parts and editorState without mutating input", () => {
    const history = historyWithImage();
    const snapshot = JSON.stringify(history);

    const externalized = externalizeHistoryAttachments(history);

    expect(JSON.stringify(history)).toBe(snapshot);
    const content = externalized[0].message.content as any[];
    expect(content[0]).toEqual({ type: "text", text: "look" });
    expect(content[1].type).toBe("attachment");
    expect(content[1].attachment.kind).toBe("image");
    expect(content[1].attachment.ref).toMatch(/^[a-f0-9]{64}$/);
    expect(JSON.stringify(externalized)).not.toContain("base64");

    const src = externalized[0].editorState.content[0].content[1].attrs.src;
    expect(src).toBe(attachmentUri(content[1].attachment.ref));
  });

  it("rehydrates editorState URIs back to data URLs, message parts untouched", () => {
    const externalized = externalizeHistoryAttachments(historyWithImage());
    const rehydrated = rehydrateEditorStateAttachments(externalized);

    const src = rehydrated[0].editorState.content[0].content[1].attrs.src;
    expect(src).toBe(PNG_DATA_URL);
    // Message content stays a reference; it materializes at send time.
    const content = rehydrated[0].message.content as any[];
    expect(content[1].type).toBe("attachment");
    // Input not mutated.
    expect(externalized[0].editorState.content[0].content[1].attrs.src).toMatch(
      /^tnt-attachment:\/\//,
    );
  });

  it("keeps the URI when the stored file is missing", () => {
    const history: ChatHistoryItem[] = [
      {
        message: { role: "user", content: "hi" },
        contextItems: [],
        editorState: {
          type: "doc",
          content: [
            {
              type: "image",
              attrs: { src: attachmentUri("f".repeat(64)) },
            },
          ],
        },
      },
    ];
    const rehydrated = rehydrateEditorStateAttachments(history);
    expect(rehydrated[0].editorState.content[0].attrs.src).toBe(
      attachmentUri("f".repeat(64)),
    );
  });

  it("leaves non-data imageUrls and plain history alone", () => {
    const history: ChatHistoryItem[] = [
      {
        message: {
          role: "user",
          content: [
            {
              type: "imageUrl",
              imageUrl: { url: "https://example.com/a.png" },
            },
          ],
        },
        contextItems: [],
      },
    ];
    expect(externalizeHistoryAttachments(history)).toEqual(history);
  });
});

describe("without a store backend (browser/GUI)", () => {
  it("renders path refs, placeholders hash refs, keeps inline content", () => {
    setAttachmentStoreBackend(null);
    try {
      const [message] = materializeMessages([
        {
          role: "user",
          content: [
            {
              type: "attachment",
              attachment: {
                kind: "image",
                path: "/tmp/shot.png",
                mime: "image/png",
                size: 10,
                name: "shot.png",
              },
            },
            {
              type: "attachment",
              attachment: {
                kind: "image",
                ref: "a".repeat(64),
                mime: "image/png",
                size: 10,
                name: "stored.png",
              },
            },
          ],
        },
      ]);
      expect(message.content).toEqual([
        { type: "text", text: "[Image: /tmp/shot.png]" },
        { type: "text", text: "[Image attachment unavailable: stored.png]" },
      ]);

      const history = historyWithImage();
      expect(externalizeHistoryAttachments(history)).toEqual(history);
      expect(rehydrateEditorStateAttachments(history)).toEqual(history);
    } finally {
      registerAttachmentStoreBackend();
    }
  });
});
