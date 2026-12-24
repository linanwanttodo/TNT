import { spawnSync } from "child_process";
import fs from "fs";
import os from "os";
import path from "path";

import { runInWorkspaceScope } from "core/util/workspaceScope.js";
import { afterEach, beforeEach, describe, expect, it } from "vitest";

import { textRun } from "../../test-utils/toolText.js";
import { bubblewrapBinary } from "core/sandbox/policy.js";
import { jobManager } from "core/services/JobManager.js";

import { checkBackgroundJobTool } from "core/tools/checkBackgroundJob.js";
import { runTerminalCommandTool } from "core/tools/runTerminalCommand.js";
import { resetShellSessionsForTests } from "core/tools/shellSession.js";
import { setTerminalRunner } from "core/tools/terminalRunner.js";

const runText = textRun(runTerminalCommandTool);
const ENV_KEYS = [
  "TNT_SANDBOX",
  "TNT_SANDBOX_NETWORK",
  "TNT_BWRAP",
  "TNT_PERSISTENT_SHELL",
];

const roots: string[] = [];
let saved: Array<[string, string | undefined]> = [];

beforeEach(() => {
  saved = ENV_KEYS.map((key) => [key, process.env[key]]);
  for (const key of ENV_KEYS) delete process.env[key];
});

afterEach(() => {
  resetShellSessionsForTests();
  jobManager.killAllJobs();
  setTerminalRunner(null);
  for (const [key, value] of saved) {
    if (value === undefined) delete process.env[key];
    else process.env[key] = value;
  }
  saved = [];
  for (const root of roots.splice(0)) {
    fs.rmSync(root, { recursive: true, force: true });
  }
});

function tempDir(prefix: string): string {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), prefix));
  roots.push(dir);
  return dir;
}

const bwrap = bubblewrapBinary();

/**
 * A fixed, minimal invocation used only to ask whether bubblewrap can run on
 * this machine. Kept independent of buildSandboxArgs so a regression in the
 * argument construction fails the enforcement cases instead of skipping them.
 */
function bubblewrapProbeArgs(workspace: string): string[] {
  return [
    "--die-with-parent",
    "--new-session",
    "--unshare-all",
    "--ro-bind",
    "/",
    "/",
    "--proc",
    "/proc",
    "--dev",
    "/dev",
    "--ro-bind",
    workspace,
    workspace,
    "--chdir",
    workspace,
    "--",
  ];
}

function sandboxUsable(): boolean {
  if (!bwrap) return false;
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-tool-probe-"));
  try {
    const args = [...bubblewrapProbeArgs(dir), "/bin/true"];
    return spawnSync(bwrap, args, { timeout: 10_000 }).status === 0;
  } finally {
    fs.rmSync(dir, { recursive: true, force: true });
  }
}

const usable = sandboxUsable();

async function outcome(pending: Promise<string>): Promise<string> {
  try {
    return await pending;
  } catch (error) {
    return String(error);
  }
}

describe("sandbox notice in the Bash tool result", () => {
  it("explains full access on the one-shot path when it was requested", async () => {
    process.env.TNT_SANDBOX = "danger-full-access";
    process.env.TNT_PERSISTENT_SHELL = "0";

    const result = await runText({ command: "echo hello", fresh: true });

    expect(result.split("\n")[0]).toMatch(/^\[sandbox\] .*danger-full-access/);
    expect(result).toContain("hello");
  });

  it("explains full access on the persistent shell path", async () => {
    process.env.TNT_SANDBOX = "danger-full-access";

    const result = await runText({ command: "echo hello" });

    expect(result.split("\n")[0]).toMatch(/^\[sandbox\] .*danger-full-access/);
    expect(result).toContain("hello");
  });

  it.skipIf(process.platform === "win32")(
    "keeps the notice on a failed one-shot command",
    async () => {
      process.env.TNT_SANDBOX = "danger-full-access";
      process.env.TNT_PERSISTENT_SHELL = "0";

      const result = await outcome(
        runText({ command: "printf oops >&2; exit 3", fresh: true }),
      );

      expect(result).toMatch(/^\[sandbox\] .*danger-full-access/);
      expect(result).toMatch(/exit code 3/);
    },
  );

  it("explains a missing bubblewrap when a level was requested", async () => {
    process.env.TNT_SANDBOX = "read-only";
    process.env.TNT_BWRAP = path.join(os.tmpdir(), "tnt-no-such-bwrap");
    process.env.TNT_PERSISTENT_SHELL = "0";

    const result = await runText({ command: "echo hello", fresh: true });

    expect(result.split("\n")[0]).toMatch(/^\[sandbox\] .*/);
    expect(result).toContain("hello");
  });

  it("shows the reason when a background job cannot be sandboxed", async () => {
    process.env.TNT_SANDBOX = "danger-full-access";

    const result = await runText({
      command: "echo bg",
      run_in_background: true,
    });

    expect(result.split("\n")[0]).toMatch(/^\[sandbox\] .*danger-full-access/);
    expect(result).toContain("Command started in background");
  });

  it("warns that the editor terminal runs the command without the sandbox", async () => {
    process.env.TNT_SANDBOX = "read-only";
    setTerminalRunner({
      run: async () => ({ output: "done\n", exitCode: 0, timedOut: false }),
    });

    const result = await runText({ command: "printf done" });

    expect(result.split("\n")[0]).toMatch(/^\[sandbox\] .*editor terminal/);
    expect(result).toContain("done");
  });

  it("keeps the editor terminal warning when the runner rejects", async () => {
    process.env.TNT_SANDBOX = "read-only";
    setTerminalRunner({
      run: async () => {
        throw new Error("terminal.create failed");
      },
    });

    await expect(runText({ command: "printf done" })).rejects.toThrow(
      /^\[sandbox\] .*editor terminal[\s\S]*terminal\.create failed/,
    );
  });

  it("stays quiet when no level was requested", async () => {
    process.env.TNT_PERSISTENT_SHELL = "0";

    const result = await runText({ command: "echo hello", fresh: true });

    expect(result.trim()).toBe("hello");
  });
});

describe.skipIf(!usable)("sandbox enforcement through the Bash tool", () => {
  it("read-only blocks writes inside and outside the workspace on both paths", async () => {
    process.env.TNT_SANDBOX = "read-only";
    const ws = tempDir("tnt-tool-ws-");
    const outside = tempDir("tnt-tool-out-");
    const oneShotInside = path.join(ws, "oneshot-inside.txt");
    const persistentInside = path.join(ws, "persistent-inside.txt");
    const oneShotOutside = path.join(outside, "oneshot-outside.txt");
    const persistentOutside = path.join(outside, "persistent-outside.txt");

    await runInWorkspaceScope(ws, async () => {
      const oneShotIn = await outcome(
        runText({ command: `printf x > '${oneShotInside}'`, fresh: true }),
      );
      const oneShotOut = await outcome(
        runText({ command: `printf x > '${oneShotOutside}'`, fresh: true }),
      );
      const persistentIn = await outcome(
        runText({ command: `printf x > '${persistentInside}'` }),
      );
      const persistentOut = await outcome(
        runText({ command: `printf x > '${persistentOutside}'` }),
      );

      expect(oneShotIn).toMatch(/exit code|Read-only|Permission denied/i);
      expect(oneShotOut).toMatch(/exit code|Read-only|Permission denied/i);
      expect(persistentIn).toMatch(/Exit code|Read-only|Permission denied/i);
      expect(persistentOut).toMatch(/Exit code|Read-only|Permission denied/i);
    });

    expect(fs.existsSync(oneShotInside)).toBe(false);
    expect(fs.existsSync(persistentInside)).toBe(false);
    expect(fs.existsSync(oneShotOutside)).toBe(false);
    expect(fs.existsSync(persistentOutside)).toBe(false);
  });

  it("workspace-write allows writes inside the workspace but not outside it", async () => {
    process.env.TNT_SANDBOX = "workspace-write";
    const ws = tempDir("tnt-tool-ws-");
    const outside = tempDir("tnt-tool-out-");
    const oneShotInside = path.join(ws, "oneshot-inside.txt");
    const persistentInside = path.join(ws, "persistent-inside.txt");
    const oneShotOutside = path.join(outside, "oneshot-outside.txt");
    const persistentOutside = path.join(outside, "persistent-outside.txt");

    await runInWorkspaceScope(ws, async () => {
      await runText({
        command: `printf one > '${oneShotInside}'`,
        fresh: true,
      });
      await runText({ command: `printf two > '${persistentInside}'` });
      const oneShotOut = await outcome(
        runText({ command: `printf x > '${oneShotOutside}'`, fresh: true }),
      );
      const persistentOut = await outcome(
        runText({ command: `printf x > '${persistentOutside}'` }),
      );

      expect(oneShotOut).toMatch(/exit code|Read-only|Permission denied/i);
      expect(persistentOut).toMatch(/Exit code|Read-only|Permission denied/i);
    });

    expect(fs.readFileSync(oneShotInside, "utf8")).toBe("one");
    expect(fs.readFileSync(persistentInside, "utf8")).toBe("two");
    expect(fs.existsSync(oneShotOutside)).toBe(false);
    expect(fs.existsSync(persistentOutside)).toBe(false);
  });

  it("honours TNT_SANDBOX_NETWORK on both paths", async () => {
    process.env.TNT_SANDBOX = "workspace-write";
    const ws = tempDir("tnt-tool-ws-");
    const hostNetwork = fs.readlinkSync("/proc/self/ns/net");

    await runInWorkspaceScope(ws, async () => {
      const sharedPersistent = await runText({
        command: "readlink /proc/self/ns/net",
      });
      const sharedOneShot = await runText({
        command: "readlink /proc/self/ns/net",
        fresh: true,
      });
      expect(sharedPersistent.trim()).toBe(hostNetwork);
      expect(sharedOneShot.trim()).toBe(hostNetwork);

      process.env.TNT_SANDBOX_NETWORK = "0";
      resetShellSessionsForTests();
      const isolatedPersistent = await runText({
        command: "readlink /proc/self/ns/net",
      });
      const isolatedOneShot = await runText({
        command: "readlink /proc/self/ns/net",
        fresh: true,
      });
      expect(isolatedPersistent.trim()).not.toBe(hostNetwork);
      expect(isolatedOneShot.trim()).not.toBe(hostNetwork);
    });
  });

  it("runs background jobs under the sandbox too", async () => {
    process.env.TNT_SANDBOX = "read-only";
    const ws = tempDir("tnt-tool-ws-");
    const target = path.join(ws, "background.txt");
    const started = await runInWorkspaceScope(ws, () =>
      runText({ command: `printf bg > '${target}'`, run_in_background: true }),
    );
    const jobId = started.match(/Job ID: (\S+)/)?.[1] as string;
    expect(jobId).toBeDefined();
    const checked = await (checkBackgroundJobTool.run as any)({
      job_id: jobId,
      block_until_ms: 10_000,
    });
    expect(JSON.parse(checked).status).not.toBe("running");
    expect(fs.existsSync(target)).toBe(false);
  });

  it("lets a background job write inside the workspace at workspace-write", async () => {
    process.env.TNT_SANDBOX = "workspace-write";
    const ws = tempDir("tnt-tool-ws-");
    const target = path.join(ws, "background.txt");
    const started = await runInWorkspaceScope(ws, () =>
      runText({ command: `printf bg > '${target}'`, run_in_background: true }),
    );
    const jobId = started.match(/Job ID: (\S+)/)?.[1] as string;
    await (checkBackgroundJobTool.run as any)({
      job_id: jobId,
      block_until_ms: 10_000,
    });
    expect(fs.readFileSync(target, "utf8")).toBe("bg");
  });
});
