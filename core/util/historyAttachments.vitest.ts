import fs from "fs";
import os from "os";
import path from "path";

import { afterAll, beforeAll, describe, expect, it } from "vitest";

let globalDir: string;
let attachmentsDir: string;
let historyManager: typeof import("./history.js").default;

const PNG_DATA_URL = `data:image/png;base64,${Buffer.from("fake-png").toString("base64")}`;

beforeAll(async () => {
  globalDir = fs.mkdtempSync(path.join(os.tmpdir(), "core-history-att-"));
  attachmentsDir = path.join(globalDir, "attachments");
  process.env.TNT_GLOBAL_DIR = globalDir;
  process.env.TNT_ATTACHMENTS_DIR = attachmentsDir;
  const sessionDir = path.join(globalDir, "sessions");
  fs.mkdirSync(sessionDir, { recursive: true });
  fs.writeFileSync(path.join(sessionDir, "sessions.json"), "[]");
  ({ default: historyManager } = await import("./history.js"));
});

afterAll(() => {
  delete process.env.TNT_ATTACHMENTS_DIR;
  fs.rmSync(globalDir, { recursive: true, force: true });
});

describe("HistoryManager attachment externalization", () => {
  it("saves refs instead of base64 and rehydrates editorState on load", () => {
    const session = {
      sessionId: "att-session",
      title: "Attachments",
      workspaceDirectory: process.cwd(),
      history: [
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
            content: [{ type: "image", attrs: { src: PNG_DATA_URL } }],
          },
        },
      ],
    };
    const snapshot = JSON.stringify(session);

    historyManager.save(session as never);

    // Caller's object untouched.
    expect(JSON.stringify(session)).toBe(snapshot);

    const written = fs.readFileSync(
      path.join(globalDir, "sessions", "att-session.json"),
      "utf-8",
    );
    expect(written).not.toContain("base64");
    const parsed = JSON.parse(written);
    expect(parsed.history[0].message.content[1].type).toBe("attachment");
    expect(parsed.history[0].editorState.content[0].attrs.src).toMatch(
      /^tnt-attachment:\/\/[a-f0-9]{64}$/,
    );

    const loaded = historyManager.load("att-session") as any;
    // Editor thumbnail is a data URL again; message stays a ref.
    expect(loaded.history[0].editorState.content[0].attrs.src).toBe(
      PNG_DATA_URL,
    );
    expect(loaded.history[0].message.content[1].type).toBe("attachment");
  });

  it("still loads an old session with inline base64", () => {
    const sessionDir = path.join(globalDir, "sessions");
    fs.writeFileSync(
      path.join(sessionDir, "legacy.json"),
      JSON.stringify({
        sessionId: "legacy",
        title: "Legacy",
        workspaceDirectory: "",
        history: [
          {
            message: {
              role: "user",
              content: [
                { type: "imageUrl", imageUrl: { url: PNG_DATA_URL } },
              ],
            },
            contextItems: [],
          },
        ],
      }),
    );
    const loaded = historyManager.load("legacy") as any;
    expect(loaded.history[0].message.content[0].imageUrl.url).toBe(
      PNG_DATA_URL,
    );
  });
});
