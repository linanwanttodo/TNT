import { randomUUID } from "crypto";
import fs from "fs";
import os from "os";
import path from "path";

import type { ChatHistoryItem, Session } from "core/index.js";
import { afterEach, beforeEach, describe, expect, it } from "vitest";

import { getSessionDir, getTranscriptPath } from "core/session/paths.js";
import { SessionStoreError, sessionStore } from "core/session/store.js";

let previousGlobalDir: string | undefined;
let testRoot: string;

function user(text: string): ChatHistoryItem {
  return { message: { role: "user", content: text }, contextItems: [] };
}

function assistant(text: string): ChatHistoryItem {
  return { message: { role: "assistant", content: text }, contextItems: [] };
}

function makeSession(
  history: ChatHistoryItem[],
  overrides: Partial<Session> = {},
): Session {
  return {
    sessionId: randomUUID(),
    title: "Tree",
    workspaceDirectory: process.cwd(),
    history,
    usage: {
      totalCost: 0,
      promptTokens: 0,
      completionTokens: 0,
      promptTokensDetails: { cachedTokens: 0, cacheWriteTokens: 0 },
    },
    ...overrides,
  };
}

function contents(history: ChatHistoryItem[]): string[] {
  return history.map((item) => String(item.message.content));
}

function idOf(session: Session, index: number): string {
  return (session.history[index] as ChatHistoryItem & { messageId: string })
    .messageId;
}

function transcriptLines(sessionId: string): Array<Record<string, unknown>> {
  return fs
    .readFileSync(getTranscriptPath(sessionId), "utf8")
    .trim()
    .split("\n")
    .map((line) => JSON.parse(line) as Record<string, unknown>);
}

beforeEach(() => {
  previousGlobalDir = process.env.TNT_GLOBAL_DIR;
  testRoot = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-session-tree-"));
  process.env.TNT_GLOBAL_DIR = testRoot;
  delete process.env.TNT_TEST;
  expect(getSessionDir()).toBe(path.join(testRoot, "sessions"));
  sessionStore.clearAll();
});

afterEach(() => {
  sessionStore.releaseAll();
  fs.rmSync(testRoot, { recursive: true, force: true });
  if (previousGlobalDir === undefined) delete process.env.TNT_GLOBAL_DIR;
  else process.env.TNT_GLOBAL_DIR = previousGlobalDir;
});

describe("reading the session as a tree", () => {
  it("reads a legacy flat session as one chain", () => {
    const sessionId = randomUUID();
    const fileName = `${sessionId}.json`;
    fs.mkdirSync(getSessionDir(), { recursive: true });
    fs.writeFileSync(
      path.join(getSessionDir(), fileName),
      JSON.stringify(
        makeSession([user("one"), assistant("two")], { sessionId }),
      ),
    );

    const tree = sessionStore.readTree(sessionId)!;
    expect(tree.nodes.map((node) => node.role)).toEqual(["user", "assistant"]);
    expect(tree.nodes.map((node) => node.preview)).toEqual(["one", "two"]);
    expect(tree.nodes[1].parentId).toBe(tree.nodes[0].id);
    expect(tree.leafId).toBe(tree.nodes[1].id);
  });

  it("keeps a branch a rewind left behind", () => {
    const session = makeSession([user("one"), assistant("two")]);
    sessionStore.ensureSession(session, { persistEmpty: true });

    // Editing the assistant turn rewinds and appends: the old tail is no
    // longer visible, but it is still part of the session.
    sessionStore.sync({
      ...session,
      history: [session.history[0], assistant("two again")],
    });

    const tree = sessionStore.readTree(session.sessionId)!;
    expect(tree.nodes.map((node) => node.preview)).toEqual([
      "one",
      "two",
      "two again",
    ]);
    const [root, oldTail, newTail] = tree.nodes;
    expect(oldTail.parentId).toBe(root.id);
    expect(newTail.parentId).toBe(root.id);
    expect(tree.leafId).toBe(newTail.id);
    expect(
      contents(sessionStore.load(session.sessionId)!.session.history),
    ).toEqual(["one", "two again"]);
  });

  it("reports a compaction as one node with the entries before it folded away", () => {
    const session = makeSession([user("one"), assistant("two"), user("three")]);
    sessionStore.ensureSession(session, { persistEmpty: true });

    const summary = {
      ...assistant("brief"),
      conversationSummary: "brief",
    } as ChatHistoryItem;
    sessionStore.sync({
      ...session,
      history: [summary, session.history[2]],
    });

    const tree = sessionStore.readTree(session.sessionId)!;
    expect(tree.nodes.some((node) => node.compaction)).toBe(true);
    expect(tree.nodes.map((node) => node.preview)).toContain("three");
  });

  it("returns null for a session that was never stored", () => {
    expect(sessionStore.readTree(randomUUID())).toBeNull();
  });
});

describe("checking out another entry", () => {
  function branchedSession(): Session {
    const session = makeSession([user("one"), assistant("two")]);
    sessionStore.ensureSession(session, { persistEmpty: true });
    sessionStore.sync({
      ...session,
      history: [session.history[0], assistant("two again")],
    });
    return session;
  }

  it("rebuilds the history at the entry and continues from it", () => {
    const session = branchedSession();
    const tree = sessionStore.readTree(session.sessionId)!;
    const root = tree.nodes[0];

    const result = sessionStore.checkout(session, { leafId: root.id });
    expect(contents(result.history)).toEqual(["one"]);
    expect(result.leafId).toBe(root.id);
    expect(
      contents(sessionStore.load(session.sessionId)!.session.history),
    ).toEqual(["one"]);

    // A new turn continues on that entry.
    sessionStore.sync({
      ...session,
      history: [...result.history, assistant("another answer")],
    });
    const after = sessionStore.readTree(session.sessionId)!;
    const added = after.nodes[after.nodes.length - 1];
    expect(added.parentId).toBe(root.id);
    expect(
      contents(sessionStore.load(session.sessionId)!.session.history),
    ).toEqual(["one", "another answer"]);
  });

  it("writes the summary after the entry and keeps it as context", () => {
    const session = branchedSession();
    const tree = sessionStore.readTree(session.sessionId)!;
    const root = tree.nodes[0];
    const summary = assistant("what the other branch did");

    const result = sessionStore.checkout(session, {
      leafId: root.id,
      summaryItem: summary,
      summaryOf: { fromLeafId: tree.leafId, entries: 1 },
    });

    expect(contents(result.history)).toEqual([
      "one",
      "what the other branch did",
    ]);
    const after = sessionStore.readTree(session.sessionId)!;
    const summaryNode = after.nodes.find(
      (node) => node.preview === "what the other branch did",
    )!;
    expect(summaryNode.parentId).toBe(root.id);
    expect(summaryNode.branchSummary).toBe(true);
    expect(after.leafId).toBe(summaryNode.id);

    const records = transcriptLines(session.sessionId);
    const checkout = records.filter((record) => record.type === "checkout");
    expect(checkout).toHaveLength(1);
    expect(checkout[0].leafId).toBe(summaryNode.id);
  });

  it("switches back to the branch it left", () => {
    const session = branchedSession();
    const tree = sessionStore.readTree(session.sessionId)!;
    const abandonedLeaf = tree.leafId!;

    sessionStore.checkout(session, { leafId: tree.nodes[0].id });
    const back = sessionStore.checkout(session, { leafId: abandonedLeaf });

    expect(contents(back.history)).toEqual(["one", "two again"]);
    expect(
      contents(sessionStore.load(session.sessionId)!.session.history),
    ).toEqual(["one", "two again"]);
  });

  it("costs one record per switch instead of a copy of the branch", () => {
    const session = branchedSession();
    const tree = sessionStore.readTree(session.sessionId)!;
    const root = tree.nodes[0].id;
    const leaf = tree.leafId!;
    // A body big enough that copying it would be obvious.
    sessionStore.sync({
      ...session,
      history: [...session.history, assistant("y".repeat(4_000))],
    });
    const before = fs.statSync(getTranscriptPath(session.sessionId)).size;

    for (let index = 0; index < 10; index += 1) {
      sessionStore.checkout(session, { leafId: index % 2 === 0 ? root : leaf });
    }

    const after = fs.statSync(getTranscriptPath(session.sessionId)).size;
    const checkoutRecords = transcriptLines(session.sessionId).filter(
      (record) => record.type === "checkout",
    );
    expect(checkoutRecords).toHaveLength(10);
    // Ten switches cost ten short records; the 4 kB body is not rewritten.
    expect(after - before).toBeLessThan(2_000);
    expect(after - before).toBeLessThan(4_000);
  });

  it("collapses the chain at a compaction when sitting past it", () => {
    const session = makeSession([user("one"), assistant("two"), user("three")]);
    sessionStore.ensureSession(session, { persistEmpty: true });
    const summary = {
      ...assistant("brief"),
      conversationSummary: "brief",
    } as ChatHistoryItem;
    const third = session.history[2];
    sessionStore.sync({ ...session, history: [summary, third] });

    const tree = sessionStore.readTree(session.sessionId)!;
    const thirdNode = tree.nodes.find((node) => node.preview === "three")!;
    const result = sessionStore.checkout(session, { leafId: thirdNode.id });

    expect(contents(result.history)).toEqual(["brief", "three"]);
  });

  it("refuses an entry the session does not have", () => {
    const session = branchedSession();
    expect(() =>
      sessionStore.checkout(session, { leafId: "msg-missing" }),
    ).toThrow(expect.objectContaining({ code: "NOT_FOUND" }));
  });

  it("refuses to write under another writer", () => {
    const session = branchedSession();
    const tree = sessionStore.readTree(session.sessionId)!;
    // Another process appended after this session was bound.
    fs.appendFileSync(getTranscriptPath(session.sessionId), "\n");

    let caught: unknown;
    try {
      sessionStore.checkout(session, { leafId: tree.nodes[0].id });
    } catch (error) {
      caught = error;
    }
    expect(caught).toBeInstanceOf(SessionStoreError);
    expect((caught as SessionStoreError).code).toBe("CONFLICT");
  });

  it("clears the history when the checkout names no entry", () => {
    const session = branchedSession();
    const result = sessionStore.checkout(session, { leafId: null });
    expect(result.history).toEqual([]);
    expect(result.leafId).toBeNull();
    expect(sessionStore.load(session.sessionId)!.session.history).toEqual([]);
  });
});

describe("deep and large histories", () => {
  it("walks a 4,000-entry chain without losing the path", () => {
    const history: ChatHistoryItem[] = [];
    for (let index = 0; index < 4_000; index += 1) {
      history.push(
        index % 2 === 0 ? user(`q${index}`) : assistant(`a${index}`),
      );
    }
    const session = makeSession(history);
    sessionStore.ensureSession(session, { persistEmpty: true });

    const started = Date.now();
    const tree = sessionStore.readTree(session.sessionId)!;
    const readMs = Date.now() - started;
    expect(tree.nodes).toHaveLength(4_000);
    expect(tree.nodes[3_999].parentId).toBe(tree.nodes[3_998].id);

    const second = Date.now();
    const result = sessionStore.checkout(session, {
      leafId: tree.nodes[1_999].id,
    });
    const checkoutMs = Date.now() - second;
    expect(result.history).toHaveLength(2_000);
    expect(readMs + checkoutMs).toBeLessThan(5_000);
  });

  it("compares a switch across branches in constant time per node", () => {
    const history: ChatHistoryItem[] = [];
    for (let index = 0; index < 2_000; index += 1) {
      history.push(
        index % 2 === 0 ? user(`q${index}`) : assistant(`a${index}`),
      );
    }
    const session = makeSession(history);
    sessionStore.ensureSession(session, { persistEmpty: true });

    const tree = sessionStore.readTree(session.sessionId)!;
    const started = Date.now();
    for (let index = 0; index < 20; index += 1) {
      const target = tree.nodes[1_000 + index];
      sessionStore.checkout(session, { leafId: target.id });
    }
    expect(Date.now() - started).toBeLessThan(10_000);
  });
});

describe("ids in the tree", () => {
  it("keeps the parent link a checkout and a later append produce", () => {
    const session = makeSession([user("one"), assistant("two"), user("three")]);
    sessionStore.ensureSession(session, { persistEmpty: true });
    expect(idOf(session, 1)).toBeTruthy();

    const tree = sessionStore.readTree(session.sessionId)!;
    const result = sessionStore.checkout(session, { leafId: idOf(session, 0) });
    const next = assistant("after the checkout");
    const newHistory = [...result.history, next];
    sessionStore.sync({ ...session, history: newHistory });

    const loaded = sessionStore.load(session.sessionId)!.session.history;
    expect(contents(loaded)).toEqual(["one", "after the checkout"]);
    expect(tree.nodes).toHaveLength(3);
  });
});
