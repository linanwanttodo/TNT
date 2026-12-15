import { existsSync, readFileSync } from "fs";
import path from "path";
import { describe, expect, it } from "vitest";

function guiRoot(): string {
  let dir = process.cwd();
  for (;;) {
    for (const candidate of [dir, path.join(dir, "gui")]) {
      if (
        existsSync(
          path.join(candidate, "src/redux/thunks/streamNormalInput.ts"),
        )
      ) {
        return candidate;
      }
    }
    const parent = path.dirname(dir);
    if (parent === dir) {
      throw new Error(`gui package root not found from ${process.cwd()}`);
    }
    dir = parent;
  }
}

const ROOT = guiRoot();
const THUNKS_DIR = path.join(ROOT, "src/redux/thunks");

function source(name: string): string {
  return readFileSync(path.join(THUNKS_DIR, name), "utf-8");
}

describe("engine-only turn architecture", () => {
  it("starts every turn through the shared engine", () => {
    const normalInput = source("streamNormalInput.ts");
    expect(normalInput).toContain('"agent/runTurn"');
  });

  it("has no webview-side LLM loop left in the turn path", () => {
    const normalInput = source("streamNormalInput.ts");
    for (const banned of [
      "llm/compileChat",
      "llm/streamChat",
      "llmStreamChat",
      "callToolById",
      "streamResponseAfterToolCall",
      "evaluateToolPolicies",
      "preprocessToolCalls",
    ]) {
      expect(normalInput).not.toContain(banned);
    }
  });

  it("leaves compaction to the engine and drops legacy slash command transport", () => {
    const response = source("streamResponse.ts");
    expect(response).not.toContain("autoCompactIfNeeded");
    expect(response).not.toContain("legacySlashCommandData");
  });

  it("deletes the legacy loop modules instead of leaving them dormant", () => {
    for (const gone of [
      "callToolById.ts",
      "streamResponseAfterToolCall.ts",
      "evaluateToolPolicies.ts",
      "permissionMode.ts",
      "preprocessToolCallArgs.ts",
      "cancelToolCall.ts",
      "autoCompact.ts",
      "moveTerminalProcessToBackground.ts",
    ]) {
      expect(existsSync(path.join(THUNKS_DIR, gone))).toBe(false);
    }
    expect(existsSync(path.join(ROOT, "src/util/clientTools"))).toBe(false);
  });
});
