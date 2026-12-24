import fs from "fs";
import os from "os";
import path from "path";

import {
  ShellSession,
  getShellSession,
  resetShellSessionsForTests,
  type ShellRunResult,
} from "core/tools/shellSession.js";
import { afterEach, describe, expect, it } from "vitest";

import { engineServices, runWithEngineServices } from "../engine/context.js";

const sessions: ShellSession[] = [];

function isAlive(pid: number): boolean {
  try {
    process.kill(pid, 0);
    return true;
  } catch {
    return false;
  }
}

async function waitForExit(pid: number, limitMs: number): Promise<void> {
  const until = Date.now() + limitMs;
  while (isAlive(pid) && Date.now() < until) {
    await new Promise((resolve) => setTimeout(resolve, 50));
  }
}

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

describe.skipIf(process.platform === "win32")("ShellSession", () => {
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
    const pid = session.pid;
    const controller = new AbortController();
    setTimeout(() => controller.abort(), 150);

    const started = Date.now();
    const result = await session.run("sleep 30", {
      timeoutMs: TIMEOUT,
      signal: controller.signal,
    });

    expect(Date.now() - started).toBeLessThan(5_000);
    expect(result.aborted).toBe(true);
    expect(session.pid).toBeUndefined();
    if (pid !== undefined) {
      await waitForExit(pid, 2_000);
      expect(isAlive(pid)).toBe(false);
    }

    const next = await session.run("true", { timeoutMs: TIMEOUT });
    expect(next.exitCode).toBe(0);
    expect(session.pid).toBeTypeOf("number");
  });

  it("kills the process group on timeout and starts a fresh shell next", async () => {
    const session = makeSession();
    const pid = session.pid;
    expect(pid).toBeTypeOf("number");

    const result = await session.run("sleep 30", {
      timeoutMs: 300,
    });

    expect(result.timedOut).toBe(true);
    expect(session.pid).toBeUndefined();
    if (pid !== undefined) {
      await waitForExit(pid, 2_000);
      expect(isAlive(pid)).toBe(false);
    }

    const next = await session.run("true", { timeoutMs: TIMEOUT });
    expect(next.exitCode).toBe(0);
    expect(session.pid).toBeTypeOf("number");
    expect(session.pid).not.toBe(pid);
  });

  it("disposes the shell process and settles a pending command", async () => {
    const session = makeSession();
    const pid = session.pid;
    expect(pid).toBeTypeOf("number");

    const pending = session.run("sleep 30", { timeoutMs: TIMEOUT });
    await new Promise((resolve) => setTimeout(resolve, 150));
    session.dispose();

    const result = await pending;
    expect(result.output).toContain("Shell session closed");
    if (pid !== undefined) {
      await waitForExit(pid, 2_000);
      expect(isAlive(pid)).toBe(false);
    }
    expect(session.pid).toBeUndefined();
  });

  it("keeps one session per conversation key", () => {
    const host = (key: string) =>
      ({
        session: { promptCacheKey: () => key },
      }) as unknown as ReturnType<typeof engineServices>;

    const first = runWithEngineServices(host("session-a"), () =>
      getShellSession(),
    );
    const sameAgain = runWithEngineServices(host("session-a"), () =>
      getShellSession(),
    );
    const other = runWithEngineServices(host("session-b"), () =>
      getShellSession(),
    );

    expect(sameAgain).toBe(first);
    expect(other).not.toBe(first);
  });

  it("queues concurrent commands in order instead of failing one", async () => {
    const session = makeSession();

    const first = session.run(
      "sleep 0.3 && printf one && export TNT_QUEUED=first",
      { timeoutMs: TIMEOUT },
    );
    const second = session.run("printf two:$TNT_QUEUED", {
      timeoutMs: TIMEOUT,
    });

    const [firstResult, secondResult] = await Promise.all([first, second]);
    expect(firstResult.exitCode).toBe(0);
    expect(firstResult.output).toBe("one");
    expect(secondResult.output).toBe("two:first");
  });

  it("settles queued commands when the session is disposed", async () => {
    const session = makeSession();

    const first = session.run("sleep 30", { timeoutMs: TIMEOUT });
    const second = session.run("printf never", { timeoutMs: TIMEOUT });
    await new Promise((resolve) => setTimeout(resolve, 150));
    session.dispose();

    const [firstResult, secondResult] = await Promise.all([first, second]);
    expect(firstResult.output).toContain("Shell session closed");
    expect(secondResult.output).toContain("Shell session closed");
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

  it("streams the command's output without the completion marker", async () => {
    const session = makeSession();
    const chunks: string[] = [];
    const result = await session.run(
      "printf 'first\\n'; sleep 0.2; printf 'second\\n'",
      {
        timeoutMs: TIMEOUT,
        onData: (chunk) => chunks.push(chunk),
      },
    );
    const streamed = chunks.join("");
    expect(streamed).toContain("first");
    expect(streamed).toContain("second");
    expect(streamed).not.toContain("__TNT_DONE_");
    expect(result.output).toContain("second");
  });
  it("does not let command output forge the completion marker", async () => {
    const session = makeSession();

    const forged = await session.run(
      'printf "\\n__TNT_DONE_1__/tmp\\0370\\n"; echo AFTER; exit 3',
      { timeoutMs: TIMEOUT },
    );
    expect(forged.output).toContain("__TNT_DONE_1__/tmp");
    expect(forged.output).toContain("AFTER");
    expect(forged.output).toContain("Shell session ended");
    expect(forged.exitCode).toBeNull();
    expect(forged.cwd).not.toBe("/tmp");

    const next = await session.run("echo NEXT", { timeoutMs: TIMEOUT });
    expect(next.output).toBe("NEXT\n");
    expect(next.exitCode).toBe(0);
  });

  it("does not let non-nonce markers with a status shape settle a command", async () => {
    const session = makeSession();

    const forged = await session.run(
      'printf "\\n__TNT_DONE_9999999999999999__%s\\0370\\n" "$PWD"; echo AFTER',
      { timeoutMs: TIMEOUT },
    );
    expect(forged.output).toContain("AFTER");
    expect(forged.exitCode).toBe(0);
  });

  it("settles the pending command when stdin breaks", async () => {
    const session = makeSession();
    const stdin = (
      session as unknown as {
        child: { stdin: { write: (text: string) => void } } | null;
      }
    ).child?.stdin;
    expect(stdin).toBeDefined();
    const error = Object.assign(new Error("write EPIPE"), { code: "EPIPE" });
    if (stdin) {
      stdin.write = () => {
        throw error;
      };
    }

    const pending = session.run("echo never", { timeoutMs: TIMEOUT });
    const result = await pending;
    expect(result.output).toContain("Could not write to the shell session");
    expect(result.exitCode).toBeNull();

    const next = await session.run("echo NEXT", { timeoutMs: TIMEOUT });
    expect(next.output).toBe("NEXT\n");
    expect(next.exitCode).toBe(0);
  });

  it("clears buffered output on kill so the next shell stays clean", async () => {
    const session = makeSession();

    const timedOut = await session.run("printf stale && sleep 30", {
      timeoutMs: 300,
    });
    expect(timedOut.timedOut).toBe(true);
    expect(session.pid).toBeUndefined();

    const next = await session.run("printf clean", { timeoutMs: TIMEOUT });
    expect(next.output).toBe("clean");
    expect(next.exitCode).toBe(0);
  });

  it("starts a queued command's timeout when execution starts", async () => {
    const session = makeSession();

    const first = session.run("sleep 0.4 && printf first", {
      timeoutMs: TIMEOUT,
    });
    const second = session.run("printf second", { timeoutMs: 200 });

    const [firstResult, secondResult] = await Promise.all([first, second]);
    expect(firstResult.output).toBe("first");
    expect(secondResult.output).toBe("second");
    expect(secondResult.timedOut).toBe(false);
  });

  it("resolves a detached run early and still streams its output", async () => {
    const session = makeSession();
    const token = {};
    const started = Date.now();
    const pending = session.run("sleep 0.4 && printf done", {
      timeoutMs: TIMEOUT,
      token,
    });
    await new Promise((resolve) => setTimeout(resolve, 100));

    const chunks: string[] = [];
    let finished: ShellRunResult | undefined;
    const detached = session.detach(
      {
        onOutput: (chunk) => chunks.push(chunk),
        onFinish: (result) => {
          finished = result;
        },
      },
      token,
    );

    expect(detached).toBeDefined();
    expect(detached?.outputSoFar).toBe("");
    const early = await pending;
    expect(early.detached).toBe(true);
    expect(early.exitCode).toBeNull();
    expect(Date.now() - started).toBeLessThan(1_000);

    // The serial chain is still held by the detached command, so the next
    // command waits for it instead of interleaving with it.
    const next = await session.run("printf second", { timeoutMs: TIMEOUT });
    expect(next.output).toBe("second");
    expect(next.exitCode).toBe(0);
    expect(finished?.exitCode).toBe(0);
    expect(finished?.output).toBe("done");
    expect(chunks.join("")).toBe("done");
  });

  describe("interactive prompts", () => {
    it("asks for an answer when a command stops at a prompt and feeds it back", async () => {
      const session = makeSession();
      const asked: Array<{ kind: string; masked: boolean; prompt: string }> =
        [];

      const result = await session.run(
        'printf "Proceed? [Y/n] "; read answer; printf "got:%s" "$answer"',
        {
          timeoutMs: TIMEOUT,
          onInputRequest: async (prompt) => {
            asked.push(prompt);
            return { status: "answered", value: "y" };
          },
        },
      );

      expect(asked).toEqual([
        { kind: "confirmation", masked: false, prompt: "Proceed? [Y/n]" },
      ]);
      expect(result.output).toContain("Proceed? [Y/n]");
      expect(result.output).toContain("got:y");
      expect(result.exitCode).toBe(0);
    }, 15_000);

    it("marks a password prompt as masked and never echoes the answer", async () => {
      const session = makeSession();
      const asked: Array<{ kind: string; masked: boolean }> = [];

      const result = await session.run(
        'printf "Password: "; read secret; printf "len:%s" "${#secret}"',
        {
          timeoutMs: TIMEOUT,
          onInputRequest: async (prompt) => {
            asked.push(prompt);
            return { status: "answered", value: "hunter2" };
          },
        },
      );

      expect(asked[0]).toMatchObject({ kind: "password", masked: true });
      expect(result.output).toContain("Password:");
      expect(result.output).toContain("len:7");
      expect(result.output).not.toContain("hunter2");
      expect(result.exitCode).toBe(0);
    }, 15_000);

    it("stops the command and reports cancellation when the prompt is cancelled", async () => {
      const session = makeSession();
      const result = await session.run('printf "Password: "; read secret', {
        timeoutMs: TIMEOUT,
        onInputRequest: async () => ({ status: "cancelled" }),
      });

      expect(result.aborted).toBe(true);
      expect(result.output).toContain("Input cancelled");
      expect(session.pid).toBeUndefined();

      const next = await session.run("printf alive", { timeoutMs: TIMEOUT });
      expect(next.output).toBe("alive");
      expect(next.exitCode).toBe(0);
    }, 15_000);

    it("reports a prompt when no surface can answer instead of waiting", async () => {
      const session = makeSession();
      const started = Date.now();
      const result = await session.run(
        'printf "Proceed? [Y/n] "; read answer',
        {
          timeoutMs: TIMEOUT,
          onInputRequest: async () => ({ status: "unavailable" }),
        },
      );

      expect(Date.now() - started).toBeLessThan(5_000);
      expect(result.output).toContain("no interactive surface");
      expect(result.output).toContain("Proceed? [Y/n]");

      const next = await session.run("printf alive", { timeoutMs: TIMEOUT });
      expect(next.output).toBe("alive");
    }, 15_000);

    it("does not count the time spent waiting for a person as a timeout", async () => {
      const session = makeSession();
      const result = await session.run(
        'printf "Proceed? [Y/n] "; read answer; printf "got:%s" "$answer"',
        {
          timeoutMs: 2_000,
          onInputRequest: async () => {
            await new Promise((resolve) => setTimeout(resolve, 1_000));
            return { status: "answered", value: "n" };
          },
        },
      );

      expect(result.timedOut).toBe(false);
      expect(result.output).toContain("got:n");
      expect(result.exitCode).toBe(0);
    }, 15_000);

    it("feeds pre-supplied stdin without asking the surface", async () => {
      const session = makeSession();
      let asked = 0;
      const result = await session.run(
        'read answer; printf "got:%s" "$answer"',
        {
          timeoutMs: TIMEOUT,
          stdinData: "y",
          onInputRequest: async () => {
            asked += 1;
            return { status: "answered", value: "" };
          },
        },
      );

      expect(asked).toBe(0);
      expect(result.output).toContain("got:y");
      expect(result.exitCode).toBe(0);
    }, 15_000);
  });

  it("does not detach a run that another caller owns", async () => {
    const session = makeSession();
    const token = {};
    const pending = session.run("sleep 0.2 && printf ok", {
      timeoutMs: TIMEOUT,
      token,
    });
    await new Promise((resolve) => setTimeout(resolve, 50));

    expect(session.canDetach({})).toBe(false);
    expect(session.detach({ onFinish: () => {} }, {})).toBeUndefined();

    const result = await pending;
    expect(result.detached).toBeUndefined();
    expect(result.output).toBe("ok");
  });

  it("reports that nothing can be detached when the session is idle", () => {
    const session = makeSession();
    expect(session.canDetach()).toBe(false);
    expect(session.detach({ onFinish: () => {} })).toBeUndefined();
  });

  it("stops a detached run and frees the next command", async () => {
    const session = makeSession();
    const token = {};
    const pending = session.run("printf started; sleep 30", {
      timeoutMs: TIMEOUT,
      token,
    });
    await new Promise((resolve) => setTimeout(resolve, 150));

    let finished: ShellRunResult | undefined;
    expect(
      session.detach(
        {
          onFinish: (result) => {
            finished = result;
          },
        },
        token,
      ),
    ).toBeDefined();
    const early = await pending;
    expect(early.detached).toBe(true);

    expect(session.stopDetached(token)).toBe(true);
    const next = await session.run("printf alive", { timeoutMs: TIMEOUT });
    expect(next.output).toBe("alive");
    expect(next.exitCode).toBe(0);
    expect(finished?.aborted).toBe(true);
    expect(finished?.output).toContain("the background job was cancelled");
  });
});
