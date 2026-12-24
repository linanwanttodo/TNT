import { randomUUID } from "crypto";
import fs from "fs";
import os from "os";
import path from "path";

import type { ChatHistoryItem, Session, ToolCallState } from "core/index.js";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import {
  getSessionDir,
  getSessionRoot,
  getTranscriptPath,
} from "core/session/paths.js";
import {
  INTERRUPTED_TOOL_RESULT_CONTENT,
  repairDanglingToolCalls,
} from "core/session/repairDanglingToolCalls.js";
import {
  META_WRITE_THROTTLE_MS,
  STATE_SYNC_DEBOUNCE_MS,
  sessionStore,
} from "core/session/store.js";

let previousGlobalDir: string | undefined;
let previousCliTest: string | undefined;
let testRoot: string;

function user(text: string): ChatHistoryItem {
  return {
    message: { role: "user", content: text },
    contextItems: [],
  } as ChatHistoryItem;
}

function toolState(
  index: number,
  overrides: Partial<ToolCallState> = {},
): ToolCallState {
  return {
    toolCallId: `call-${index}`,
    toolCall: {
      id: `call-${index}`,
      type: "function",
      function: {
        name: "Read",
        arguments: JSON.stringify({ path: `/tmp/file-${index}.txt` }),
      },
    },
    status: "generated",
    parsedArgs: { path: `/tmp/file-${index}.txt` },
    ...overrides,
  } as ToolCallState;
}

function assistantWithStates(states: ToolCallState[]): ChatHistoryItem {
  return {
    message: { role: "assistant", content: "working on it" },
    contextItems: [],
    toolCallStates: states,
  } as unknown as ChatHistoryItem;
}

function makeSession(
  history: ChatHistoryItem[],
  overrides: Partial<Session> = {},
): Session {
  return {
    sessionId: randomUUID(),
    title: "Write Amplification",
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

function transcriptLines(sessionId: string): Array<Record<string, any>> {
  return fs
    .readFileSync(getTranscriptPath(sessionId), "utf-8")
    .trim()
    .split("\n")
    .map((line) => JSON.parse(line));
}

function transcriptBytes(sessionId: string): number {
  return fs.statSync(getTranscriptPath(sessionId)).size;
}

beforeEach(() => {
  previousGlobalDir = process.env.TNT_GLOBAL_DIR;
  previousCliTest = process.env.TNT_TEST;
  testRoot = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-session-writes-"));
  process.env.TNT_GLOBAL_DIR = testRoot;
  delete process.env.TNT_TEST;
  expect(getSessionDir()).toBe(path.join(testRoot, "sessions"));
  sessionStore.clearAll();
});

afterEach(() => {
  vi.useRealTimers();
  sessionStore.releaseAll();
  fs.rmSync(testRoot, { recursive: true, force: true });
  if (previousGlobalDir === undefined) delete process.env.TNT_GLOBAL_DIR;
  else process.env.TNT_GLOBAL_DIR = previousGlobalDir;
  if (previousCliTest === undefined) delete process.env.TNT_TEST;
  else process.env.TNT_TEST = previousCliTest;
});

describe("field-level message patches", () => {
  it("keeps a 20-call parallel batch within twice its logical size", () => {
    const batchSize = 20;
    const outputFor = (index: number) => `result-${index}-` + "x".repeat(2_000);
    const states = Array.from({ length: batchSize }, (_, index) =>
      toolState(index),
    );
    const assistant = assistantWithStates(states);
    const session = makeSession([user("run the batch"), assistant]);
    sessionStore.ensureSession(session, { persistEmpty: true });

    // Every call flips to `calling` first: that is live-process state and
    // must not append anything.
    let current: ChatHistoryItem = {
      ...assistant,
      toolCallStates: states.map((state) => ({
        ...state,
        status: "calling" as const,
      })),
    };
    const bytesBeforeCalling = transcriptBytes(session.sessionId);
    sessionStore.sync({ ...session, history: [session.history[0], current] });
    expect(transcriptBytes(session.sessionId)).toBe(bytesBeforeCalling);

    // Results land one at a time, as parallel tools finish.
    for (let index = 0; index < batchSize; index += 1) {
      current = {
        ...current,
        toolCallStates: current.toolCallStates!.map((state, position) =>
          position === index
            ? {
                ...state,
                status: "done" as const,
                output: [
                  {
                    content: outputFor(index),
                    name: "Tool Result",
                    description: "Tool execution result",
                  },
                ],
              }
            : state,
        ),
      };
      sessionStore.sync({
        ...session,
        history: [session.history[0], current],
      });
    }

    const logicalBytes =
      "run the batch".length +
      "working on it".length +
      states.reduce(
        (sum, state) =>
          sum + JSON.stringify(state.toolCall.function.arguments).length,
        0,
      ) +
      Array.from({ length: batchSize }, (_, index) => outputFor(index)).reduce(
        (sum, output) => sum + output.length,
        0,
      );
    expect(transcriptBytes(session.sessionId)).toBeLessThanOrEqual(
      logicalBytes * 2,
    );

    const raw = fs.readFileSync(getTranscriptPath(session.sessionId), "utf-8");
    expect(raw).not.toContain('"status":"calling"');
    const patches = transcriptLines(session.sessionId).filter(
      (record) => record.type === "message-patch",
    );
    expect(patches).toHaveLength(batchSize);
    for (const patch of patches) {
      // Field-level: no whole item, and exactly the one finished call.
      expect(patch.item).toBeUndefined();
      expect(patch.toolCallStatePatches).toHaveLength(1);
      expect(Object.keys(patch.toolCallStatePatches[0].fields).sort()).toEqual([
        "output",
        "status",
      ]);
    }

    const loaded = sessionStore.load(session.sessionId)!;
    const loadedStates = loaded.session.history[1].toolCallStates!;
    expect(loadedStates.map((state) => state.status)).toEqual(
      Array(batchSize).fill("done"),
    );
    expect(loadedStates[19].output?.[0].content).toBe(outputFor(19));
  });

  it("replays added, removed, reordered states and field removals", () => {
    const assistant = {
      ...assistantWithStates([toolState(1), toolState(2), toolState(3)]),
      userText: "shown to the user",
    } as ChatHistoryItem;
    const session = makeSession([user("go"), assistant]);
    sessionStore.ensureSession(session, { persistEmpty: true });

    const updated = {
      ...assistant,
      userText: undefined,
      reasoning: { active: false, text: "thought", startAt: 1, endAt: 2 },
      toolCallStates: [
        toolState(3),
        toolState(4, { status: "done", output: [] }),
        { ...toolState(1), permissionRequestId: "req-1" },
      ],
    } as unknown as ChatHistoryItem;
    sessionStore.sync({ ...session, history: [session.history[0], updated] });
    sessionStore.flushPending(session.sessionId);

    const loaded = sessionStore.load(session.sessionId)!;
    const item = loaded.session.history[1];
    expect(item.toolCallStates?.map((state) => state.toolCallId)).toEqual([
      "call-3",
      "call-4",
      "call-1",
    ]);
    expect(item.toolCallStates?.[2].permissionRequestId).toBe("req-1");
    expect(item.userText).toBeUndefined();
    expect(item.reasoning?.text).toBe("thought");
  });

  it("still replays legacy whole-item patches and calling states", () => {
    const sessionId = randomUUID();
    fs.mkdirSync(getSessionRoot(sessionId), { recursive: true });
    const legacyItem = {
      message: { role: "assistant", content: "old" },
      contextItems: [],
      toolCallStates: [
        {
          toolCallId: "call-1",
          toolCall: {
            id: "call-1",
            type: "function",
            function: { name: "Read", arguments: "{}" },
          },
          status: "done",
          parsedArgs: {},
          output: [{ content: "legacy result", name: "Tool Result" }],
        },
        {
          toolCallId: "call-2",
          toolCall: {
            id: "call-2",
            type: "function",
            function: { name: "Read", arguments: "{}" },
          },
          status: "calling",
          parsedArgs: {},
        },
      ],
    };
    const records = [
      {
        type: "session",
        version: 2,
        sessionId,
        createdAt: "2026-01-01T00:00:00.000Z",
        cwd: process.cwd(),
        title: "Legacy",
        source: "cli",
      },
      {
        type: "message",
        messageId: "msg-1",
        parentId: null,
        timestamp: "2026-01-01T00:00:01.000Z",
        item: { message: { role: "user", content: "hi" }, contextItems: [] },
      },
      {
        type: "message",
        messageId: "msg-2",
        parentId: "msg-1",
        timestamp: "2026-01-01T00:00:02.000Z",
        item: {
          message: { role: "assistant", content: "" },
          contextItems: [],
          toolCallStates: [],
        },
      },
      // The pre-field-level patch shape: the whole replacement item.
      {
        type: "message-patch",
        messageId: "msg-2",
        timestamp: "2026-01-01T00:00:03.000Z",
        item: legacyItem,
      },
    ];
    fs.writeFileSync(
      getTranscriptPath(sessionId),
      records.map((record) => JSON.stringify(record)).join("\n") + "\n",
    );

    const loaded = sessionStore.load(sessionId)!;
    const states = loaded.session.history[1].toolCallStates!;
    expect(states[0].status).toBe("done");
    expect(states[0].output?.[0].content).toBe("legacy result");
    // A persisted `calling` from an old transcript reads back unfinished,
    // and the resume repair closes it as interrupted.
    expect(states[1].status).toBe("generated");
    const repaired = repairDanglingToolCalls(loaded.session.history);
    const repairedState = repaired[1].toolCallStates![1];
    expect(repairedState.status).toBe("errored");
    expect(repairedState.output?.[0].content).toBe(
      INTERRUPTED_TOOL_RESULT_CONTENT,
    );
  });

  it("a crash while calling resumes as an interrupted call", () => {
    const assistant = assistantWithStates([toolState(1)]);
    const session = makeSession([user("go"), assistant]);
    sessionStore.ensureSession(session, { persistEmpty: true });

    const calling = {
      ...assistant,
      toolCallStates: [{ ...toolState(1), status: "calling" as const }],
    };
    sessionStore.sync({ ...session, history: [session.history[0], calling] });

    const loaded = sessionStore.load(session.sessionId)!;
    expect(loaded.session.history[1].toolCallStates?.[0].status).toBe(
      "generated",
    );
    const repaired = repairDanglingToolCalls(loaded.session.history);
    expect(repaired[1].toolCallStates?.[0].status).toBe("errored");
  });
});

describe("sync coalescing", () => {
  it("merges state-only syncs for the debounce window", () => {
    vi.useFakeTimers();
    const session = makeSession([user("hello")]);
    sessionStore.ensureSession(session, { persistEmpty: true });
    const before = transcriptBytes(session.sessionId);

    sessionStore.sync({ ...session, title: "First rename" });
    vi.advanceTimersByTime(STATE_SYNC_DEBOUNCE_MS - 50);
    sessionStore.sync({ ...session, title: "Second rename" });
    vi.advanceTimersByTime(STATE_SYNC_DEBOUNCE_MS - 50);
    expect(transcriptBytes(session.sessionId)).toBe(before);

    vi.advanceTimersByTime(50);
    const infos = transcriptLines(session.sessionId).filter(
      (record) => record.type === "session-info",
    );
    // One merged record, carrying the latest title.
    expect(infos).toHaveLength(2);
    expect(infos[1].title).toBe("Second rename");
    expect(sessionStore.load(session.sessionId)?.session.title).toBe(
      "Second rename",
    );
  });

  it("a reverted state change cancels the pending write", () => {
    vi.useFakeTimers();
    const session = makeSession([user("hello")]);
    sessionStore.ensureSession(session, { persistEmpty: true });
    const before = transcriptBytes(session.sessionId);

    sessionStore.sync({ ...session, title: "Temporary" });
    sessionStore.sync({ ...session });
    vi.advanceTimersByTime(STATE_SYNC_DEBOUNCE_MS * 2);

    expect(transcriptBytes(session.sessionId)).toBe(before);
  });

  it("tool results append immediately and carry deferred state", () => {
    vi.useFakeTimers();
    const assistant = assistantWithStates([toolState(1)]);
    const session = makeSession([user("go"), assistant]);
    sessionStore.ensureSession(session, { persistEmpty: true });

    sessionStore.sync({ ...session, title: "Deferred title" });
    const done = {
      ...assistant,
      toolCallStates: [
        {
          ...toolState(1),
          status: "done" as const,
          output: [
            {
              content: "result",
              name: "Tool Result",
              description: "Tool execution result",
            },
          ],
        },
      ],
    };
    sessionStore.sync({
      ...session,
      title: "Deferred title",
      history: [session.history[0], done],
    });

    const records = transcriptLines(session.sessionId);
    expect(
      records.some(
        (record) =>
          record.type === "message-patch" &&
          record.toolCallStatePatches?.[0]?.fields?.status === "done",
      ),
    ).toBe(true);
    expect(
      records.some(
        (record) =>
          record.type === "session-info" && record.title === "Deferred title",
      ),
    ).toBe(true);

    const bytes = transcriptBytes(session.sessionId);
    vi.advanceTimersByTime(STATE_SYNC_DEBOUNCE_MS * 2);
    expect(transcriptBytes(session.sessionId)).toBe(bytes);
  });

  it("flushes deferred state on lease release and on read-back", () => {
    vi.useFakeTimers();
    const session = makeSession([user("hello")]);
    sessionStore.ensureSession(session, { persistEmpty: true });
    sessionStore.acquireLease(session.sessionId);

    sessionStore.sync({ ...session, title: "Before switch" });
    sessionStore.releaseLease(session.sessionId);
    expect(
      transcriptLines(session.sessionId).some(
        (record) => record.title === "Before switch",
      ),
    ).toBe(true);

    sessionStore.sync({ ...session, title: "Before read" });
    expect(sessionStore.load(session.sessionId)?.session.title).toBe(
      "Before read",
    );
  });

  it("throttles meta.json rewrites and flushes them at the window end", () => {
    vi.useFakeTimers();
    const session = makeSession([user("one")]);
    sessionStore.ensureSession(session, { persistEmpty: true });
    const metaPath = path.join(getSessionRoot(session.sessionId), "meta.json");
    const readMeta = () => JSON.parse(fs.readFileSync(metaPath, "utf-8"));
    expect(readMeta().entryCount).toBe(1);

    // A content append inside the throttle window does not rewrite meta.
    sessionStore.sync({
      ...session,
      history: [...session.history, user("two")],
    });
    expect(readMeta().entryCount).toBe(1);

    vi.advanceTimersByTime(META_WRITE_THROTTLE_MS);
    expect(readMeta().entryCount).toBe(2);

    // A read in this process flushes a throttled meta instead of answering
    // from the stale cache.
    const loaded = sessionStore.load(session.sessionId)!.session;
    sessionStore.sync({
      ...loaded,
      history: [...loaded.history, user("three")],
    });
    expect(readMeta().entryCount).toBe(2);
    expect(sessionStore.getMeta(session.sessionId)?.entryCount).toBe(3);
    expect(readMeta().entryCount).toBe(3);
  });
});
