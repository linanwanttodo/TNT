import fs from "fs";
import os from "os";
import path from "path";

import { afterEach, describe, expect, it } from "vitest";

import { ShellSession, resetShellSessionsForTests } from "./shellSession.js";

const sessions: ShellSession[] = [];

function makeSession(cwd = process.cwd()): ShellSession {
  const session = new ShellSession(cwd);
  sessions.push(session);
  return session;
}

afterEach(() => {
  for (const session of sessions.splice(0)) session.dispose();
  resetShellSessionsForTests();
});

const TIMEOUT = 15_000;

describe("ShellSession", () => {
  it("keeps the working directory between commands", async () => {
    const target = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-shell-"));
    const session = makeSession();
    try {
      const first = await session.run(`cd ${target}`, { timeoutMs: TIMEOUT });
      expect(first.exitCode).toBe(0);
      expect(first.cwd).toContain(path.basename(target));

      const second = await session.run("pwd", { timeoutMs: TIMEOUT });
      expect(second.output.trim()).toBe(first.cwd);
    } finally {
      fs.rmSync(target, { recursive: true, force: true });
    }
  });

  it("keeps exported variables between commands", async () => {
    const session = makeSession();

    const exported = await session.run("export TNT_SHELL_TEST_VALUE=kept", {
      timeoutMs: TIMEOUT,
    });
    expect(exported.exitCode).toBe(0);

    const echoed = await session.run('printf %s "$TNT_SHELL_TEST_VALUE"', {
      timeoutMs: TIMEOUT,
    });
    expect(echoed.output).toBe("kept");
  });

  it("reports the command's exit status", async () => {
    const session = makeSession();

    const ended = await session.run("exit 7", { timeoutMs: TIMEOUT });
    // `exit` ends the shell; the session reports it instead of hanging.
    expect(ended.output).toContain("Shell session ended");

    const next = await session.run("true", { timeoutMs: TIMEOUT });
    expect(next.exitCode).toBe(0);
  });

  it("returns immediately when the run is already aborted", async () => {
    const session = makeSession();
    const controller = new AbortController();
    controller.abort();

    const started = Date.now();
    const result = await session.run("sleep 30", {
      timeoutMs: TIMEOUT,
      signal: controller.signal,
    });

    expect(result.aborted).toBe(true);
    expect(result.output).toContain("the run reached its time limit");
    expect(Date.now() - started).toBeLessThan(1_000);
  });

  it("stops a running command when the signal aborts", async () => {
    const session = makeSession();
    const controller = new AbortController();
    setTimeout(() => controller.abort(), 150);

    const started = Date.now();
    const result = await session.run("sleep 30", {
      timeoutMs: TIMEOUT,
      signal: controller.signal,
    });

    expect(Date.now() - started).toBeLessThan(5_000);
    expect(result.aborted).toBe(true);
  });

  it("reuses one shell process across many commands", async () => {
    const session = makeSession();
    const pid = session.pid;
    expect(pid).toBeTypeOf("number");

    for (let index = 0; index < 100; index += 1) {
      const result = await session.run("true", { timeoutMs: TIMEOUT });
      expect(result.exitCode).toBe(0);
    }
    expect(session.pid).toBe(pid);
  });
});
