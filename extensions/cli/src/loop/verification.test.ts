import { describe, expect, it } from "vitest";

import {
  bashOutputFailed,
  checkOutputExcerpt,
  commandResult,
  isProjectEditTool,
  matchProjectChecks,
  projectChecksFromPackageJson,
  projectChecksFromScripts,
  type ProjectCheck,
  verificationPrompt,
  VerificationState,
} from "core/loop/verification.js";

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

  it("recognizes the ways a project runs its own check", () => {
    const checks = projectChecksFromScripts({
      typecheck: "tsc --noEmit",
      lint: "eslint .",
      test: "vitest run",
      build: "tsup",
    });

    const ids = (command: string) =>
      matchProjectChecks(command, checks).map((check) => check.id);

    expect(ids("vitest run")).toEqual(["npm:test"]);
    expect(ids("npx vitest run")).toEqual(["npm:test"]);
    expect(ids("npx --yes vitest run")).toEqual(["npm:test"]);
    expect(ids("pnpm exec vitest run")).toEqual(["npm:test"]);
    expect(ids("npm exec vitest run")).toEqual(["npm:test"]);
    expect(ids("npm run --prefix . test")).toEqual(["npm:test"]);
    expect(ids("npm --prefix . run test")).toEqual(["npm:test"]);
    expect(ids("vitest run --coverage")).toEqual(["npm:test"]);
    expect(ids("eslint .")).toEqual(["npm:lint"]);
    expect(ids("tsc --noEmit")).toEqual(["npm:typecheck"]);
    expect(ids("./node_modules/.bin/vitest run")).toEqual(["npm:test"]);
  });

  it("matches the checks a project that is not an npm project declares", () => {
    const checks: ProjectCheck[] = [
      {
        id: "go:test",
        kind: "test",
        command: "go test ./...",
        required: true,
      },
      {
        id: "go:vet",
        kind: "lint",
        command: "go vet ./...",
        required: false,
      },
      {
        id: "pytest:test",
        kind: "test",
        command: "pytest",
        required: true,
      },
      {
        id: "ruff:lint",
        kind: "lint",
        command: "ruff check .",
        required: false,
      },
      {
        id: "gradle:test",
        kind: "test",
        command: "./gradlew test",
        required: true,
      },
    ];

    const ids = (command: string) =>
      matchProjectChecks(command, checks).map((check) => check.id);

    expect(ids("go test ./...")).toEqual(["go:test"]);
    expect(ids("go test ./pkg/...")).toEqual(["go:test"]);
    expect(ids("go vet ./...")).toEqual(["go:vet"]);
    expect(ids("pytest")).toEqual(["pytest:test"]);
    expect(ids("pytest -q tests/")).toEqual(["pytest:test"]);
    expect(ids("ruff check .")).toEqual(["ruff:lint"]);
    expect(ids("./gradlew test")).toEqual(["gradle:test"]);
    expect(ids("./gradlew check")).toEqual([]);
    expect(ids("echo pytest")).toEqual([]);
    expect(ids("pytest-x")).toEqual([]);
  });

  it("does not let another command settle a check", () => {
    const checks = projectChecksFromScripts({
      test: "vitest run",
      "test:unit": "vitest run unit",
    });

    const ids = (command: string) =>
      matchProjectChecks(command, checks).map((check) => check.id);

    expect(ids("echo test")).toEqual([]);
    expect(ids("npm run test:unit")).toEqual([]);
    expect(ids("vitest run unit")).toEqual([]);
    expect(ids("vitest")).toEqual([]);
    expect(ids("echo vitest run")).toEqual([]);
  });

  it("reads a command that did not finish as a failure", () => {
    expect(
      commandResult(
        "some output\n\n[Command timed out after 180 seconds of no output. Next step: re-run with a larger timeout.]",
        undefined,
      ),
    ).toEqual({
      kind: "fail",
      reason: "the command timed out before it reported a result",
    });
    expect(
      commandResult(
        "some output\n\n[Command stopped: the run reached its time limit.]",
        undefined,
      ).kind,
    ).toBe("fail");
    expect(
      commandResult("some output\n\nTerminated by signal SIGTERM.", undefined)
        .kind,
    ).toBe("fail");
    expect(
      commandResult("some output\n\n[Shell session closed.]", undefined).kind,
    ).toBe("fail");
    expect(
      commandResult(
        "Not executed: the run reached its time limit before this call started.",
        undefined,
      ).kind,
    ).toBe("fail");
    expect(commandResult("Exit code 1\nFAIL", undefined).kind).toBe("fail");
    expect(commandResult("PASS", undefined).kind).toBe("pass");
  });

  it("leaves a command that runs in the background unsettled", () => {
    expect(
      commandResult(
        'Command started in background. Job ID: job-1\nUse CheckBackgroundJob("job-1") to check its status and output.',
        undefined,
      ).kind,
    ).toBe("pending");
    expect(
      commandResult(
        "Command moved to background. Job ID: job-1\nOutput so far:\n",
        undefined,
      ).kind,
    ).toBe("pending");
    expect(
      commandResult(undefined, {
        status: "background",
        reason: "the command is still running",
      }).kind,
    ).toBe("pending");
  });

  it("trusts the report of the run over the text it returned", () => {
    expect(
      commandResult("PASS", {
        status: "timeout",
        reason: "the command timed out before it reported a result",
      }),
    ).toEqual({
      kind: "fail",
      reason: "the command timed out before it reported a result",
    });
    expect(
      commandResult("PASS", {
        status: "aborted",
        reason: "the command was stopped before it reported a result",
      }).kind,
    ).toBe("fail");
  });

  it("names the command the project runs in the prompt", () => {
    const state = new VerificationState();
    state.noteEdit();
    state.plan(projectChecksFromScripts({ test: "vitest run" }));

    const prompt = verificationPrompt(state);
    expect(prompt).toContain("vitest run");
    expect(prompt).toContain("npm run test");
  });

  it("runs a script with the package manager the project uses", () => {
    const checks = projectChecksFromPackageJson({
      packageManager: "pnpm@9.1.0",
      scripts: { test: "vitest run" },
    });

    expect(checks[0].command).toBe("pnpm run test");
    expect(checks[0].script?.body).toBe("vitest run");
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

  it("recognizes a command that timed out or was stopped", () => {
    expect(
      bashOutputFailed(
        "output\n\n[Command timed out after 180 seconds of no output. Next step: re-run.]",
      ),
    ).toBe(true);
    expect(
      bashOutputFailed(
        "output\n\n[Command stopped: the run reached its time limit.]",
      ),
    ).toBe(true);
    expect(bashOutputFailed("output\nPASS")).toBe(false);
  });

  it("keeps the tail of a long check output", () => {
    const excerpt = checkOutputExcerpt(`${"x".repeat(2000)}TAIL`, 100);
    expect(excerpt).toBeDefined();
    expect(excerpt?.startsWith("...")).toBe(true);
    expect(excerpt?.endsWith("TAIL")).toBe(true);
    expect(excerpt?.length).toBeLessThanOrEqual(103);
  });
});
