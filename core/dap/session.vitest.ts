import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import os from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";

import { afterEach, describe, expect, it } from "vitest";

import { DebugSessionManager } from "./session";

const fixture = path.resolve(
  path.dirname(fileURLToPath(import.meta.url)),
  "fakeAdapter.mjs",
);

interface FakeWorkspace {
  dir: string;
  program: string;
  cleanup: () => void;
}

function makeWorkspace(adapterArgs: string[] = []): FakeWorkspace {
  const dir = mkdtempSync(path.join(os.tmpdir(), "tnt-dap-"));
  mkdirSync(path.join(dir, ".tnt"));
  writeFileSync(
    path.join(dir, ".tnt", "dap.json"),
    JSON.stringify({
      adapters: {
        fake: {
          command: process.execPath,
          args: [fixture, ...adapterArgs],
          fileTypes: [".py"],
          languages: ["python"],
        },
      },
    }),
  );
  const program = path.join(dir, "prog.py");
  writeFileSync(
    program,
    "def main():\n    x = 1\n    y = x + 1\n    return y\n",
  );
  return {
    dir,
    program,
    cleanup: () => rmSync(dir, { recursive: true, force: true }),
  };
}

const managers: DebugSessionManager[] = [];
const workspaces: FakeWorkspace[] = [];

function track(manager: DebugSessionManager): DebugSessionManager {
  managers.push(manager);
  return manager;
}

function workspace(adapterArgs?: string[]): FakeWorkspace {
  const created = makeWorkspace(adapterArgs);
  workspaces.push(created);
  return created;
}

afterEach(async () => {
  for (const manager of managers.splice(0)) {
    await manager.disposeAll().catch(() => undefined);
    manager.resetForTests();
  }
  for (const created of workspaces.splice(0)) created.cleanup();
});

describe("DebugSessionManager against a fake DAP adapter", () => {
  it("runs launch, breakpoint, stack, variables, evaluate, step and exit in one session", async () => {
    const manager = track(new DebugSessionManager());
    const { dir, program } = workspace();

    const launched = await manager.launch({
      program,
      cwd: dir,
      adapter: "fake",
      timeoutMs: 5_000,
    });
    expect(launched.status).toBe("running");
    expect(launched.adapter).toBe("fake");

    const breakpoints = await manager.setBreakpoints("prog.py", [3]);
    expect(breakpoints).toHaveLength(1);
    expect(breakpoints[0].verified).toBe(true);

    const hit = await manager.continue({ timeoutMs: 5_000 });
    expect(hit.state).toBe("stopped");
    expect(hit.summary.stopReason).toBe("breakpoint");
    expect(hit.summary.location?.line).toBe(3);

    const frames = await manager.stackTrace();
    expect(frames[0].name).toBe("main");
    expect(frames[0].line).toBe(3);

    const scopes = await manager.scopes();
    expect(scopes.map((scope) => scope.name)).toEqual(["Locals", "Globals"]);
    const locals = await manager.variables(scopes[0].variablesReference, 2);
    expect(locals.find((node) => node.name === "x")?.value).toBe("42");
    const items = locals.find((node) => node.name === "items");
    expect(items?.children?.map((node) => node.value)).toEqual(['"a"', '"b"']);

    const evaluation = await manager.evaluate("x");
    expect(evaluation.result).toBe("42");
    await expect(manager.evaluate("boom")).rejects.toThrow("NameError");

    const stepped = await manager.step("step_over", { timeoutMs: 5_000 });
    expect(stepped.state).toBe("stopped");
    expect(stepped.summary.location?.line).toBe(4);

    const finished = await manager.continue({ timeoutMs: 5_000 });
    expect(finished.state).toBe("exited");
    expect(finished.summary.exitCode).toBe(0);

    await manager.terminate();
    expect(manager.listSessions()).toEqual([]);
  });

  it("applies breakpoints set before launch and stops on entry", async () => {
    const manager = track(new DebugSessionManager());
    const { dir, program } = workspace();

    const pending = await manager.setBreakpoints(
      path.join(dir, "prog.py"),
      [3],
    );
    expect(pending[0].verified).toBe(false);

    const started = await manager.launch({
      program,
      cwd: dir,
      adapter: "fake",
      stopOnEntry: true,
      timeoutMs: 5_000,
    });
    expect(started.status).toBe("stopped");
    expect(started.stopReason).toBe("entry");
    expect(started.breakpoints).toHaveLength(1);
    expect(started.breakpoints[0].verified).toBe(true);

    const hit = await manager.continue({ timeoutMs: 5_000 });
    expect(hit.state).toBe("stopped");
    expect(hit.summary.location?.line).toBe(3);
  });

  it("reports a still-running program instead of failing on a continue timeout", async () => {
    const manager = track(new DebugSessionManager());
    const { dir, program } = workspace();
    await manager.launch({
      program,
      cwd: dir,
      adapter: "fake",
      args: ["--no-stop"],
    });
    const outcome = await manager.continue({ timeoutMs: 200 });
    expect(outcome.timedOut).toBe(true);
    expect(outcome.state).toBe("running");
  });

  it("reports a crashed adapter as a terminated session, not a hang", async () => {
    const manager = track(new DebugSessionManager());
    const { dir, program } = workspace();
    await manager.launch({
      program,
      cwd: dir,
      adapter: "fake",
      args: ["--crash"],
    });
    await manager.setBreakpoints("prog.py", [3]);
    const outcome = await manager.continue({ timeoutMs: 5_000 });
    expect(outcome.state).toBe("terminated");
    expect(manager.current).toBeNull();
    await expect(manager.stackTrace()).rejects.toThrow();
  });

  it("keeps unverified breakpoints visible as pending", async () => {
    const manager = track(new DebugSessionManager());
    const { dir, program } = workspace();
    await manager.launch({
      program,
      cwd: dir,
      adapter: "fake",
      args: ["--pending"],
    });
    const placed = await manager.setBreakpoints("prog.py", [3, 999]);
    expect(placed.map((entry) => entry.verified)).toEqual([false, false]);
    const summary = await manager.continue({ timeoutMs: 500 });
    expect(summary.summary.breakpoints.every((entry) => !entry.verified)).toBe(
      true,
    );
  });

  it("refuses a second session and an attach without a target", async () => {
    const manager = track(new DebugSessionManager());
    const { dir, program } = workspace();
    await manager.launch({ program, cwd: dir, adapter: "fake" });
    await expect(
      manager.launch({ program, cwd: dir, adapter: "fake" }),
    ).rejects.toThrow("is still active");
    await manager.terminate();
    await expect(manager.attach({ cwd: dir, adapter: "fake" })).rejects.toThrow(
      "requires pid or port",
    );
  });

  it("names the missing adapter when no configuration matches the program", async () => {
    const manager = track(new DebugSessionManager());
    const { dir } = workspace();
    const program = path.join(dir, "notes.txt");
    writeFileSync(program, "plain text\n");
    await expect(
      manager.launch({ program, cwd: dir, adapter: "nope" }),
    ).rejects.toThrow("No debug adapter is configured");
  });
});
