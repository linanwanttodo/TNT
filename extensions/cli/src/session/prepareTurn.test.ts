import fs from "fs";
import os from "os";
import path from "path";

import type { ChatHistoryItem, Session } from "core/index.js";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const constructSystemMessage = vi.hoisted(() =>
  vi.fn(async () => "SYSTEM PROMPT"),
);
vi.mock("core/agent/systemMessage.js", () => ({ constructSystemMessage }));

import { prepareTurn, requestHistory } from "core/session/prepareTurn.js";

let previousGlobalDir: string | undefined;
let testRoot: string;

function user(text: string): ChatHistoryItem {
  return {
    message: { role: "user", content: text },
    contextItems: [],
  } as ChatHistoryItem;
}

function system(text: string): ChatHistoryItem {
  return {
    message: { role: "system", content: text },
    contextItems: [],
  } as ChatHistoryItem;
}

function makeSession(history: ChatHistoryItem[]): Session {
  return {
    sessionId: `prepare-${Math.random().toString(36).slice(2)}`,
    title: "Untitled Session",
    workspaceDirectory: process.cwd(),
    history,
  } as Session;
}

beforeEach(() => {
  previousGlobalDir = process.env.TNT_GLOBAL_DIR;
  testRoot = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-prepare-turn-"));
  process.env.TNT_GLOBAL_DIR = testRoot;
  constructSystemMessage.mockClear();
});

afterEach(() => {
  fs.rmSync(testRoot, { recursive: true, force: true });
  if (previousGlobalDir === undefined) delete process.env.TNT_GLOBAL_DIR;
  else process.env.TNT_GLOBAL_DIR = previousGlobalDir;
});

describe("prepareTurn", () => {
  it("seeds the system message once and keeps it out of the request", async () => {
    const session = makeSession([user("hello")]);

    const first = await prepareTurn({
      session,
      seedSystemMessage: { mode: "default", rules: [], headless: true },
    });

    expect(constructSystemMessage).toHaveBeenCalledTimes(1);
    expect(first.systemMessage).toBe("SYSTEM PROMPT");
    expect(first.history.map((item) => item.message.role)).toEqual(["user"]);
    expect(session.history[0]?.message.role).toBe("system");

    const second = await prepareTurn({
      session,
      seedSystemMessage: { mode: "default", rules: [], headless: true },
    });

    expect(constructSystemMessage).toHaveBeenCalledTimes(1);
    expect(second.systemMessage).toBe("SYSTEM PROMPT");
    expect(session.history).toHaveLength(2);
  });

  it("reports a resumed session and strips an existing system item", async () => {
    const session = makeSession([system("OLD PROMPT"), user("again")]);

    const prepared = await prepareTurn({ session });

    expect(constructSystemMessage).not.toHaveBeenCalled();
    expect(prepared.resumed).toBe(true);
    expect(prepared.systemMessage).toBe("OLD PROMPT");
    expect(prepared.history).toHaveLength(1);
  });

  it("uses the caller's request history after compaction", async () => {
    const session = makeSession([system("PROMPT"), user("one"), user("two")]);

    const prepared = await prepareTurn({
      session,
      history: [user("two")],
    });

    expect(prepared.history.map((item) => item.message.content)).toEqual([
      "two",
    ]);
  });

  it("leaves a request history without a system item untouched", () => {
    const history = [user("one")];
    expect(requestHistory(history)).toEqual(history);
    expect(requestHistory(history)).toBe(history);
  });

  it("creates a session when none is given", async () => {
    const prepared = await prepareTurn({
      initialHistory: [user("new conversation")],
      create: { persistEmpty: true },
    });

    expect(prepared.session.history).toHaveLength(1);
    expect(prepared.history.map((item) => item.message.content)).toEqual([
      "new conversation",
    ]);
  });
});
