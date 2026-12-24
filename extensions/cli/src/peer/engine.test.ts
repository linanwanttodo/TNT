import { describe, expect, it } from "vitest";

import {
  formatPeerResult,
  normalizePeerRequest,
  runPeerExploration,
  type NormalizedPeerRequest,
  type PeerReplicaCall,
  type PeerReplicaRunner,
} from "core/peer/engine.js";

function request(
  overrides: Parameters<typeof normalizePeerRequest>[0] = {
    task: "Should the cache be write-through?",
  },
): NormalizedPeerRequest {
  const normalized = normalizePeerRequest(overrides);
  if (!normalized.ok) {
    throw new Error(normalized.error);
  }
  return normalized.request;
}

describe("normalizePeerRequest", () => {
  it("plans replicas x rounds + lead and defaults the angles apart", () => {
    const normalized = request();
    expect(normalized.replicas).toBe(3);
    expect(normalized.rounds).toBe(2);
    expect(normalized.plannedCalls).toBe(7);
    expect(new Set(normalized.angles).size).toBe(3);
  });

  it("refuses an over-budget plan before any dispatch", () => {
    const normalized = normalizePeerRequest({
      task: "q",
      replicas: 5,
      rounds: 3,
      maxTotalCalls: 10,
    });
    expect(normalized.ok).toBe(false);
    if (!normalized.ok) {
      expect(normalized.error).toContain("16 model calls");
      expect(normalized.error).toContain("No calls were made");
    }
  });

  it("clamps replica and round counts and says so in the notes", () => {
    const normalized = request({ task: "q", replicas: 99, rounds: 0 });
    expect(normalized.replicas).toBe(5);
    expect(normalized.rounds).toBe(1);
    expect(normalized.notes.join(" ")).toContain("replicas clamped");
    expect(normalized.notes.join(" ")).toContain("rounds clamped");
  });

  it("rejects an empty task and an oversized one", () => {
    expect(normalizePeerRequest({ task: "  " }).ok).toBe(false);
    expect(normalizePeerRequest({ task: "x".repeat(40_000) }).ok).toBe(false);
  });

  it("cycles caller angles across replicas", () => {
    const normalized = request({
      task: "q",
      replicas: 3,
      angles: ["cost", "correctness"],
    });
    expect(normalized.angles).toEqual(["cost", "correctness", "cost"]);
  });
});

describe("runPeerExploration with mock replicas", () => {
  it("runs replicas in parallel, syncs conclusions, and leads", async () => {
    const calls: PeerReplicaCall[] = [];
    let inFlight = 0;
    let maxInFlight = 0;
    const runner: PeerReplicaRunner = async (call) => {
      calls.push(call);
      inFlight += 1;
      maxInFlight = Math.max(maxInFlight, inFlight);
      await new Promise((resolve) => setTimeout(resolve, 5));
      inFlight -= 1;
      if (call.role === "lead") {
        return { success: true, response: "Synthesis: write-through wins." };
      }
      return {
        success: true,
        response: `peer-${call.replica + 1} round ${call.round} conclusion`,
      };
    };

    const result = await runPeerExploration({
      request: request(),
      runner,
    });

    expect(result.status).toBe("completed");
    expect(result.summarySource).toBe("lead");
    expect(result.summary).toContain("write-through wins");
    expect(result.callsUsed).toBe(7);
    expect(result.roundsRun).toBe(2);
    expect(maxInFlight).toBe(3);

    // Round 2 prompts carry the other replicas' round-1 conclusions and the
    // replica's own previous conclusion - conclusions only, no transcripts.
    const round2 = calls.filter(
      (call) => call.role === "replica" && call.round === 2,
    );
    expect(round2).toHaveLength(3);
    const first = round2.find((call) => call.replica === 0)!;
    expect(first.prompt).toContain("peer-2 round 1 conclusion");
    expect(first.prompt).toContain("peer-3 round 1 conclusion");
    expect(first.prompt).toContain(
      "Your conclusion from the previous round:\npeer-1 round 1 conclusion",
    );

    // The lead reads the final board, not round-1 leftovers.
    const lead = calls.find((call) => call.role === "lead")!;
    expect(lead.prompt).toContain("peer-1 round 2 conclusion");
    expect(lead.prompt).not.toContain("round 1 conclusion");

    const digest = formatPeerResult(result);
    expect(digest).toContain("7/7 model calls used");
    expect(digest).toContain("Lead synthesis:");
    expect(digest).not.toContain("round 1 conclusion");
  });

  it("keeps going when one replica fails and names the missing angle", async () => {
    const prompts: string[] = [];
    const runner: PeerReplicaRunner = async (call) => {
      prompts.push(call.prompt);
      if (call.role === "lead") {
        return { success: true, response: "synthesis with a gap" };
      }
      if (call.replica === 1) {
        return { success: false, response: "", error: "provider 500" };
      }
      return {
        success: true,
        response: `peer-${call.replica + 1} r${call.round}`,
      };
    };

    const result = await runPeerExploration({ request: request(), runner });

    expect(result.status).toBe("partial");
    expect(result.replicas[1].status).toBe("failed");
    expect(result.replicas[1].error).toContain("provider 500");
    expect(result.replicas[0].status).toBe("completed");
    // 3 + 2 surviving + lead.
    expect(result.callsUsed).toBe(6);
    // Survivors saw the failure on the board in round 2, and so did the lead.
    expect(prompts.some((prompt) => prompt.includes("peer-2 failed"))).toBe(
      true,
    );
    expect(
      prompts.some((prompt) =>
        prompt.includes("Replicas that failed or were cut short"),
      ),
    ).toBe(true);
    expect(formatPeerResult(result)).toContain("provider 500");
  });

  it("fails explicitly with no lead call when every replica fails", async () => {
    let leadCalls = 0;
    const runner: PeerReplicaRunner = async (call) => {
      if (call.role === "lead") {
        leadCalls += 1;
      }
      return { success: false, response: "", error: "no model" };
    };
    const result = await runPeerExploration({ request: request(), runner });
    expect(result.status).toBe("failed");
    expect(result.summary).toBe("");
    expect(result.summarySource).toBe("none");
    expect(leadCalls).toBe(0);
    expect(result.callsUsed).toBe(3);
    expect(formatPeerResult(result)).toContain(
      "No replica produced a conclusion",
    );
  });

  it("falls back to a capped board digest when the lead fails", async () => {
    const runner: PeerReplicaRunner = async (call) =>
      call.role === "lead"
        ? { success: false, response: "", error: "lead provider down" }
        : {
            success: true,
            response: `finding ${call.replica} `.repeat(400),
          };
    const result = await runPeerExploration({
      request: request({ task: "q", replicas: 2, rounds: 1 }),
      runner,
    });
    expect(result.status).toBe("partial");
    expect(result.summarySource).toBe("fallback");
    expect(result.notes.join(" ")).toContain("lead synthesis failed");
    expect(result.summary.length).toBeLessThanOrEqual(8 * 1024 + 64);
    expect(result.summary).toContain("[peer-1]");
  });

  it("truncates oversized conclusions at the board cap and notes it", async () => {
    const runner: PeerReplicaRunner = async (call) =>
      call.role === "lead"
        ? { success: true, response: "ok" }
        : { success: true, response: "z".repeat(100_000) };
    const result = await runPeerExploration({
      request: request({ task: "q", replicas: 2, rounds: 1 }),
      runner,
    });
    expect(result.board.truncatedMessages).toBe(2);
    expect(result.board.storedBytes).toBeLessThanOrEqual(2 * 8 * 1024);
    expect(result.notes.join(" ")).toContain("truncated at the 8192-byte");
  });

  it("stops every replica in flight when the parent aborts", async () => {
    const controller = new AbortController();
    const seenSignals: AbortSignal[] = [];
    const runner: PeerReplicaRunner = async (call) => {
      seenSignals.push(call.signal);
      if (call.role === "lead") {
        return { success: true, response: "should not run" };
      }
      if (call.round === 1) {
        return { success: true, response: `r1 peer-${call.replica + 1}` };
      }
      // Round 2 hangs until the stop lands.
      await new Promise((resolve) => {
        call.signal.addEventListener("abort", resolve, { once: true });
      });
      return { success: false, response: "", error: "aborted" };
    };

    const running = runPeerExploration({
      request: request(),
      runner,
      signal: controller.signal,
    });
    await new Promise((resolve) => setTimeout(resolve, 20));
    controller.abort();
    const result = await running;

    expect(result.status).toBe("cancelled");
    expect(seenSignals.every((signal) => signal.aborted)).toBe(true);
    // Round-1 conclusions still return as the fallback digest; no lead ran.
    expect(result.summarySource).toBe("fallback");
    expect(result.summary).toContain("r1 peer-1");
    expect(
      result.replicas.every((report) => report.status === "degraded"),
    ).toBe(true);
  });

  it("settles at the deadline even if a replica ignores its signal", async () => {
    const runner: PeerReplicaRunner = async () => {
      await new Promise((resolve) => setTimeout(resolve, 5_000));
      return { success: true, response: "too late" };
    };
    const started = Date.now();
    const result = await runPeerExploration({
      request: request({ task: "q", replicas: 2, rounds: 1, deadlineMs: 30 }),
      runner,
    });
    expect(Date.now() - started).toBeLessThan(2_000);
    expect(result.status).toBe("timed-out");
    expect(
      result.replicas.every((report) => report.status === "cancelled"),
    ).toBe(true);
    expect(result.summary).toBe("");
  });

  it("passes the per-replica step cap to every call", async () => {
    const steps: number[] = [];
    const runner: PeerReplicaRunner = async (call) => {
      steps.push(call.maxSteps);
      return { success: true, response: "done" };
    };
    await runPeerExploration({
      request: request({ task: "q", maxStepsPerReplica: 7 }),
      runner,
    });
    expect(steps).toHaveLength(7);
    expect(steps.every((step) => step === 7)).toBe(true);
  });
});
