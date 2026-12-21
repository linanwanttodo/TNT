import { spawnSync } from "child_process";
import fs from "fs";
import os from "os";
import path from "path";

import { afterEach, describe, expect, it } from "vitest";

import {
  bubblewrapBinary,
  sandboxLevelFromEnv,
  sandboxPolicyFromEnv,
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
    expect(sandboxLevelFromEnv("danger-full-access")).toBe(
      "danger-full-access",
    );
  });

  it("reads level and network from the environment", () => {
    const previousLevel = process.env.TNT_SANDBOX;
    const previousNetwork = process.env.TNT_SANDBOX_NETWORK;
    try {
      process.env.TNT_SANDBOX = "workspace-write";
      delete process.env.TNT_SANDBOX_NETWORK;
      expect(sandboxPolicyFromEnv()).toMatchObject({
        level: "workspace-write",
        network: true,
      });

      process.env.TNT_SANDBOX = "read-only";
      process.env.TNT_SANDBOX_NETWORK = "0";
      expect(sandboxPolicyFromEnv()).toMatchObject({
        level: "read-only",
        network: false,
      });
    } finally {
      if (previousLevel === undefined) delete process.env.TNT_SANDBOX;
      else process.env.TNT_SANDBOX = previousLevel;
      if (previousNetwork === undefined)
        delete process.env.TNT_SANDBOX_NETWORK;
      else process.env.TNT_SANDBOX_NETWORK = previousNetwork;
    }
  });

  it.runIf(process.platform === "linux")(
    "honours TNT_BWRAP when it points at an existing binary",
    () => {
      const previous = process.env.TNT_BWRAP;
      const fake = path.join(os.tmpdir(), `tnt-fake-bwrap-${process.pid}`);
      fs.writeFileSync(fake, "");
      try {
        process.env.TNT_BWRAP = fake;
        expect(bubblewrapBinary()).toBe(fake);
      } finally {
        fs.rmSync(fake, { force: true });
        if (previous === undefined) delete process.env.TNT_BWRAP;
        else process.env.TNT_BWRAP = previous;
      }
    },
  );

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
    expect(wrapped.reason).toBeUndefined();
  });

  it.skipIf(bwrap)(
    "falls back with a reason when bubblewrap is not available",
    () => {
      const wrapped = wrapWithSandbox(
        "/bin/sh",
        ["-c", "true"],
        policy({ level: "read-only" }),
      );
      expect(wrapped).toMatchObject({
        command: "/bin/sh",
        args: ["-c", "true"],
        sandboxed: false,
      });
      expect(wrapped.reason).toMatch(/bubblewrap|Linux/);
    },
  );

  it.skipIf(!bwrap)(
    "mounts the workspace read-only and exposes nothing writable at read-only",
    () => {
      const sample = policy({ level: "read-only" });
      const wrapped = wrapWithSandbox("/bin/sh", ["-c", "true"], sample);
      expect(wrapped.sandboxed).toBe(true);
      expect(wrapped.command).toBe(bwrap);
      expect(wrapped.args).toContain("--ro-bind");
      expect(wrapped.args).toContain(sample.workspace);
      expect(wrapped.args.join(" ")).not.toMatch(
        new RegExp(`--bind ${sample.workspace} ${sample.workspace}`),
      );
    },
  );

  it.skipIf(!bwrap)(
    "mounts the workspace writable at workspace-write",
    () => {
      const sample = policy();
      const wrapped = wrapWithSandbox("/bin/sh", ["-c", "true"], sample);
      const joined = wrapped.args.join(" ");
      expect(joined).toContain(`--bind ${sample.workspace} ${sample.workspace}`);
      expect(joined).toContain("--unshare-all");
      expect(joined).toContain("--share-net");
    },
  );

  it.skipIf(!bwrap)("drops the network namespace when network is off", () => {
    const wrapped = wrapWithSandbox(
      "/bin/sh",
      ["-c", "true"],
      policy({ network: false }),
    );
    expect(wrapped.args).toContain("--unshare-all");
    expect(wrapped.args).not.toContain("--share-net");
  });

  it.skipIf(!sandboxUsable())(
    "runs a command inside the sandbox when bwrap is usable",
    () => {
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
    },
  );

  it.skipIf(!sandboxUsable())("rejects a workspace write at read-only", () => {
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
