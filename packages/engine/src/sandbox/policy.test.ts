import { spawnSync } from "child_process";
import fs from "fs";
import os from "os";
import path from "path";

import { afterEach, describe, expect, it } from "vitest";

import {
  bubblewrapBinary,
  sandboxLevelFromEnv,
  wrapWithSandbox,
  type SandboxPolicy,
} from "./policy.js";

const roots: string[] = [];

afterEach(() => {
  for (const root of roots.splice(0)) {
    fs.rmSync(root, { recursive: true, force: true });
  }
});

function policy(overrides: Partial<SandboxPolicy> = {}): SandboxPolicy {
  const workspace = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-sandbox-"));
  roots.push(workspace);
  return {
    level: "workspace-write",
    network: true,
    workspace,
    ...overrides,
  };
}

const bwrap = bubblewrapBinary();

function sandboxUsable(): boolean {
  if (!bwrap) return false;
  const probe = spawnSync(bwrap, ["--ro-bind", "/", "/", "--", "/bin/true"], {
    timeout: 5_000,
  });
  return probe.status === 0;
}

describe("sandbox policy", () => {
  it("defaults to full access and parses only the known levels", () => {
    expect(sandboxLevelFromEnv(undefined)).toBe("danger-full-access");
    expect(sandboxLevelFromEnv("nonsense")).toBe("danger-full-access");
    expect(sandboxLevelFromEnv("read-only")).toBe("read-only");
    expect(sandboxLevelFromEnv("workspace-write")).toBe("workspace-write");
  });

  it("leaves the command alone at full access", () => {
    const wrapped = wrapWithSandbox(
      "/bin/sh",
      ["-c", "true"],
      policy({ level: "danger-full-access" }),
      "/",
    );
    expect(wrapped).toMatchObject({
      command: "/bin/sh",
      args: ["-c", "true"],
      sandboxed: false,
    });
  });

  it("mounts the workspace read-only at the read-only level", () => {
    const sample = policy({ level: "read-only" });
    if (!bwrap) {
      expect(wrapWithSandbox("/bin/sh", ["-c", "true"], sample).reason).toMatch(
        /bubblewrap/,
      );
      return;
    }
    const wrapped = wrapWithSandbox("/bin/sh", ["-c", "true"], sample);
    expect(wrapped.sandboxed).toBe(true);
    expect(wrapped.command).toBe(bwrap);
    expect(wrapped.args).toContain("--ro-bind");
    expect(wrapped.args).toContain(sample.workspace);
    expect(wrapped.args.join(" ")).not.toMatch(
      new RegExp(`--bind ${sample.workspace} ${sample.workspace}`),
    );
  });

  it("mounts the workspace writable at workspace-write", () => {
    if (!bwrap) return;
    const sample = policy();
    const wrapped = wrapWithSandbox("/bin/sh", ["-c", "true"], sample);
    const joined = wrapped.args.join(" ");
    expect(joined).toContain(`--bind ${sample.workspace} ${sample.workspace}`);
    expect(joined).toContain("--unshare-all");
    expect(joined).toContain("--share-net");
  });

  it("drops the network namespace when network is off", () => {
    if (!bwrap) return;
    const wrapped = wrapWithSandbox(
      "/bin/sh",
      ["-c", "true"],
      policy({ network: false }),
    );
    expect(wrapped.args).toContain("--unshare-all");
    expect(wrapped.args).not.toContain("--share-net");
  });

  it("runs a command inside the sandbox when bwrap is usable", () => {
    if (!sandboxUsable()) return;
    const sample = policy();
    const wrapped = wrapWithSandbox(
      "/bin/sh",
      ["-c", "printf sandboxed"],
      sample,
    );
    const result = spawnSync(wrapped.command, wrapped.args, {
      encoding: "utf-8",
      timeout: 10_000,
    });
    expect(result.status).toBe(0);
    expect(result.stdout).toBe("sandboxed");
  });

  it("rejects a workspace write at read-only", () => {
    if (!sandboxUsable()) return;
    const sample = policy({ level: "read-only" });
    const target = path.join(sample.workspace, "out.txt");
    const wrapped = wrapWithSandbox(
      "/bin/sh",
      ["-c", `printf nope > ${target}`],
      sample,
    );
    const result = spawnSync(wrapped.command, wrapped.args, {
      encoding: "utf-8",
      timeout: 10_000,
    });
    expect(result.status).not.toBe(0);
    expect(fs.existsSync(target)).toBe(false);
  });
});
