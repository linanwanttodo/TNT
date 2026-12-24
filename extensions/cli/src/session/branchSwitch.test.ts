import { randomUUID } from "crypto";
import fs from "fs";
import os from "os";
import path from "path";

import type { ChatHistoryItem, Session } from "core/index.js";
import { afterEach, beforeEach, describe, expect, it } from "vitest";

import { moveToTreeEntry } from "./branchSwitch.js";
import { getSessionDir, getTranscriptPath } from "core/session/paths.js";
import { sessionStore } from "core/session/store.js";

import {
  clearSession,
  getCurrentSession,
  updateSessionHistory,
} from "core/session/index.js";

let previousGlobalDir: string | undefined;
let previousTestSessionId: string | undefined;
let testRoot: string;

function user(text: string): ChatHistoryItem {
  return { message: { role: "user", content: text }, contextItems: [] };
}

function assistant(text: string): ChatHistoryItem {
  return { message: { role: "assistant", content: text }, contextItems: [] };
}

function contents(history: readonly ChatHistoryItem[]): string[] {
  return history.map((item) => String(item.message.content));
}

/** A session with two turns and an abandoned sibling branch. */
function branchedSession(): Session {
  clearSession();
  const session = getCurrentSession();
  const first = user("one");
  updateSessionHistory([first, assistant("two")]);
  // Editing reuses the surviving turn, as the composer's edit path does; a
  // fresh object would be a new message and not the same entry.
  updateSessionHistory([first, assistant("two again")]);
  return session;
}

function carryWith(text: string) {
  return async (): Promise<ChatHistoryItem> => ({
    message: { role: "assistant", content: text },
    contextItems: [],
  });
}

beforeEach(() => {
  previousGlobalDir = process.env.TNT_GLOBAL_DIR;
  previousTestSessionId = process.env.TNT_TEST_SESSION_ID;
  testRoot = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-branch-switch-"));
  process.env.TNT_GLOBAL_DIR = testRoot;
  process.env.TNT_TEST_SESSION_ID = "branch-switch-test";
  expect(getSessionDir()).toBe(path.join(testRoot, "sessions"));
  sessionStore.clearAll();
  clearSession();
});

afterEach(() => {
  sessionStore.releaseAll();
  clearSession();
  fs.rmSync(testRoot, { recursive: true, force: true });
  if (previousGlobalDir === undefined) delete process.env.TNT_GLOBAL_DIR;
  else process.env.TNT_GLOBAL_DIR = previousGlobalDir;
  if (previousTestSessionId === undefined)
    delete process.env.TNT_TEST_SESSION_ID;
  else process.env.TNT_TEST_SESSION_ID = previousTestSessionId;
});

describe("moveToTreeEntry", () => {
  it("continues from an earlier entry with a summary of the branch it left", async () => {
    const session = branchedSession();
    const tree = sessionStore.readTree(session.sessionId)!;
    const root = tree.nodes[0];

    const result = await moveToTreeEntry({
      targetId: root.id,
      carryBranch: carryWith("the other branch tried an answer"),
    });

    expect(contents(result.history)).toEqual([
      "one",
      expect.stringContaining("the other branch tried an answer"),
    ]);
    expect(result.summarized).toBe(1);
    expect(result.summaryError).toBeUndefined();
    // The live session and the transcript agree on the new position.
    expect(contents(getCurrentSession().history)).toEqual(
      contents(result.history),
    );
    expect(
      contents(sessionStore.load(session.sessionId)!.session.history),
    ).toEqual(contents(result.history));
  });

  it("makes the next turn continue from the summary", async () => {
    const session = branchedSession();
    const tree = sessionStore.readTree(session.sessionId)!;

    const result = await moveToTreeEntry({
      targetId: tree.nodes[0].id,
      carryBranch: carryWith("brief"),
    });
    updateSessionHistory([...result.history, user("new direction")]);

    const loaded = sessionStore.load(session.sessionId)!.session.history;
    expect(contents(loaded).slice(-1)).toEqual(["new direction"]);
    const after = sessionStore.readTree(session.sessionId)!;
    const last = after.nodes[after.nodes.length - 1];
    const brief = after.nodes.find((node) => node.branchSummary)!;
    expect(last.parentId).toBe(brief.id);
    expect(contents(loaded)).toHaveLength(3);
  });

  it("keeps the abandoned branch readable and can return to it", async () => {
    const session = branchedSession();
    const tree = sessionStore.readTree(session.sessionId)!;
    const abandonedLeaf = tree.leafId!;

    await moveToTreeEntry({
      targetId: tree.nodes[0].id,
      carryBranch: carryWith("brief"),
    });
    const back = await moveToTreeEntry({
      targetId: abandonedLeaf,
      mode: "derive",
    });

    expect(contents(back.history)).toEqual(["one", "two again"]);
  });

  it("derives without a summary or a model", async () => {
    const session = branchedSession();
    const tree = sessionStore.readTree(session.sessionId)!;

    const result = await moveToTreeEntry({
      targetId: tree.nodes[0].id,
      mode: "derive",
    });

    expect(contents(result.history)).toEqual(["one"]);
    expect(result.summarized).toBe(0);
    expect(sessionStore.readTree(session.sessionId)!.nodes).toHaveLength(3);
  });

  it("moves anyway when the branch cannot be summarized", async () => {
    const session = branchedSession();
    const tree = sessionStore.readTree(session.sessionId)!;

    const result = await moveToTreeEntry({
      targetId: tree.nodes[0].id,
      carryBranch: async () => {
        throw new Error("provider is down");
      },
    });

    expect(contents(result.history)).toEqual(["one"]);
    expect(result.summarized).toBe(0);
    expect(result.summaryError).toBe("provider is down");
  });

  it("says so when no model is available to summarize", async () => {
    const session = branchedSession();
    const tree = sessionStore.readTree(session.sessionId)!;

    const result = await moveToTreeEntry({ targetId: tree.nodes[0].id });

    expect(result.summaryError).toBeDefined();
    expect(contents(result.history)).toEqual(["one"]);
  });

  it("refuses to move when the conversation changed under it", async () => {
    const session = branchedSession();
    const tree = sessionStore.readTree(session.sessionId)!;

    await expect(
      moveToTreeEntry({
        targetId: tree.nodes[0].id,
        carryBranch: async () => {
          // A turn landed while the summary was being written.
          updateSessionHistory([user("interrupting turn")]);
          return assistant("brief");
        },
      }),
    ).rejects.toThrow(/changed/i);
  });

  it("refuses an entry that is not in the session", async () => {
    branchedSession();
    await expect(moveToTreeEntry({ targetId: "msg-missing" })).rejects.toThrow(
      /msg-missing/,
    );
  });

  it("branches a session still stored in the flat format", async () => {
    const sessionId = randomUUID();
    fs.mkdirSync(getSessionDir(), { recursive: true });
    process.env.TNT_TEST_SESSION_ID = sessionId;
    clearSession();
    const history = [user("legacy one"), assistant("legacy two")];
    fs.writeFileSync(
      path.join(getSessionDir(), `${sessionId}.json`),
      JSON.stringify({
        sessionId,
        title: "legacy",
        workspaceDirectory: process.cwd(),
        history,
      }),
    );

    const tree = sessionStore.readTree(sessionId)!;
    expect(tree.nodes).toHaveLength(2);

    const target = tree.nodes[0].id;
    sessionStore.ensureSession(getCurrentSession(), { persistEmpty: true });
    const result = await moveToTreeEntry({ targetId: target, mode: "derive" });

    expect(contents(result.history)).toEqual(["legacy one"]);
    // The first write converts the file, as any other write would.
    expect(fs.existsSync(getTranscriptPath(sessionId))).toBe(true);
    expect(
      fs.existsSync(path.join(getSessionDir(), `${sessionId}.json.legacy`)),
    ).toBe(true);
  });
});
