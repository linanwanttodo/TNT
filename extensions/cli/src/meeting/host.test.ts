import type { MemberRunner } from "core/meeting/index.js";
import { describe, expect, it, vi } from "vitest";

import { MeetingHost } from "./host.js";
import { parseMeetingCommand } from "./parse.js";

function hostWith(runner: MemberRunner): MeetingHost {
  return new MeetingHost({
    createRunner: () => runner,
    roleIsDispatchable: (role) => role !== "nope",
    availableRoles: () => ["explore", "verification", "research"],
  });
}

const echoRunner: MemberRunner = async (member) => ({
  body: `${member.name} reporting.\nFINDING: ${member.name} found a thing`,
  sessionId: `child-${member.name}`,
  usage: { tokens: 100, usd: 0.01 },
  processLog: `${member.name} tool noise that must not sync`,
});

describe("MeetingHost", () => {
  it("prints report bodies and spend when waited on, process stays out", async () => {
    const host = hostWith(echoRunner);

    const output = await host.handle(
      parseMeetingCommand(["is", "the", "cache", "sound?", "--wait"]),
    );

    expect(output).toContain("explore reporting.");
    expect(output).toContain("verification reporting.");
    expect(output).toContain("research reporting.");
    expect(output).not.toContain("tool noise");
    expect(output).toContain("300 tokens");
    // The process log is filed against the member, not printed or synced.
    expect(host.currentRoom?.processLogOf("explore")).toContain("tool noise");
    const snapshot = host.currentRoom!.snapshot();
    expect(snapshot.board.findings).toHaveLength(3);
    expect(snapshot.budget.spentTokens).toBe(300);

    // Already-printed reports do not print again on status.
    const status = await host.handle(parseMeetingCommand(["status"]));
    expect(status).not.toContain("explore reporting.");
    expect(status).toContain("FINDING: explore found a thing");
  });

  it("runs in the background by default and drains reports on status", async () => {
    const releases: Array<() => void> = [];
    const gated: MemberRunner = (member) =>
      new Promise((resolve) => {
        releases.push(() =>
          resolve({ body: `${member.name} done`, usage: { tokens: 1 } }),
        );
      });
    const host = hostWith(gated);

    const started = await host.handle(parseMeetingCommand(["topic"]));
    expect(started).toContain("/meeting status");
    expect(host.isRunning).toBe(true);

    // A second round cannot start over the running one.
    expect(await host.handle(parseMeetingCommand(["review"]))).toContain(
      "still running",
    );

    for (const release of releases) release();
    await vi.waitFor(() => expect(host.isRunning).toBe(false));
    const status = await host.handle(parseMeetingCommand(["status"]));
    expect(status).toContain("done");
  });

  it("stop aborts in-flight members and closes the room", async () => {
    const hanging: MemberRunner = (_member, _prompt, signal) =>
      new Promise((_resolve, reject) => {
        signal.addEventListener("abort", () => reject(new Error("stopped")));
      });
    const host = hostWith(hanging);
    await host.handle(parseMeetingCommand(["long", "topic"]));
    expect(host.isRunning).toBe(true);

    const stopped = await host.handle(parseMeetingCommand(["stop"]));
    expect(stopped).toContain("stopped");
    await vi.waitFor(() => expect(host.isRunning).toBe(false));
    expect(host.currentRoom?.snapshot().phase).toBe("stopped");
    expect(
      host.currentRoom
        ?.snapshot()
        .members.every((member) => member.status === "stopped"),
    ).toBe(true);
  });

  it("say with an @mention runs only that member", async () => {
    const calls: string[] = [];
    const counting: MemberRunner = async (member) => {
      calls.push(member.name);
      return { body: `${member.name} again` };
    };
    const host = hostWith(counting);
    await host.handle(parseMeetingCommand(["topic", "--wait"]));
    calls.length = 0;

    const output = await host.handle(
      parseMeetingCommand(["say", "@verification", "recheck", "--wait"]),
    );

    expect(calls).toEqual(["verification"]);
    expect(output).toContain("verification again");
  });

  it("refuses unknown roles and rounds without a meeting", async () => {
    const host = hostWith(echoRunner);
    expect(await host.handle(parseMeetingCommand(["review"]))).toContain(
      "No meeting",
    );
    const output = await host.handle(
      parseMeetingCommand(["topic", "--members", "explore,nope"]),
    );
    expect(output).toContain("nope");
    expect(host.currentRoom).toBeUndefined();
  });
});
