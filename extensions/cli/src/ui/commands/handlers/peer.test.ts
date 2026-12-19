import { describe, expect, it } from "vitest";

import { handlePeerCommand, parsePeerArgs } from "./peer.js";

describe("/peer", () => {
  it("turns the question into an explicit Peer tool instruction", () => {
    const result = handlePeerCommand(["Which", "queue", "design?"]);
    expect(result.newInput).toContain("Call the Peer tool now");
    expect(result.newInput).toContain(
      JSON.stringify({ task: "Which queue design?" }),
    );
    expect(result.output).toBeUndefined();
  });

  it("passes replica, round and budget flags through", () => {
    const result = handlePeerCommand([
      "--replicas",
      "4",
      "--rounds",
      "1",
      "--budget",
      "6",
      "Compare",
      "the",
      "options",
    ]);
    expect(result.newInput).toContain(
      JSON.stringify({
        task: "Compare the options",
        replicas: 4,
        rounds: 1,
        max_total_calls: 6,
      }),
    );
  });

  it("keeps flag-like words inside the question", () => {
    const parsed = parsePeerArgs(["what", "does", "--rounds", "mean", "here?"]);
    expect(parsed.ok).toBe(true);
    if (parsed.ok) {
      expect(parsed.value.task).toBe("what does --rounds mean here?");
      expect(parsed.value.rounds).toBeUndefined();
    }
  });

  it("shows usage instead of running when there is no question", () => {
    const result = handlePeerCommand([]);
    expect(result.newInput).toBeUndefined();
    expect(result.output).toContain("/peer");
    expect(result.localOnly).toBe(true);
  });

  it("refuses a flag without a positive number rather than guessing", () => {
    const result = handlePeerCommand(["--budget", "lots", "question"]);
    expect(result.newInput).toBeUndefined();
    expect(result.output).toContain("--budget");
  });
});
