import fs from "fs";
import os from "os";
import path from "path";

import { describe, expect, it, vi } from "vitest";

// The suite-wide mock would freeze the stub on a static import; load the real module.
vi.unmock("core/agent/systemMessage.js");

const tmp = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-prompt-logic-"));
const home = path.join(tmp, "home");
fs.mkdirSync(path.join(home, ".codex"), { recursive: true });
fs.writeFileSync(path.join(home, ".codex", "AGENTS.md"), "GLOBAL-RULE-BODY");
fs.writeFileSync(path.join(tmp, ".tntrules"), "TNT-RULES-BODY");
fs.writeFileSync(path.join(tmp, "AGENTS.local.md"), "AGENTS-LOCAL-BODY");
const originalHome = process.env.HOME;
const originalUserProfile = process.env.USERPROFILE;
process.env.HOME = home;
process.env.USERPROFILE = home;

vi.mock("core/util/workspaceScope.js", () => ({
  workspaceRoot: () => tmp,
}));
vi.mock("core/utils/memoryState.js", () => ({
  isMemoryEnabled: () => false,
  isMemoryRecallEnabled: () => false,
  memoryMaxRecall: () => 5,
}));
vi.mock("core/utils/rtk.js", () => ({
  findRtkBinary: () => null,
  RTK_GUIDANCE: "",
}));
vi.mock("core/prompt/projectDocs.js", () => ({
  loadProjectDocs: () => [{ label: "AGENTS.md", text: "PROJECT-DOC-BODY" }],
}));
vi.mock("core/config/hubLoader.js", () => ({
  processRule: async (spec: string) => `CLI-RULE-BODY:${spec}`,
}));
vi.mock("core/agent/markdownRules.js", async (importOriginal) => {
  const actual =
    await importOriginal<typeof import("core/agent/markdownRules.js")>();
  return {
    ...actual,
    getConfigYamlRules: async () => ["CONFIG-YAML-BODY"],
    loadMarkdownRulesWithMetadata: () => [
      { rule: "MARKDOWN-RULE-BODY", name: "m", sourceFile: "rules/m.md" },
    ],
  };
});

const { RULES_PREAMBLE, buildSystemMessageSections } =
  await import("core/agent/systemMessage.js");
const { TNT_AGENT_SYSTEM_PROMPT, TNT_MEMORY_CLAUSE } =
  await import("core/llm/defaultSystemMessages.js");

describe("prompt logic invariants", () => {
  it("states the userRules precedence in the actual load order", async () => {
    const sections = await buildSystemMessageSections("default", ["--flag"]);
    process.env.HOME = originalHome;
    process.env.USERPROFILE = originalUserProfile;
    const sources = sections.filter((section) =>
      section.name.startsWith("userRules:"),
    );
    const bodies = sources.map((section) => section.text);

    const position = (needle: string) =>
      bodies.findIndex((body) => body.includes(needle));
    const actualOrder = [
      "GLOBAL-RULE-BODY",
      "PROJECT-DOC-BODY",
      "TNT-RULES-BODY",
      "AGENTS-LOCAL-BODY",
      "CLI-RULE-BODY",
      "CONFIG-YAML-BODY",
      "MARKDOWN-RULE-BODY",
    ].map(position);
    expect(actualOrder, JSON.stringify(bodies)).toEqual(
      [...actualOrder].sort((a, b) => a - b),
    );
    expect(
      actualOrder.every((index) => index >= 0),
      JSON.stringify(bodies),
    ).toBe(true);

    const stated = [
      "global instruction files",
      "project instruction files",
      ".tntrules",
      "AGENTS.local.md",
      "--rule",
      "config.yaml rules",
      ".tnt/rules/",
    ].map((token) => RULES_PREAMBLE.indexOf(token));
    expect(stated.every((index) => index >= 0)).toBe(true);
    expect(stated).toEqual([...stated].sort((a, b) => a - b));
  });

  it("ranks harness rules and the user's latest instruction above rule files", () => {
    const clause = TNT_AGENT_SYSTEM_PROMPT.split(
      "# When rules conflict",
    )[1]?.split("# Honesty and uncertainty")[0];
    expect(clause).toBeDefined();
    const harness = clause!.indexOf("system prompt");
    const latest = clause!.indexOf("latest direct instruction");
    const files = clause!.indexOf("rule files");
    expect(harness).toBeGreaterThanOrEqual(0);
    expect(latest).toBeGreaterThan(harness);
    expect(files).toBeGreaterThan(latest);
  });

  it("makes memory writes consistent with both loaded memory layers and escalation", () => {
    expect(TNT_MEMORY_CLAUSE).toContain("~/.tnt/TNT.md");
    expect(TNT_MEMORY_CLAUSE).toContain(".tnt/TNT.md");
    const flat = TNT_MEMORY_CLAUSE.replace(/\s+/g, " ");
    expect(flat).toContain("equivalent line");
    expect(flat).toContain("does not need separate approval");
  });
});
