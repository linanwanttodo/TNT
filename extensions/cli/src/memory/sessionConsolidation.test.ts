import fs from "fs";
import os from "os";
import path from "path";

import type { ChatHistoryItem } from "core/index.js";
import {
  consolidationStateFile,
  modelCallsOn,
  readConsolidationState,
} from "core/memory/consolidationStore.js";
import { globalMemoryDir, projectMemoryDir } from "core/memory/locations.js";
import { scanMemoryDirs } from "core/memory/scan.js";
import { afterEach, beforeEach, describe, expect, it } from "vitest";

import {
  consolidateSession,
  sessionMessagesFromHistory,
} from "./sessionConsolidation.js";

let root: string;
let home: string;
let cwd: string;

beforeEach(() => {
  root = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-consolidate-cli-"));
  home = path.join(root, "home");
  cwd = path.join(root, "project");
  fs.mkdirSync(home, { recursive: true });
  fs.mkdirSync(cwd, { recursive: true });
});

afterEach(() => {
  fs.rmSync(root, { recursive: true, force: true });
});

const item = (
  role: "user" | "assistant",
  content: unknown,
  extra: Partial<ChatHistoryItem> = {},
): ChatHistoryItem =>
  ({
    message: { role, content },
    contextItems: [],
    ...extra,
  }) as ChatHistoryItem;

describe("session messages for consolidation", () => {
  it("keeps the visible conversation and what the user typed", () => {
    const messages = sessionMessagesFromHistory([
      item("user", "hook notes\nremember that CI uses forks", {
        userText: "remember that CI uses forks",
      }),
      item("user", "hidden", { hidden: true }),
      item("assistant", "Sure, I will remember that."),
      item("assistant", [
        { type: "text", text: "part one" },
        { type: "text", text: "part two" },
      ]),
    ] as ChatHistoryItem[]);
    expect(messages).toEqual([
      { role: "user", text: "remember that CI uses forks" },
      { role: "assistant", text: "Sure, I will remember that." },
      { role: "assistant", text: "part one\npart two" },
    ]);
  });
});

describe("consolidating a session", () => {
  it("writes an explicitly remembered fact with its source session", async () => {
    const summary = await consolidateSession({
      cwd,
      home,
      sessionId: "s-1",
      trigger: "background",
      now: new Date("2026-12-24T10:00:00Z"),
      messages: [
        {
          role: "user",
          text: "Please remember that integration tests need the forks pool.",
        },
      ],
    });
    expect(summary.added).toBe(1);
    expect(summary.modelUsed).toBe(false);

    const scanned = scanMemoryDirs(
      [{ dir: projectMemoryDir(cwd), scope: "project" }],
      { today: "2026-12-24" },
    );
    expect(scanned.headers).toHaveLength(1);
    expect(scanned.headers[0]?.source).toBe("session:s-1");

    const second = await consolidateSession({
      cwd,
      home,
      sessionId: "s-1",
      trigger: "background",
      now: new Date("2026-12-24T10:01:00Z"),
      messages: [
        {
          role: "user",
          text: "Please remember that integration tests need the forks pool.",
        },
      ],
    });
    expect(second.added).toBe(0);
    expect(second.skipped).toBe(1);
  });

  it("routes a personal preference to the global store", async () => {
    await consolidateSession({
      cwd,
      home,
      trigger: "manual",
      messages: [
        { role: "user", text: "Remember that I prefer tabs over spaces." },
      ],
    });
    const global = scanMemoryDirs(
      [{ dir: globalMemoryDir(home), scope: "global" }],
      {
        today: "2026-12-24",
      },
    );
    const project = scanMemoryDirs(
      [{ dir: projectMemoryDir(cwd), scope: "project" }],
      {
        today: "2026-12-24",
      },
    );
    expect(global.headers).toHaveLength(1);
    expect(project.headers).toHaveLength(0);
  });

  it("uses the small-model pass when a port is given and records the call", async () => {
    const seen: string[] = [];
    const summary = await consolidateSession({
      cwd,
      home,
      sessionId: "s-2",
      trigger: "manual",
      now: new Date("2026-12-24T10:00:00Z"),
      messages: [
        {
          role: "user",
          text: "The CI runner keeps running out of memory with the default pool.",
        },
      ],
      distill: async (request) => {
        seen.push(request.user);
        return '[{"description":"CI runs out of memory with the default pool","body":"Use --pool=forks on CI.","type":"project","tags":["ci"]}]';
      },
    });
    expect(summary.modelUsed).toBe(true);
    expect(summary.added).toBe(1);
    expect(seen[0]).toContain("The CI runner keeps running out of memory");
    expect(modelCallsOn(consolidationStateFile(home), "2026-12-24")).toBe(1);
    expect(
      readConsolidationState(consolidationStateFile(home)).runs[0]?.source,
    ).toBe("model");
  });

  it("keeps the rule pass when the model call fails", async () => {
    const summary = await consolidateSession({
      cwd,
      home,
      trigger: "background",
      messages: [{ role: "user", text: "Always use pnpm in this repository." }],
      distill: async () => {
        throw new Error("model unavailable");
      },
    });
    expect(summary.modelUsed).toBe(false);
    expect(summary.added).toBe(1);
  });
});
