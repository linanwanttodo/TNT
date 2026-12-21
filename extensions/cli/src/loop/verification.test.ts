import { describe, expect, it } from "vitest";

import {
  isProjectEditTool,
  projectChecksFromPackageJson,
  projectChecksFromScripts,
  verificationPrompt,
  VerificationState,
} from "./verification.js";

describe("verification phase", () => {
  it("reads the project's own checks and keeps build optional", () => {
    const checks = projectChecksFromScripts({
      typecheck: "tsc --noEmit",
      lint: "eslint .",
      test: "vitest run",
      build: "tsup",
      "test:unit": "vitest run unit",
    });

    expect(checks.map((check) => check.id)).toEqual([
      "npm:typecheck",
      "npm:lint",
      "npm:test",
      "npm:build",
    ]);
    expect(checks.find((check) => check.kind === "build")?.required).toBe(
      false,
    );
  });

  it("has nothing to verify when a project declares no scripts", () => {
    expect(projectChecksFromPackageJson({ name: "x" })).toEqual([]);
    expect(projectChecksFromPackageJson(null)).toEqual([]);
  });

  it("only treats file-changing tools as edits", () => {
    expect(isProjectEditTool("Edit")).toBe(true);
    expect(isProjectEditTool("Bash")).toBe(false);
    expect(isProjectEditTool("Read")).toBe(false);
  });

  it("asks for the checks a turn that edited files still owes", () => {
    const state = new VerificationState();
    state.noteEdit();
    state.plan(projectChecksFromScripts({ test: "vitest run" }));

    expect(state.satisfied).toBe(false);
    expect(verificationPrompt(state)).toContain("npm run test");

    state.record({ checkId: "npm:test", ok: true });
    expect(state.satisfied).toBe(true);
    expect(verificationPrompt(state)).toBeUndefined();
  });

  it("sends a failed check back with its output", () => {
    const state = new VerificationState();
    state.noteEdit();
    state.plan(projectChecksFromScripts({ test: "vitest run" }));
    state.record({
      checkId: "npm:test",
      ok: false,
      output: "1 test failed",
    });

    const prompt = verificationPrompt(state);
    expect(prompt).toContain("do not pass");
    expect(prompt).toContain("1 test failed");
    expect(state.satisfied).toBe(false);
  });

  it("does not require checks for a turn that changed nothing", () => {
    const state = new VerificationState();
    state.plan(projectChecksFromScripts({ test: "vitest run" }));
    expect(state.satisfied).toBe(true);
    expect(verificationPrompt(state)).toBeUndefined();
  });
});
