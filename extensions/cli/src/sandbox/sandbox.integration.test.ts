import { spawnSync } from "child_process";
import fs from "fs";
import os from "os";
import path from "path";

import { afterEach, describe, expect, it } from "vitest";

import {
  bubblewrapBinary,
  wrapWithSandbox,
  type SandboxPolicy,
} from "core/sandbox/policy.js";

const roots: string[] = [];

function tempDir(prefix: string): string {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), prefix));
  roots.push(dir);
  return dir;
}

function policy(overrides: Partial<SandboxPolicy> = {}): SandboxPolicy {
  return {
    level: "workspace-write",
    network: true,
    workspace: tempDir("tnt-sandbox-ws-"),
    ...overrides,
  };
}

afterEach(() => {
  for (const root of roots.splice(0)) {
    fs.rmSync(root, { recursive: true, force: true });
  }
});

const bwrap = bubblewrapBinary();

/**
 * A fixed, minimal invocation used only to ask whether bubblewrap can run on
 * this machine at all. It is deliberately independent of buildSandboxArgs, so
 * a regression in the argument construction fails the enforcement cases below
 * instead of silently skipping them.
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
  const probe = policy({ level: "read-only" });
  const result = spawnSync(
    bwrap,
    [...bubblewrapProbeArgs(probe.workspace), "/bin/true"],
    { timeout: 10_000 },
  );
  return result.status === 0;
}

const usable = sandboxUsable();

function runSandbox(sample: SandboxPolicy, command: string) {
  const wrapped = wrapWithSandbox("/bin/sh", ["-c", command], sample);
  return spawnSync(wrapped.command, wrapped.args, {
    encoding: "utf8",
    timeout: 10_000,
  });
}

describe.skipIf(!usable)("bubblewrap enforcement", () => {
  it("read-only refuses writes inside the workspace and outside it", () => {
    const sample = policy({ level: "read-only" });
    const outside = tempDir("tnt-sandbox-outside-");
    const seed = path.join(sample.workspace, "seed.txt");
    const inside = path.join(sample.workspace, "inside.txt");
    const outsideFile = path.join(outside, "outside.txt");
    fs.writeFileSync(seed, "seed\n");

    const result = runSandbox(
      sample,
      `printf x > '${inside}' || echo INSIDE-DENIED; printf y > '${outsideFile}' || echo OUTSIDE-DENIED; cat '${seed}'`,
    );

    expect(result.status).toBe(0);
    expect(result.stdout).toContain("INSIDE-DENIED");
    expect(result.stdout).toContain("OUTSIDE-DENIED");
    expect(result.stdout).toContain("seed");
    expect(fs.existsSync(inside)).toBe(false);
    expect(fs.existsSync(outsideFile)).toBe(false);
  });

  it("workspace-write allows writes inside the workspace but not outside it", () => {
    const sample = policy({ level: "workspace-write" });
    const outside = tempDir("tnt-sandbox-outside-");
    const inside = path.join(sample.workspace, "inside.txt");
    const outsideFile = path.join(outside, "outside.txt");

    const result = runSandbox(
      sample,
      `printf hello > '${inside}' && echo INSIDE-OK; printf y > '${outsideFile}' || echo OUTSIDE-DENIED`,
    );

    expect(result.status).toBe(0);
    expect(result.stdout).toContain("INSIDE-OK");
    expect(result.stdout).toContain("OUTSIDE-DENIED");
    expect(fs.readFileSync(inside, "utf8")).toBe("hello");
    expect(fs.existsSync(outsideFile)).toBe(false);
  });

  it("gives the command its own PID namespace and a writable /dev/null", () => {
    const sample = policy({ level: "workspace-write" });

    const result = runSandbox(
      sample,
      "printf ok > /dev/null && echo DEVNULL-OK; readlink /proc/self/ns/pid",
    );

    expect(result.status).toBe(0);
    const [devnull, pidNamespace] = result.stdout.trim().split("\n");
    expect(devnull).toBe("DEVNULL-OK");
    expect(pidNamespace).toBeTruthy();
    expect(pidNamespace).not.toBe(fs.readlinkSync("/proc/self/ns/pid"));
  });

  it("hides host processes from /proc and keeps a private writable /tmp", () => {
    const sample = policy({ level: "workspace-write" });
    const probe = path.join(
      os.tmpdir(),
      `tnt-sandbox-private-tmp-${process.pid}-${Date.now()}`,
    );

    const result = runSandbox(
      sample,
      `test -d /proc/${process.pid} && echo HOST-PID-VISIBLE || echo HOST-PID-HIDDEN; printf t > '${probe}' && echo TMP-OK`,
    );

    expect(result.status).toBe(0);
    expect(result.stdout).toContain("HOST-PID-HIDDEN");
    expect(result.stdout).toContain("TMP-OK");
    // The file landed in the sandbox's own tmpfs, not on the host.
    expect(fs.existsSync(probe)).toBe(false);
  });

  it("shares the host network only when network is on", () => {
    const hostNetwork = fs.readlinkSync("/proc/self/ns/net");

    const shared = runSandbox(
      policy({ network: true }),
      "readlink /proc/self/ns/net",
    );
    expect(shared.status).toBe(0);
    expect(shared.stdout.trim()).toBe(hostNetwork);

    const isolated = runSandbox(
      policy({ network: false }),
      "readlink /proc/self/ns/net",
    );
    expect(isolated.status).toBe(0);
    expect(isolated.stdout.trim()).not.toBe(hostNetwork);
  });
});
