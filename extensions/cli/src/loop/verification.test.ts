import { describe, expect, it } from "vitest";

import {
  bashOutputFailed,
  checkOutputExcerpt,
  isProjectEditTool,
  matchProjectChecks,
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

  it("requires the checks again after a later edit", () => {
    const state = new VerificationState();
    state.plan(projectChecksFromScripts({ test: "vitest run" }));
    state.noteEdit();
    state.record({ checkId: "npm:test", ok: true });
    expect(state.satisfied).toBe(true);

    state.noteEdit();
    expect(state.satisfied).toBe(false);
    expect(verificationPrompt(state)).toContain("npm run test");
  });

  it("matches the checks a shell command actually ran", () => {
    const checks = projectChecksFromScripts({
      typecheck: "tsc --noEmit",
      lint: "eslint .",
      test: "vitest run",
      build: "tsup",
    });

    const ids = (command: string) =>
      matchProjectChecks(command, checks).map((check) => check.id);

    expect(ids("npm run test")).toEqual(["npm:test"]);
    expect(ids("npm test -- --runInBand")).toEqual(["npm:test"]);
    expect(ids("cd . && npm run lint && npm test")).toEqual([
      "npm:lint",
      "npm:test",
    ]);
    expect(ids("pnpm run typecheck")).toEqual(["npm:typecheck"]);
    expect(ids("yarn build")).toEqual(["npm:build"]);
    expect(ids("npm.cmd run test")).toEqual(["npm:test"]);
    expect(ids("npm run test:unit")).toEqual([]);
    expect(ids("echo test")).toEqual([]);
  });

  it("matches Cargo, justfile and Makefile test commands", () => {
    const checks = [
      {
        id: "cargo:test",
        kind: "test" as const,
        command: "cargo test",
        required: true,
      },
      {
        id: "just:test",
        kind: "test" as const,
        command: "just test",
        required: true,
      },
      {
        id: "make:test",
        kind: "test" as const,
        command: "make test",
        required: true,
      },
    ];
    const ids = (command: string) =>
      matchProjectChecks(command, checks).map((check) => check.id);

    expect(ids("cargo test --workspace")).toEqual(["cargo:test"]);
    expect(ids("cargo +nightly test")).toEqual(["cargo:test"]);
    expect(ids("just test -- --nocapture")).toEqual(["just:test"]);
    expect(ids("cd . && make -j4 test")).toEqual(["make:test"]);
    expect(ids("make -f custom.mk test")).toEqual(["make:test"]);
    expect(ids("cargo build")).toEqual([]);
    expect(ids("make test-unit")).toEqual([]);
  });

  it("recognizes a persistent shell's non-zero exit prefix", () => {
    expect(bashOutputFailed("Exit code 1\nFAIL")).toBe(true);
    expect(bashOutputFailed("Exit code 2")).toBe(true);
    expect(bashOutputFailed("Exit code 0\nPASS")).toBe(false);
    expect(bashOutputFailed("tests passed")).toBe(false);
    expect(bashOutputFailed(undefined)).toBe(false);
  });

  it("keeps the tail of a long check output", () => {
    const excerpt = checkOutputExcerpt(`${"x".repeat(2000)}TAIL`, 100);
    expect(excerpt).toBeDefined();
    expect(excerpt?.startsWith("...")).toBe(true);
    expect(excerpt?.endsWith("TAIL")).toBe(true);
    expect(excerpt?.length).toBeLessThanOrEqual(103);
  });
});
