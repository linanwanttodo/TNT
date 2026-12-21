import { describe, expect, it } from "vitest";

import {
  KernelRegistry,
  NATIVE_KERNEL_ID,
  probeCommandOnPath,
  type UserKernelConfig,
} from "./kernels";

function registryWith(options?: {
  userKernels?: UserKernelConfig[];
  disabled?: string[];
  probe?: (command: string) => boolean;
}) {
  const state = {
    userKernels: options?.userKernels ?? [],
    disabled: options?.disabled ?? [],
  };
  const registry = new KernelRegistry({
    getUserKernels: () => state.userKernels,
    getDisabledKernelIds: () => state.disabled,
    saveUserKernels: async (kernels) => {
      state.userKernels = kernels;
    },
    saveDisabledKernelIds: async (ids) => {
      state.disabled = ids;
    },
    probeCommand: options?.probe ?? (() => true),
  });
  return { registry, state };
}

describe("probeCommandOnPath", () => {
  it("finds real commands and rejects missing ones", () => {
    expect(probeCommandOnPath("node")).toBe(true);
    expect(probeCommandOnPath("tnt-definitely-not-a-command-xyz")).toBe(false);
    expect(probeCommandOnPath(process.execPath)).toBe(true);
    expect(probeCommandOnPath("/nonexistent/path/to/agent")).toBe(false);
    expect(probeCommandOnPath("")).toBe(false);
  });
});

describe("KernelRegistry.list", () => {
  it("lists native first, then presets with honest install hints", () => {
    const { registry } = registryWith({
      probe: (command) => command === "npx",
    });
    const kernels = registry.list();
    expect(kernels[0]).toMatchObject({
      id: NATIVE_KERNEL_ID,
      kind: "native",
      enabled: true,
      installed: true,
      builtin: true,
    });

    const claude = kernels.find((k) => k.id === "claude-code");
    expect(claude).toMatchObject({
      command: "npx",
      args: ["-y", "@zed-industries/claude-code-acp"],
      installed: true,
    });
    // npx being present must not be sold as "the agent is installed".
    expect(claude?.installHint).toContain("downloads on first use");
    expect(claude?.installHint).toContain("logged in");

    const codex = kernels.find((k) => k.id === "codex");
    expect(codex?.args).toEqual(["-y", "@zed-industries/codex-acp"]);

    const gemini = kernels.find((k) => k.id === "gemini");
    expect(gemini).toMatchObject({
      command: "gemini",
      args: ["--experimental-acp"],
      installed: false,
    });
    expect(gemini?.installHint).toContain("not found on PATH");
  });

  it("reports missing npx as not installed", () => {
    const { registry } = registryWith({ probe: () => false });
    const claude = registry.list().find((k) => k.id === "claude-code");
    expect(claude?.installed).toBe(false);
    expect(claude?.installHint).toContain("npx was not found");
  });

  it("merges user kernels and applies disabled ids", () => {
    const { registry } = registryWith({
      userKernels: [
        {
          id: "my-agent",
          name: "My Agent",
          command: "my-agent-acp",
          args: ["--stdio"],
          env: { FOO: "bar" },
        },
      ],
      disabled: ["codex", "my-agent"],
      probe: (command) => command !== "my-agent-acp",
    });
    const kernels = registry.list();
    expect(kernels.find((k) => k.id === "codex")?.enabled).toBe(false);
    expect(kernels.find((k) => k.id === "my-agent")).toMatchObject({
      kind: "external",
      builtin: false,
      enabled: false,
      installed: false,
    });
    // Env may hold secrets: the GUI-facing list must not carry it, while
    // the host-only launch view still does.
    expect(kernels.find((k) => k.id === "my-agent")).not.toHaveProperty("env");
    expect(registry.getLaunchInfo("my-agent")?.env).toEqual({ FOO: "bar" });
    expect(registry.get("my-agent")).not.toHaveProperty("env");
  });

  it("surfaces malformed user entries instead of breaking the list", () => {
    const { registry } = registryWith({
      userKernels: [{ id: "bad id!", name: "Bad", command: "x" }],
    });
    const bad = registry.list().find((k) => k.id === "bad id!");
    expect(bad).toMatchObject({ enabled: false, installed: false });
    expect(bad?.installHint).toContain("invalid");
  });
});

describe("KernelRegistry.manage", () => {
  it("adds, disables, enables and removes user kernels", async () => {
    const { registry, state } = registryWith();
    let kernels = await registry.manage({
      action: "add",
      kernel: { id: "mine", name: "Mine", command: "mine-acp" },
    });
    expect(kernels.some((k) => k.id === "mine")).toBe(true);
    expect(state.userKernels).toHaveLength(1);

    kernels = await registry.manage({
      action: "setEnabled",
      kernelId: "mine",
      enabled: false,
    });
    expect(kernels.find((k) => k.id === "mine")?.enabled).toBe(false);
    expect(state.disabled).toEqual(["mine"]);

    kernels = await registry.manage({ action: "remove", kernelId: "mine" });
    expect(kernels.some((k) => k.id === "mine")).toBe(false);
    expect(state.disabled).toEqual([]);
  });

  it("disables and re-enables presets via the disabled list", async () => {
    const { registry, state } = registryWith();
    await registry.manage({
      action: "setEnabled",
      kernelId: "gemini",
      enabled: false,
    });
    expect(state.disabled).toEqual(["gemini"]);
    const kernels = await registry.manage({
      action: "setEnabled",
      kernelId: "gemini",
      enabled: true,
    });
    expect(kernels.find((k) => k.id === "gemini")?.enabled).toBe(true);
    expect(state.disabled).toEqual([]);
  });

  it("rejects invalid operations with clear errors", async () => {
    const { registry } = registryWith({
      userKernels: [{ id: "mine", name: "Mine", command: "mine-acp" }],
    });
    await expect(
      registry.manage({
        action: "add",
        kernel: { id: "mine", name: "Again", command: "x" },
      }),
    ).rejects.toThrow(/already exists/);
    await expect(
      registry.manage({
        action: "add",
        kernel: { id: "claude-code", name: "Fake", command: "x" },
      }),
    ).rejects.toThrow(/reserved/);
    await expect(
      registry.manage({ action: "remove", kernelId: "codex" }),
    ).rejects.toThrow(/cannot be removed/);
    await expect(
      registry.manage({
        action: "setEnabled",
        kernelId: NATIVE_KERNEL_ID,
        enabled: false,
      }),
    ).rejects.toThrow(/cannot be disabled/);
    await expect(
      registry.manage({ action: "remove", kernelId: "nope" }),
    ).rejects.toThrow(/No user kernel/);
  });
});
