import { describe, expect, it } from "vitest";

import { MeetingRoom } from "./room.js";
import type { MemberRunner } from "./types.js";

const members = [
  { id: "a", name: "explore", role: "explore" },
  { id: "b", name: "verify", role: "verification" },
];

function scriptedRunner(
  replies: Record<string, string>,
  seenPrompts: string[] = [],
): MemberRunner {
  return async (member, prompt) => {
    seenPrompts.push(prompt);
    return {
      body: replies[member.id] ?? `${member.name} report`,
      sessionId: `session-${member.id}`,
      usage: { tokens: 100, usd: 0.01 },
      processLog: `TOOLLOG-${member.id}: ran secret-command --flag`,
    };
  };
}

describe("MeetingRoom", () => {
  it("broadcasts, collects report bodies and pins board markers", async () => {
    const room = new MeetingRoom({
      topic: "Ship the parser?",
      members,
      runner: scriptedRunner({
        a: "Parser is ready.\nFINDING: tests cover the edge cases",
        b: "One gap remains.\nTODO: add fuzz case",
      }),
    });
    await room.start();
    const snap = room.snapshot();
    expect(snap.round).toBe(1);
    expect(snap.messages.map((m) => m.authorId)).toEqual(["host", "a", "b"]);
    expect(snap.board.findings).toEqual(["tests cover the edge cases"]);
    expect(snap.board.todos).toEqual(["add fuzz case"]);
    expect(snap.budget.spentTokens).toBe(200);
    expect(snap.members.every((m) => m.sessionId)).toBe(true);
  });

  it("never syncs process logs into other members' context", async () => {
    const prompts: string[] = [];
    const room = new MeetingRoom({
      topic: "Topic",
      members,
      runner: scriptedRunner({}, prompts),
    });
    await room.start();
    await room.review();
    // Round 2 prompts contain round 1 bodies but no tool process detail.
    const reviewPrompts = prompts.slice(2);
    expect(reviewPrompts).toHaveLength(2);
    for (const prompt of reviewPrompts) {
      expect(prompt).toContain("report");
      expect(prompt).not.toContain("TOOLLOG");
      expect(prompt).not.toContain("secret-command");
    }
    // Process is still inspectable per member, outside the room.
    expect(room.processLogOf("a")).toContain("TOOLLOG-a");
    expect(JSON.stringify(room.snapshot())).not.toContain("TOOLLOG");
  });

  it("@mentions target only named members; no mention means everyone", async () => {
    const calls: string[] = [];
    const runner: MemberRunner = async (member) => {
      calls.push(member.id);
      return { body: "ok" };
    };
    const room = new MeetingRoom({ topic: "T", members, runner });
    await room.start();
    calls.length = 0;
    await room.hostSay("@verify please recheck the gap");
    expect(calls).toEqual(["b"]);
    calls.length = 0;
    await room.hostSay("everyone update");
    expect(calls.sort()).toEqual(["a", "b"]);
  });

  it("enforces round and budget limits before dispatch", async () => {
    let calls = 0;
    const runner: MemberRunner = async () => {
      calls += 1;
      return { body: "ok", usage: { usd: 0.6 } };
    };
    const room = new MeetingRoom({
      topic: "T",
      members,
      runner,
      maxRounds: 10,
      maxUsd: 1,
    });
    await room.start(); // spends $1.20 across two members
    const afterFirst = calls;
    await room.hostSay("more");
    expect(calls).toBe(afterFirst);
    expect(
      room.snapshot().messages.some((m) => m.body.includes("budget reached")),
    ).toBe(true);
  });

  it("stop aborts every in-flight member and blocks later rounds", async () => {
    const aborted: string[] = [];
    const runner: MemberRunner = (member, _prompt, signal) =>
      new Promise((_resolve, reject) => {
        signal.addEventListener("abort", () => {
          aborted.push(member.id);
          reject(new Error("aborted"));
        });
      });
    const room = new MeetingRoom({ topic: "T", members, runner });
    const running = room.start();
    await new Promise((r) => setTimeout(r, 10));
    room.stop();
    await running;
    expect(aborted.sort()).toEqual(["a", "b"]);
    expect(room.snapshot().phase).toBe("stopped");
    await expect(room.hostSay("again")).rejects.toThrow("stopped");
  });

  it("caps oversized bodies and summarizes to done", async () => {
    const room = new MeetingRoom({
      topic: "T",
      members,
      runner: scriptedRunner({ a: "x".repeat(40_000), b: "short" }),
    });
    await room.start();
    const big = room.snapshot().messages.find((m) => m.authorId === "a");
    expect(big?.body).toContain("body truncated");
    expect(new TextEncoder().encode(big?.body).length).toBeLessThan(17_000);
    await room.summarize("b");
    expect(room.snapshot().phase).toBe("done");
  });

  it("member failure is reported in-room without killing the meeting", async () => {
    const runner: MemberRunner = async (member) => {
      if (member.id === "a") throw new Error("model unavailable");
      return { body: "fine" };
    };
    const room = new MeetingRoom({ topic: "T", members, runner });
    await room.start();
    const snap = room.snapshot();
    expect(snap.members.find((m) => m.id === "a")?.status).toBe("failed");
    expect(
      snap.messages.some((m) => m.body.includes("model unavailable")),
    ).toBe(true);
    expect(snap.messages.some((m) => m.body === "fine")).toBe(true);
  });
});
