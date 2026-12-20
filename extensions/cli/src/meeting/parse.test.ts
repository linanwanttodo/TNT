import { describe, expect, it } from "vitest";

import { parseMeetingCommand } from "./parse.js";

describe("parseMeetingCommand", () => {
  it("opens with the default panel and round limit", () => {
    expect(parseMeetingCommand(["why", "is", "CI", "red"])).toEqual({
      kind: "start",
      topic: "why is CI red",
      members: ["explore", "verification", "research"],
      maxRounds: 6,
      maxUsd: undefined,
      maxTokens: undefined,
      wait: false,
    });
  });

  it("reads members, rounds, budget and tokens in both flag forms", () => {
    expect(
      parseMeetingCommand([
        "--members=explore,debug",
        "ship",
        "it?",
        "--rounds",
        "3",
        "--budget=1.5",
        "--tokens",
        "50000",
        "--wait",
      ]),
    ).toEqual({
      kind: "start",
      topic: "ship it?",
      members: ["explore", "debug"],
      maxRounds: 3,
      maxUsd: 1.5,
      maxTokens: 50000,
      wait: true,
    });
  });

  it("parses the subcommands", () => {
    expect(parseMeetingCommand([])).toEqual({ kind: "status" });
    expect(parseMeetingCommand(["status"])).toEqual({ kind: "status" });
    expect(parseMeetingCommand(["stop"])).toEqual({ kind: "stop" });
    expect(parseMeetingCommand(["stop", "explore"])).toEqual({
      kind: "stop",
      member: "explore",
    });
    expect(parseMeetingCommand(["review"])).toEqual({
      kind: "review",
      wait: false,
    });
    expect(parseMeetingCommand(["summary", "--wait"])).toEqual({
      kind: "summary",
      wait: true,
    });
    expect(parseMeetingCommand(["say", "@explore", "dig", "deeper"])).toEqual({
      kind: "say",
      text: "@explore dig deeper",
      wait: false,
    });
  });

  it("rejects malformed limits instead of guessing", () => {
    for (const args of [
      ["topic", "--rounds", "0"],
      ["topic", "--rounds", "99"],
      ["topic", "--rounds", "many"],
      ["topic", "--budget", "-1"],
      ["topic", "--tokens", "1.5"],
      ["topic", "--members", ","],
      ["topic", "--bogus", "x"],
      ["--rounds", "3"],
      ["say"],
    ]) {
      expect(parseMeetingCommand(args).kind, args.join(" ")).toBe("error");
    }
  });
});
