import fs from "fs";
import os from "os";
import path from "path";

import { afterEach, describe, expect, it } from "vitest";

import {
  bubblewrapBinary,
  buildSandboxArgs,
  sandboxLevelFromEnv,
  sandboxNotice,
  sandboxPolicyFromEnv,
  withSandboxNotice,
  withSandboxNoticeOn,
  wrapWithSandbox,
  type SandboxPolicy,
} from "core/sandbox/policy.js";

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
        requested: "workspace-write",
      });

      process.env.TNT_SANDBOX = "read-only";
      process.env.TNT_SANDBOX_NETWORK = "0";
      expect(sandboxPolicyFromEnv()).toMatchObject({
        level: "read-only",
        network: false,
        requested: "read-only",
      });

      delete process.env.TNT_SANDBOX;
      expect(sandboxPolicyFromEnv()).toMatchObject({
        level: "danger-full-access",
        requested: undefined,
      });
    } finally {
      if (previousLevel === undefined) delete process.env.TNT_SANDBOX;
      else process.env.TNT_SANDBOX = previousLevel;
      if (previousNetwork === undefined) delete process.env.TNT_SANDBOX_NETWORK;
      else process.env.TNT_SANDBOX_NETWORK = previousNetwork;
    }
  });

  it.runIf(process.platform === "linux")(
    "honours TNT_BWRAP only when it points at an executable file",
    () => {
      const previous = process.env.TNT_BWRAP;
      const fake = path.join(os.tmpdir(), `tnt-fake-bwrap-${process.pid}`);
      fs.writeFileSync(fake, "");
      try {
        process.env.TNT_BWRAP = fake;
        expect(bubblewrapBinary()).toBeNull();
        fs.chmodSync(fake, 0o755);
        expect(bubblewrapBinary()).toBe(fake);
      } finally {
        fs.rmSync(fake, { force: true });
        if (previous === undefined) delete process.env.TNT_BWRAP;
        else process.env.TNT_BWRAP = previous;
      }
    },
  );

  it("leaves the command alone at full access and says why", () => {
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
    expect(wrapped.reason).toMatch(/danger-full-access/);
    expect(wrapped.notice).toBeUndefined();
  });

  it("tells the user when full access was asked for explicitly", () => {
    const wrapped = wrapWithSandbox(
      "/bin/sh",
      ["-c", "true"],
      policy({
        level: "danger-full-access",
        requested: "danger-full-access",
      }),
      "/",
    );
    expect(wrapped.notice).toBe(`[sandbox] ${wrapped.reason}`);
    expect(wrapped.notice).toMatch(/danger-full-access/);
  });

  it("reports an unknown level instead of pretending to sandbox", () => {
    const wrapped = wrapWithSandbox(
      "/bin/sh",
      ["-c", "true"],
      policy({
        level: "danger-full-access",
        requested: "read-write",
      }),
      "/",
    );
    expect(wrapped.sandboxed).toBe(false);
    expect(wrapped.reason).toMatch(/TNT_SANDBOX="read-write".*not a known/);
    expect(wrapped.notice).toBe(`[sandbox] ${wrapped.reason}`);
  });

  it.runIf(process.platform === "linux")(
    "reports the reason when TNT_BWRAP is not an executable binary",
    () => {
      const previous = process.env.TNT_BWRAP;
      process.env.TNT_BWRAP = path.join(
        os.tmpdir(),
        `tnt-missing-bwrap-${process.pid}`,
      );
      try {
        const wrapped = wrapWithSandbox(
          "/bin/sh",
          ["-c", "true"],
          policy({ level: "read-only", requested: "read-only" }),
        );
        expect(wrapped.sandboxed).toBe(false);
        expect(wrapped.reason).toMatch(
          /TNT_BWRAP=".*" is not an executable bubblewrap binary/,
        );
        expect(wrapped.notice).toBe(`[sandbox] ${wrapped.reason}`);
      } finally {
        if (previous === undefined) delete process.env.TNT_BWRAP;
        else process.env.TNT_BWRAP = previous;
      }
    },
  );

  it.skipIf(process.platform === "linux")(
    "explains that the sandbox is Linux-only on other platforms",
    () => {
      const wrapped = wrapWithSandbox(
        "/bin/sh",
        ["-c", "true"],
        policy({ level: "read-only", requested: "read-only" }),
      );
      expect(wrapped.sandboxed).toBe(false);
      expect(wrapped.reason).toMatch(/Linux/);
      expect(wrapped.notice).toBe(`[sandbox] ${wrapped.reason}`);
    },
  );

  it("reports no notice when the run named no level", () => {
    expect(
      sandboxNotice(policy({ level: "read-only" }), "why"),
    ).toBeUndefined();
    expect(
      sandboxNotice(
        policy({ level: "read-only", requested: "read-only" }),
        "why",
      ),
    ).toBe("[sandbox] why");
  });

  it("puts the notice in front of the output only when there is one", () => {
    expect(withSandboxNotice(undefined, "hello")).toBe("hello");
    expect(withSandboxNotice("[sandbox] x", "hello")).toBe(
      "[sandbox] x\nhello",
    );
  });

  it("puts the notice in front of resolved and rejected results", async () => {
    expect(
      await withSandboxNoticeOn("[sandbox] x", Promise.resolve("hello")),
    ).toBe("[sandbox] x\nhello");
    expect(await withSandboxNoticeOn(undefined, Promise.resolve("hello"))).toBe(
      "hello",
    );
    await expect(
      withSandboxNoticeOn("[sandbox] x", Promise.reject("failed")),
    ).rejects.toBe("[sandbox] x\nfailed");
    await expect(
      withSandboxNoticeOn(undefined, Promise.reject("failed")),
    ).rejects.toBe("failed");
    const error = new Error("it failed");
    await expect(
      withSandboxNoticeOn("[sandbox] x", Promise.reject(error)),
    ).rejects.toBe(error);
    expect(error.message).toBe("[sandbox] x\nit failed");
  });
});

describe("buildSandboxArgs", () => {
  it("mounts the workspace read-only at read-only", () => {
    const sample = policy({ level: "read-only" });
    const args = buildSandboxArgs(sample, sample.workspace);
    const joined = args.join(" ");
    expect(joined).toContain(
      `--ro-bind ${sample.workspace} ${sample.workspace}`,
    );
    expect(joined).not.toContain(
      `--bind ${sample.workspace} ${sample.workspace}`,
    );
    expect(args).toContain("--unshare-all");
    expect(args).toContain("--share-net");
  });

  it("mounts the workspace writable at workspace-write", () => {
    const sample = policy();
    const args = buildSandboxArgs(sample, sample.workspace);
    expect(args.join(" ")).toContain(
      `--bind ${sample.workspace} ${sample.workspace}`,
    );
  });

  it("drops the network namespace when network is off", () => {
    const sample = policy({ network: false });
    const args = buildSandboxArgs(sample, sample.workspace);
    expect(args).toContain("--unshare-all");
    expect(args).not.toContain("--share-net");
  });

  it("binds the read-only root before /proc, /dev, /tmp and the workspace", () => {
    const sample = policy();
    const args = buildSandboxArgs(sample, sample.workspace);
    const rootBind = args.indexOf("--ro-bind");
    expect(args.slice(rootBind, rootBind + 3)).toEqual(["--ro-bind", "/", "/"]);
    const proc = args.indexOf("--proc");
    const dev = args.indexOf("--dev");
    const tmp = args.indexOf("--tmpfs");
    const workspaceBind = args.findIndex(
      (arg, index) => arg === "--bind" && args[index + 1] === sample.workspace,
    );
    expect(rootBind).toBeGreaterThanOrEqual(0);
    expect(rootBind).toBeLessThan(proc);
    expect(rootBind).toBeLessThan(dev);
    expect(proc).toBeLessThan(tmp);
    expect(dev).toBeLessThan(tmp);
    expect(args.slice(tmp, tmp + 2)).toEqual(["--tmpfs", "/tmp"]);
    expect(tmp).toBeLessThan(workspaceBind);
    expect(args).toContain("--die-with-parent");
    expect(args).toContain("--new-session");
  });

  it("changes into the given cwd and ends options before the command", () => {
    const sample = policy();
    const args = [
      ...buildSandboxArgs(sample, "/some/other/dir"),
      "/bin/sh",
      "-c",
      "true",
    ];
    expect(args[args.indexOf("--chdir") + 1]).toBe("/some/other/dir");
    expect(args.slice(args.indexOf("--") + 1)).toEqual([
      "/bin/sh",
      "-c",
      "true",
    ]);
  });
});

describe.skipIf(!bwrap)("wrapWithSandbox with bubblewrap present", () => {
  it("runs the shell command after the separator", () => {
    const sample = policy({ level: "read-only" });
    const wrapped = wrapWithSandbox("/bin/sh", ["-c", "true"], sample);
    expect(wrapped.sandboxed).toBe(true);
    expect(wrapped.command).toBe(bwrap);
    expect(wrapped.notice).toBeUndefined();
    expect(wrapped.args.slice(wrapped.args.indexOf("--") + 1)).toEqual([
      "/bin/sh",
      "-c",
      "true",
    ]);
  });
});
