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
      isolate: true,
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
      isolate: true,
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

describe("parseMeetingCommand phase 2", () => {
  it("parses external members, --shared, merge and permission commands", () => {
    const start = parseMeetingCommand([
      "topic",
      "--members",
      "explore,acp:ext-agent",
      "--shared",
    ]);
    expect(start.kind).toBe("start");
    if (start.kind === "start") {
      expect(start.members).toEqual(["explore", "acp:ext-agent"]);
      expect(start.isolate).toBe(false);
    }
    expect(parseMeetingCommand(["merge", "ext-agent"])).toEqual({
      kind: "merge",
      member: "ext-agent",
      confirm: false,
    });
    expect(parseMeetingCommand(["merge", "ext-agent", "--confirm"])).toEqual({
      kind: "merge",
      member: "ext-agent",
      confirm: true,
    });
    expect(parseMeetingCommand(["permissions"])).toEqual({
      kind: "permissions",
    });
    expect(parseMeetingCommand(["approve", "perm-1"])).toEqual({
      kind: "approve",
      requestId: "perm-1",
      optionId: undefined,
    });
    expect(parseMeetingCommand(["deny", "perm-1"])).toEqual({
      kind: "deny",
      requestId: "perm-1",
    });
    expect(
      parseMeetingCommand(["start", "topic", "--isolate=false"]).kind,
    ).toBe("error");
    expect(parseMeetingCommand(["start", "topic", "--isolate"]).kind).toBe(
      "start",
    );
    expect(parseMeetingCommand(["merge"]).kind).toBe("error");
    expect(parseMeetingCommand(["approve"]).kind).toBe("error");
  });
});
