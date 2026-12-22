import fs from "node:fs";
import os from "node:os";
import path from "node:path";

import { afterEach, describe, expect, it, vi } from "vitest";

vi.mock("../utils/logger.js", () => ({
  logger: {
    info: vi.fn(),
    debug: vi.fn(),
    error: vi.fn(),
    warn: vi.fn(),
  },
}));

import { runInWorkspaceScope } from "../utils/workspaceScope.js";

import {
  MAX_VERIFICATION_ROUNDS,
  VerificationPhase,
} from "./verificationPhase.js";

const dirs: string[] = [];

function workspaceWithScripts(scripts: Record<string, string>): string {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-verify-phase-"));
  dirs.push(dir);
  fs.writeFileSync(path.join(dir, "package.json"), JSON.stringify({ scripts }));
  return dir;
}

afterEach(() => {
  for (const dir of dirs.splice(0)) {
    fs.rmSync(dir, { recursive: true, force: true });
  }
});

function edit() {
  return {
    arguments: { file_path: "src/a.ts" },
    output: "Successfully edited",
  };
}

function bash(command: string, output: string) {
  return { arguments: { command }, output };
}

describe("VerificationPhase", () => {
  it("ignores a check that ran in the same batch as an edit", () => {
    const dir = workspaceWithScripts({ test: "node check.mjs" });
    runInWorkspaceScope(dir, () => {
      const phase = new VerificationPhase();
      phase.observe("Edit", true, edit(), 1);
      phase.observe("Bash", true, bash("npm test", "PASS"), 1);
      expect(phase.decide().kind).toBe("prompt");

      phase.observe("Bash", true, bash("npm test", "PASS"), 2);
      expect(phase.decide().kind).toBe("done");
    });
  });

  it("treats a persistent shell's non-zero exit as a failed check", () => {
    const dir = workspaceWithScripts({ test: "node check.mjs" });
    runInWorkspaceScope(dir, () => {
      const phase = new VerificationPhase();
      phase.observe("Edit", true, edit(), 1);
      phase.observe(
        "Bash",
        true,
        bash("npm run test", "Exit code 1\nFAIL: nope"),
        2,
      );
      const decision = phase.decide();
      expect(decision.kind).toBe("prompt");
      expect(decision.kind === "prompt" ? decision.prompt : "").toContain(
        "FAIL: nope",
      );
    });
  });

  it("does not count an unrelated shell command as a check", () => {
    const dir = workspaceWithScripts({ test: "node check.mjs" });
    runInWorkspaceScope(dir, () => {
      const phase = new VerificationPhase();
      phase.observe("Edit", true, edit(), 1);
      phase.observe("Bash", true, bash("echo test passed", "test"), 2);
      expect(phase.decide().kind).toBe("prompt");
    });
  });

  it("fails after the retry budget is spent", () => {
    const dir = workspaceWithScripts({ test: "node check.mjs" });
    runInWorkspaceScope(dir, () => {
      const phase = new VerificationPhase();
      phase.observe("Edit", true, edit(), 1);
      for (let attempt = 0; attempt < MAX_VERIFICATION_ROUNDS; attempt++) {
        expect(phase.decide().kind).toBe("prompt");
      }
      expect(phase.decide().kind).toBe("failed");
    });
  });
});
