import fs from "fs";
import os from "os";
import path from "path";

import type { ChatHistoryItem } from "core/index.js";
import {
  clearCheckpoints,
  restoreFilesAfterMessage,
  snapshotBeforeWrite,
} from "core/session/checkpoints.js";
import { getSessionRoot } from "core/session/paths.js";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const state = vi.hoisted(() => ({
  sessionId: "checkpoint-session",
  history: [] as ChatHistoryItem[],
}));

vi.mock("core/engine/context.js", () => ({
  registerDefaultEngineServices: () => {},
  engineServices: () => ({
    chatHistory: { getHistory: () => state.history },
  }),
}));
vi.mock("core/session/index.js", () => ({
  getCurrentSessionId: () => state.sessionId,
}));

let testRoot: string;
let previousGlobalDir: string | undefined;
let file: string;

function user(text: string): ChatHistoryItem {
  return { message: { role: "user", content: text }, contextItems: [] };
}

beforeEach(() => {
  previousGlobalDir = process.env.TNT_GLOBAL_DIR;
  testRoot = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-checkpoints-"));
  process.env.TNT_GLOBAL_DIR = testRoot;
  file = path.join(testRoot, "work.txt");
  fs.writeFileSync(file, "original");
  state.history = [user("one")];
});

afterEach(() => {
  fs.rmSync(testRoot, { recursive: true, force: true });
  if (previousGlobalDir === undefined) delete process.env.TNT_GLOBAL_DIR;
  else process.env.TNT_GLOBAL_DIR = previousGlobalDir;
});

describe("file checkpoints", () => {
  it("keeps the first bytes of a turn and restores them on rewind", () => {
    snapshotBeforeWrite(file);
    fs.writeFileSync(file, "first edit");
    snapshotBeforeWrite(file);
    fs.writeFileSync(file, "second edit");

    // A second user turn edits again; its checkpoint starts from "second edit".
    state.history = [user("one"), user("two")];
    snapshotBeforeWrite(file);
    fs.writeFileSync(file, "third edit");

    const restored = restoreFilesAfterMessage(state.sessionId, 0);
    expect(restored.restored).toEqual([file]);
    expect(fs.readFileSync(file, "utf-8")).toBe("original");
  });

  it("deletes a file that the turn created", () => {
    const created = path.join(testRoot, "created.txt");
    snapshotBeforeWrite(created);
    fs.writeFileSync(created, "new file");

    const result = restoreFilesAfterMessage(state.sessionId, 0);
    expect(result.deleted).toEqual([created]);
    expect(fs.existsSync(created)).toBe(false);
  });

  it("keeps a checkpoint whose restore failed so a later rewind can retry", () => {
    snapshotBeforeWrite(file);
    fs.rmSync(file);
    fs.mkdirSync(file);
    fs.writeFileSync(path.join(file, "blocker"), "x");

    const failed = restoreFilesAfterMessage(state.sessionId, 0);
    expect(failed.restored).toEqual([]);

    fs.rmSync(file, { recursive: true, force: true });
    const retried = restoreFilesAfterMessage(state.sessionId, 0);
    expect(retried.restored).toEqual([file]);
    expect(fs.readFileSync(file, "utf-8")).toBe("original");
  });

  it("writes the checkpoint file under the session root", () => {
    snapshotBeforeWrite(file);
    expect(
      fs.existsSync(
        path.join(getSessionRoot(state.sessionId), "checkpoints.json"),
      ),
    ).toBe(true);

    clearCheckpoints(state.sessionId);
    expect(
      fs.existsSync(
        path.join(getSessionRoot(state.sessionId), "checkpoints.json"),
      ),
    ).toBe(false);
  });
});
