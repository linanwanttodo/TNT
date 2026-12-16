import { spawn } from "child_process";
import { randomUUID } from "crypto";
import fs from "fs";
import os from "os";
import path from "path";

import type { ChatHistoryItem, Session } from "core/index.js";
import { afterEach, beforeEach, describe, expect, it } from "vitest";

import {
  InvalidSessionIdError,
  getLegacySessionPath,
  getLegacySessionScopedDir,
  getLegacySessionsListPath,
  getSessionDir,
  getSessionLeasePath,
  getSessionRoot,
  getSessionSnapshotPath,
  getSessionsTrashDir,
  getTranscriptPath,
} from "./paths.js";
import { SessionLeaseError, SessionStoreError, sessionStore } from "./store.js";
import { Transcript } from "./transcript.js";

let previousGlobalDir: string | undefined;
let previousCliTest: string | undefined;
let previousSnapshotEvery: string | undefined;
let previousMaxBytes: string | undefined;
let testRoot: string;

function user(text: string): ChatHistoryItem {
  return {
    message: { role: "user", content: text },
    contextItems: [],
  } as ChatHistoryItem;
}

function assistant(text: string): ChatHistoryItem {
  return {
    message: { role: "assistant", content: text },
    contextItems: [],
  } as ChatHistoryItem;
}

function toolMessage(): ChatHistoryItem {
  return {
    message: { role: "assistant", content: "" },
    contextItems: [],
    toolCallStates: [{ toolCallId: "call-1", status: "calling", output: [] }],
  } as unknown as ChatHistoryItem;
}

function makeSession(
  history: ChatHistoryItem[],
  overrides: Partial<Session> = {},
): Session {
  return {
    sessionId: randomUUID(),
    title: "Test Session",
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

function contents(session: Session): string[] {
  return session.history.map((item) => String(item.message.content));
}

beforeEach(() => {
  previousGlobalDir = process.env.TNT_GLOBAL_DIR;
  previousCliTest = process.env.TNT_TEST;
  previousSnapshotEvery = process.env.TNT_SESSION_SNAPSHOT_EVERY;
  previousMaxBytes = process.env.TNT_SESSION_MAX_BYTES;
  delete process.env.TNT_SESSION_SNAPSHOT_EVERY;
  delete process.env.TNT_SESSION_MAX_BYTES;
  testRoot = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-session-store-"));
  // The override stays set: clearAll() removes the whole sessions root, and
  // unsetting the override here once aimed it at the operator's real
  // ~/.tnt/sessions and deleted every real conversation with it.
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
  if (previousCliTest === undefined) delete process.env.TNT_TEST;
  else process.env.TNT_TEST = previousCliTest;
  if (previousSnapshotEvery === undefined)
    delete process.env.TNT_SESSION_SNAPSHOT_EVERY;
  else process.env.TNT_SESSION_SNAPSHOT_EVERY = previousSnapshotEvery;
  if (previousMaxBytes === undefined) delete process.env.TNT_SESSION_MAX_BYTES;
  else process.env.TNT_SESSION_MAX_BYTES = previousMaxBytes;
});

describe("SessionStore", () => {
  it("round-trips a session through an append-only transcript", () => {
    const session = makeSession([user("hello"), assistant("hi")]);
    sessionStore.ensureSession(session, {
      source: "acp",
      persistEmpty: true,
    });

    const loaded = sessionStore.load(session.sessionId);

    expect(loaded?.origin).toBe("v2");
    expect(contents(loaded!.session)).toEqual(["hello", "hi"]);
    expect(loaded?.meta.source).toBe("acp");
    expect(loaded?.meta.title).toBe("Test Session");
    expect(fs.existsSync(getTranscriptPath(session.sessionId))).toBe(true);
  });

  it("appends new messages without rewriting earlier lines", () => {
    const session = makeSession([user("one")]);
    sessionStore.ensureSession(session, { persistEmpty: true });
    const first = fs.readFileSync(
      getTranscriptPath(session.sessionId),
      "utf-8",
    );

    const next = {
      ...session,
      history: [...session.history, assistant("two")],
    };
    sessionStore.sync(next);

    const after = fs.readFileSync(
      getTranscriptPath(session.sessionId),
      "utf-8",
    );
    expect(after.startsWith(first)).toBe(true);
    expect(contents(sessionStore.load(session.sessionId)!.session)).toEqual([
      "one",
      "two",
    ]);
    expect(sessionStore.getMeta(session.sessionId)?.entryCount).toBe(2);
  });

  it("records a tool-state change as a patch and projects it on load", () => {
    const call = toolMessage();
    const session = makeSession([user("run"), call]);
    sessionStore.ensureSession(session, { persistEmpty: true });

    const updated = {
      ...call,
      toolCallStates: [
        {
          toolCallId: "call-1",
          status: "done",
          output: [{ content: "result", name: "Tool Result" }],
        },
      ],
    } as unknown as ChatHistoryItem;
    sessionStore.sync({ ...session, history: [session.history[0], updated] });

    const loaded = sessionStore.load(session.sessionId)!;
    expect(loaded.session.history[1]?.toolCallStates?.[0]?.status).toBe("done");
    const raw = fs.readFileSync(getTranscriptPath(session.sessionId), "utf-8");
    expect(raw).toContain('"type":"message-patch"');
  });

  it("still patches when the update arrived through the transcript's replace", () => {
    const call = toolMessage();
    const session = makeSession([user("run"), call]);
    sessionStore.ensureSession(session, { persistEmpty: true });

    // ChatHistoryService.updateToolCallState copies the message and hands the
    // whole list back through Transcript.replace. That path used to give the
    // copy a fresh id, so the store saw a different message and wrote a full
    // snapshot - hundreds of megabytes over one long session.
    const transcript = new Transcript();
    transcript.replace(session.history, "load");
    const updated = {
      ...transcript.snapshot()[1]!,
      toolCallStates: [
        {
          toolCallId: "call-1",
          status: "done",
          output: [{ content: "result", name: "Tool Result" }],
        },
      ],
    } as unknown as ChatHistoryItem;
    transcript.replace([transcript.snapshot()[0]!, updated], "sync");

    sessionStore.sync({ ...session, history: transcript.snapshot() });

    const raw = fs.readFileSync(getTranscriptPath(session.sessionId), "utf-8");
    expect(raw).toContain('"type":"message-patch"');
    expect(raw).not.toContain('"type":"snapshot"');
    expect(contents(sessionStore.load(session.sessionId)!.session)).toEqual([
      "run",
      "",
    ]);
  });

  it("appends a compaction record but keeps the older bodies", () => {
    const first = user("one");
    const second = assistant("two");
    const third = user("three");
    const session = makeSession([first, second, third]);
    sessionStore.ensureSession(session, { persistEmpty: true });

    const summary = {
      ...user("summary"),
      conversationSummary: "summary",
    } as ChatHistoryItem;
    const compacted = {
      ...session,
      history: [summary, third],
    };
    sessionStore.sync(compacted);

    const loaded = sessionStore.load(session.sessionId)!;
    expect(contents(loaded.session)).toEqual(["summary", "three"]);
    const raw = fs.readFileSync(getTranscriptPath(session.sessionId), "utf-8");
    expect(raw).toContain('"type":"compaction"');
    expect(raw).toContain('"content":"one"');
    expect(raw).toContain('"content":"two"');
  });

  it("rewinds to a message and clears to an empty transcript", () => {
    const first = user("one");
    const second = assistant("two");
    const session = makeSession([first, second]);
    sessionStore.ensureSession(session, { persistEmpty: true });

    sessionStore.sync({ ...session, history: [first] });
    expect(contents(sessionStore.load(session.sessionId)!.session)).toEqual([
      "one",
    ]);

    sessionStore.sync({ ...session, history: [] });
    expect(contents(sessionStore.load(session.sessionId)!.session)).toEqual([]);
  });

  it("lists by cwd, hides subagents, and can include empty sessions", () => {
    const projectA = makeSession([user("a")], {
      workspaceDirectory: "/project-a",
    });
    const projectB = makeSession([user("b")], {
      workspaceDirectory: "/project-b",
    });
    const child = makeSession([user("child")], {
      workspaceDirectory: "/project-a",
      parentSessionId: projectA.sessionId,
      subagentType: "Explore",
    });
    const empty = makeSession([], { workspaceDirectory: "/project-a" });

    for (const session of [projectA, projectB, child]) {
      sessionStore.ensureSession(session, { persistEmpty: true });
    }
    sessionStore.ensureSession(empty, {
      source: "acp",
      persistEmpty: true,
    });

    expect(
      sessionStore.list({ cwd: "/project-a" }).map((meta) => meta.sessionId),
    ).toEqual([projectA.sessionId]);
    expect(
      sessionStore
        .list({ cwd: "/project-a", includeEmpty: true })
        .map((meta) => meta.sessionId)
        .sort(),
    ).toEqual([projectA.sessionId, empty.sessionId].sort());
    expect(
      sessionStore
        .list({ parentSessionId: projectA.sessionId, includeSubagents: true })
        .map((meta) => meta.sessionId),
    ).toEqual([child.sessionId]);
  });

  it("refuses a live lease and replaces a stale one", () => {
    const session = makeSession([user("leased")]);
    sessionStore.ensureSession(session, { persistEmpty: true });
    const lock = getSessionLeasePath(session.sessionId);

    // An alive foreign pid, not `1`: init answers to signal 0 on Linux, but on
    // Windows there is no process 1 and the lease looked stale, so the case
    // asserted a refusal that the platform could not see.
    const holder = spawn(process.execPath, [
      "-e",
      "setInterval(() => {}, 1000)",
    ]);
    holder.unref();
    fs.writeFileSync(
      lock,
      JSON.stringify({
        pid: holder.pid,
        writerId: "another-process",
        startedAt: new Date().toISOString(),
      }),
    );
    try {
      expect(() => sessionStore.acquireLease(session.sessionId)).toThrow(
        SessionLeaseError,
      );
    } finally {
      holder.kill();
    }

    fs.writeFileSync(
      lock,
      JSON.stringify({
        pid: 2 ** 31 - 1,
        writerId: "dead-process",
        startedAt: new Date().toISOString(),
      }),
    );
    sessionStore.acquireLease(session.sessionId);
    sessionStore.releaseLease(session.sessionId);
    expect(fs.existsSync(lock)).toBe(false);
  });

  it("hides a session another live process is writing from a resume list", () => {
    const session = makeSession([user("busy")]);
    sessionStore.ensureSession(session, { persistEmpty: true });
    const lock = getSessionLeasePath(session.sessionId);
    const holder = spawn(process.execPath, [
      "-e",
      "setInterval(() => {}, 1000)",
    ]);
    holder.unref();
    fs.writeFileSync(
      lock,
      JSON.stringify({
        pid: holder.pid,
        writerId: "another-window",
        startedAt: new Date().toISOString(),
      }),
    );
    try {
      expect(
        sessionStore
          .list({ cwd: process.cwd(), excludeLeased: true })
          .map((meta) => meta.sessionId),
      ).toEqual([]);
      expect(
        sessionStore.list({ cwd: process.cwd() }).map((meta) => meta.sessionId),
      ).toContain(session.sessionId);
    } finally {
      holder.kill();
    }
  });

  it("rejects path-shaped session ids", () => {
    expect(() => sessionStore.load("../escape")).toThrow(InvalidSessionIdError);
    expect(() => sessionStore.delete("a/b")).toThrow(InvalidSessionIdError);
  });

  it("fails closed on a corrupt transcript", () => {
    const sessionId = randomUUID();
    fs.mkdirSync(getSessionRoot(sessionId), { recursive: true });
    fs.writeFileSync(getTranscriptPath(sessionId), "[]\n");

    expect(() => sessionStore.load(sessionId)).toThrow(SessionStoreError);
  });

  it("reads a legacy flat session and migrates it on the first save", () => {
    const sessionId = `legacy-${randomUUID()}`;
    const legacy = makeSession([user("old")], { sessionId, title: "Legacy" });
    fs.writeFileSync(getLegacySessionPath(sessionId), JSON.stringify(legacy));
    fs.writeFileSync(
      getLegacySessionsListPath(),
      JSON.stringify([
        {
          sessionId,
          title: "Legacy",
          workspaceDirectory: legacy.workspaceDirectory,
          dateCreated: Date.now(),
        },
      ]),
    );

    const loaded = sessionStore.load(sessionId)!;
    expect(loaded.origin).toBe("legacy");
    expect(contents(loaded.session)).toEqual(["old"]);

    sessionStore.sync({ ...loaded.session, history: [user("new")] });

    expect(fs.existsSync(getTranscriptPath(sessionId))).toBe(true);
    expect(fs.existsSync(getLegacySessionPath(sessionId))).toBe(false);
    expect(fs.existsSync(`${getLegacySessionPath(sessionId)}.legacy`)).toBe(
      true,
    );
    expect(sessionStore.load(sessionId)?.origin).toBe("v2");
  });

  it("deletes the transcript, sidecars and legacy row together", () => {
    const session = makeSession([user("delete me")]);
    sessionStore.ensureSession(session, { persistEmpty: true });
    fs.mkdirSync(path.join(getSessionRoot(session.sessionId), "tool-results"), {
      recursive: true,
    });
    fs.writeFileSync(
      path.join(getSessionRoot(session.sessionId), "tool-results", "x.txt"),
      "x",
    );
    fs.mkdirSync(getLegacySessionScopedDir("tool-results", session.sessionId), {
      recursive: true,
    });
    fs.writeFileSync(
      getLegacySessionsListPath(),
      JSON.stringify([{ sessionId: session.sessionId }]),
    );

    sessionStore.delete(session.sessionId);

    expect(fs.existsSync(getSessionRoot(session.sessionId))).toBe(false);
    expect(
      fs.existsSync(
        getLegacySessionScopedDir("tool-results", session.sessionId),
      ),
    ).toBe(false);
    expect(fs.readFileSync(getLegacySessionsListPath(), "utf-8")).toBe("[]");
  });

  // Deletion is a rename into the trash, not an unlink: the request that
  // wiped a whole real session directory once was one `rmSync` away from
  // being unrecoverable, so a delete the user asked for stays restorable
  // until the trash prunes it.
  it("moves a deleted session into the trash with its transcript intact", () => {
    const session = makeSession([user("recover me later")]);
    sessionStore.ensureSession(session, { persistEmpty: true });

    sessionStore.delete(session.sessionId);

    const trashDirs = fs
      .readdirSync(getSessionsTrashDir(), { withFileTypes: true })
      .filter((entry) => entry.isDirectory());
    expect(trashDirs.length).toBe(1);
    const trashed = path.join(getSessionsTrashDir(), trashDirs[0].name);
    const transcript = fs.readFileSync(
      path.join(trashed, "session.jsonl"),
      "utf-8",
    );
    expect(transcript).toContain("recover me later");
    expect(fs.existsSync(getSessionRoot(session.sessionId))).toBe(false);
  });

  it("skips the metadata rewrite when a sync changes nothing", () => {
    const session = makeSession([user("one")]);
    sessionStore.ensureSession(session, { persistEmpty: true });

    const metaPath = path.join(getSessionRoot(session.sessionId), "meta.json");
    const before = fs.readFileSync(metaPath, "utf-8");
    const metaStat = fs.statSync(metaPath);

    sessionStore.sync({ ...session });
    sessionStore.sync({ ...session });

    // A redundant save must not touch the cache: no mtime churn, no updatedAt
    // drift, and the on-disk bytes stay exactly what the first write left.
    const after = fs.readFileSync(metaPath, "utf-8");
    const afterStat = fs.statSync(metaPath);
    expect(after).toBe(before);
    expect(afterStat.mtimeMs).toBe(metaStat.mtimeMs);
    expect(sessionStore.getMeta(session.sessionId)?.updatedAt).toBe(
      JSON.parse(before).updatedAt,
    );
  });

  it("projects a long log into snapshot.json and loads the tail", () => {
    process.env.TNT_SESSION_SNAPSHOT_EVERY = "2";
    const first = user("one");
    const session = makeSession([first]);
    sessionStore.ensureSession(session, { persistEmpty: true });

    sessionStore.sync({ ...session, history: [first, assistant("two")] });
    expect(fs.existsSync(getSessionSnapshotPath(session.sessionId))).toBe(
      false,
    );

    sessionStore.sync({
      ...session,
      history: [first, assistant("two"), user("three")],
    });
    const snapshotPath = getSessionSnapshotPath(session.sessionId);
    expect(fs.existsSync(snapshotPath)).toBe(true);
    const snapshot = JSON.parse(fs.readFileSync(snapshotPath, "utf-8"));
    expect(snapshot.version).toBe(1);
    expect(snapshot.history).toHaveLength(3);
    expect(snapshot.transcriptBytes).toBe(
      fs.statSync(getTranscriptPath(session.sessionId)).size,
    );

    // Written after the projection, so loading must merge the tail into it.
    sessionStore.sync({
      ...session,
      history: [first, assistant("two"), user("three"), assistant("four")],
    });
    expect(contents(sessionStore.load(session.sessionId)!.session)).toEqual([
      "one",
      "two",
      "three",
      "four",
    ]);

    // A damaged projection costs a full replay, never the session.
    fs.writeFileSync(snapshotPath, "{not json");
    expect(contents(sessionStore.load(session.sessionId)!.session)).toEqual([
      "one",
      "two",
      "three",
      "four",
    ]);
  });

  it("rewinds to the common ancestor instead of snapshotting a divergence", () => {
    const first = user("one");
    const second = assistant("two");
    const session = makeSession([first, second]);
    sessionStore.ensureSession(session, { persistEmpty: true });

    const edited = assistant("two edited");
    const added = user("three");
    sessionStore.sync({ ...session, history: [first, edited, added] });

    const raw = fs.readFileSync(getTranscriptPath(session.sessionId), "utf-8");
    expect(raw).toContain('"type":"rewind"');
    expect(raw).not.toContain('"type":"snapshot"');
    expect(contents(sessionStore.load(session.sessionId)!.session)).toEqual([
      "one",
      "two edited",
      "three",
    ]);
  });

  it("compacts a transcript over the size cap and drops superseded bodies", () => {
    process.env.TNT_SESSION_MAX_BYTES = "4096";
    const session = makeSession([user("one")]);
    sessionStore.ensureSession(session, { persistEmpty: true });

    const transcript = getTranscriptPath(session.sessionId);
    const padding = Array.from({ length: 80 }, (_, index) =>
      JSON.stringify({
        type: "noise",
        index,
        pad: "x".repeat(200),
      }),
    ).join("\n");
    fs.appendFileSync(transcript, `${padding}\n`);
    const before = fs.statSync(transcript).size;
    expect(before).toBeGreaterThan(4096);

    sessionStore.sync({
      ...session,
      history: [user("one"), assistant("two")],
    });

    expect(fs.statSync(transcript).size).toBeLessThan(before);
    expect(fs.existsSync(getSessionSnapshotPath(session.sessionId))).toBe(
      false,
    );
    expect(contents(sessionStore.load(session.sessionId)!.session)).toEqual([
      "one",
      "two",
    ]);
  });

  it("refuses a session whose visible history is over the size cap", () => {
    process.env.TNT_SESSION_MAX_BYTES = "200";
    const session = makeSession([user("x".repeat(500))]);
    sessionStore.ensureSession(session, { persistEmpty: true });

    expect(() =>
      sessionStore.sync({
        ...session,
        history: [user("x".repeat(500)), assistant("y".repeat(500))],
      }),
    ).toThrow(expect.objectContaining({ code: "TOO_LARGE" }));
  });

  it("loads a 100k-message session within the documented bound", () => {
    const history: ChatHistoryItem[] = [];
    for (let index = 0; index < 100_000; index += 1) {
      history.push(
        index % 2 === 0
          ? user(`question ${index}`)
          : assistant(`answer ${index}`),
      );
    }
    const session = makeSession(history);
    sessionStore.ensureSession(session, { persistEmpty: true });

    const started = Date.now();
    const loaded = sessionStore.load(session.sessionId)!;
    const elapsed = Date.now() - started;

    expect(loaded.session.history).toHaveLength(100_000);
    expect(elapsed).toBeLessThan(15_000);
  });
});
