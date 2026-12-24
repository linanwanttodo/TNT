import type { MeetingMember } from "core/meeting/index.js";
import { describe, expect, it, vi } from "vitest";

import type { ModelServiceState } from "core/services/types.js";
import type { SubAgentResult } from "core/subagent/executor.js";

import {
  createNativeMemberRunner,
  type NativeMemberRunnerDeps,
} from "./memberRunner.js";

const member: MeetingMember = {
  id: "explore",
  name: "explore",
  role: "explore",
  status: "working",
  roundsSpoken: 0,
};

function deps(
  execute: NativeMemberRunnerDeps["execute"],
): NativeMemberRunnerDeps {
  return {
    resolveAgent: (role) =>
      role === "explore"
        ? ({ model: { name: role } } as unknown as ModelServiceState)
        : null,
    execute,
    parentSessionId: () => "parent-1",
    usageForChild: (childSessionId) =>
      childSessionId === "child-1" ? { tokens: 1200, usd: 0.03 } : undefined,
  };
}

describe("createNativeMemberRunner", () => {
  it("maps body, session, usage and process log from the dispatch", async () => {
    const execute = vi.fn(async (options) => {
      options.onOutputUpdate?.("tool output\nfinal answer");
      return {
        success: true,
        response: "final answer",
        childSessionId: "child-1",
      } satisfies SubAgentResult;
    });
    const runner = createNativeMemberRunner(deps(execute));

    const result = await runner(member, "brief", new AbortController().signal);

    expect(result).toEqual({
      body: "final answer",
      sessionId: "child-1",
      usage: { tokens: 1200, usd: 0.03 },
      processLog: "tool output\nfinal answer",
    });
    expect(execute).toHaveBeenCalledWith(
      expect.objectContaining({
        prompt: "brief",
        parentSessionId: "parent-1",
      }),
    );
  });

  it("bridges the room signal into the executor's abort controller", async () => {
    let seenController: AbortController | undefined;
    const execute = vi.fn((options) => {
      seenController = options.abortController;
      // A provider that never settles: the runner must still reject.
      return new Promise<SubAgentResult>(() => {});
    });
    const runner = createNativeMemberRunner(deps(execute));
    const controller = new AbortController();

    const pending = runner(member, "brief", controller.signal);
    controller.abort();

    await expect(pending).rejects.toThrow(/stopped/);
    expect(seenController?.signal.aborted).toBe(true);
  });

  it("throws the dispatch error so the room can mark the member failed", async () => {
    const execute = vi.fn(async () => ({
      success: false,
      response: "",
      error: "provider exploded",
    }));
    const runner = createNativeMemberRunner(deps(execute));

    await expect(
      runner(member, "brief", new AbortController().signal),
    ).rejects.toThrow("provider exploded");
  });

  it("rejects an unknown role before dispatching", async () => {
    const execute = vi.fn();
    const runner = createNativeMemberRunner(deps(execute));

    await expect(
      runner(
        { ...member, role: "nope", name: "nope" },
        "brief",
        new AbortController().signal,
      ),
    ).rejects.toThrow(/unknown meeting member role/);
    expect(execute).not.toHaveBeenCalled();
  });
});
