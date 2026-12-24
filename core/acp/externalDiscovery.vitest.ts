import path from "path";
import { fileURLToPath } from "url";

import { describe, expect, it } from "vitest";

import type { KernelConfig } from "../meeting/node/kernels.js";
import {
  dedupeDiscoveredBackends,
  discoverExternalAcpBackends,
  kernelIdFromName,
  mergeDiscoveredKernels,
  stripJsonComments,
  type DiscoveredExternalBackend,
} from "./externalDiscovery.js";

const FIXTURES = path.join(
  path.dirname(fileURLToPath(import.meta.url)),
  "fixtures",
);
const HOME = path.join(FIXTURES, "home");
const BROKEN_HOME = path.join(FIXTURES, "broken-home");

describe("stripJsonComments", () => {
  it("removes comments and trailing commas but keeps string contents", () => {
    const parsed = JSON.parse(
      stripJsonComments(
        `{
          // line comment
          "url": "https://127.0.0.1/keep//this",
          /* block comment */
          "list": [1, 2,],
        }`,
      ),
    );
    expect(parsed).toEqual({
      url: "https://127.0.0.1/keep//this",
      list: [1, 2],
    });
  });
});

describe("discoverExternalAcpBackends", () => {
  it("reads Zed, JetBrains Air, legacy JetBrains and Android Studio configs", () => {
    const result = discoverExternalAcpBackends({ homeDir: HOME });
    expect(result.warnings).toEqual([]);
    expect(result.files).toHaveLength(4);

    const names = result.backends.map((b) => `${b.source}:${b.name}`);
    expect(names).toEqual([
      "zed:Zed Agent",
      "zed:Shared Agent",
      "jetbrains-air:Air Agent",
      "jetbrains-legacy:Legacy Agent",
      "android-studio:Android Agent",
    ]);

    const zed = result.backends[0];
    expect(zed).toMatchObject({
      name: "Zed Agent",
      command: "zed-agent",
      args: ["acp"],
      env: { ZED_TOKEN: "scoped" },
      sourceLabel: "Zed",
    });
    expect(zed.sourcePath).toContain(
      path.join(".config", "zed", "settings.json"),
    );

    const legacy = result.backends.find((b) => b.name === "Legacy Agent");
    expect(legacy).toMatchObject({
      command: "legacy-agent",
      args: ["--acp"],
      sourceLabel: "JetBrains (legacy)",
    });
  });

  it("deduplicates by name plus command, keeping the first source", () => {
    const result = discoverExternalAcpBackends({ homeDir: HOME });
    const shared = result.backends.filter((b) => b.name === "Shared Agent");
    expect(shared).toHaveLength(1);
    expect(shared[0].source).toBe("zed");

    const air = result.backends.filter((b) => b.name === "Air Agent");
    expect(air).toHaveLength(1);
    expect(air[0].source).toBe("jetbrains-air");
  });

  it("treats a missing home as empty without warnings", () => {
    const result = discoverExternalAcpBackends({
      homeDir: path.join(FIXTURES, "does-not-exist"),
    });
    expect(result).toEqual({ backends: [], warnings: [], files: [] });
  });

  it("skips broken JSON and invalid entries while keeping valid ones", () => {
    const result = discoverExternalAcpBackends({ homeDir: BROKEN_HOME });
    expect(result.files).toHaveLength(1);
    expect(result.backends.map((b) => b.name)).toEqual(["Good Air"]);
    expect(result.warnings.some((w) => w.includes("invalid JSON"))).toBe(true);
    expect(
      result.warnings.some((w) => w.includes("args must be an array")),
    ).toBe(true);
  });

  it("supports restricting the scan to selected sources", () => {
    const result = discoverExternalAcpBackends({
      homeDir: HOME,
      sources: ["jetbrains-legacy"],
    });
    expect(result.backends.map((b) => b.name)).toEqual([
      "Legacy Agent",
      "Shared Agent",
    ]);
    expect(result.files).toHaveLength(1);
  });
});

describe("dedupeDiscoveredBackends", () => {
  it("keeps same name with a different command as distinct backends", () => {
    const backend = (command: string): DiscoveredExternalBackend => ({
      name: "Agent",
      command,
      source: "zed",
      sourceLabel: "Zed",
      sourcePath: "/tmp/settings.json",
    });
    expect(
      dedupeDiscoveredBackends([backend("a"), backend("a"), backend("b")]),
    ).toHaveLength(2);
  });
});

describe("mergeDiscoveredKernels", () => {
  const discovered: DiscoveredExternalBackend[] = [
    {
      name: "OpenCode",
      command: "/usr/bin/opencode",
      args: ["acp"],
      source: "jetbrains-air",
      sourceLabel: "JetBrains Air",
      sourcePath: "/home/u/.config/JetBrains/Air/acp.json",
    },
    {
      name: "Claude Code ACP",
      command: "npx",
      args: ["-y", "@agentclientprotocol/claude-agent-acp"],
      source: "zed",
      sourceLabel: "Zed",
      sourcePath: "/home/u/.config/zed/settings.json",
    },
  ];

  it("appends discovered kernels tagged with their source", () => {
    const { kernels } = mergeDiscoveredKernels({
      configured: [],
      discovered,
      reservedIds: ["claude-code"],
    });
    expect(kernels.map((k) => k.id)).toEqual(["opencode", "claude-code-acp"]);
    expect(kernels[0]).toMatchObject({
      name: "OpenCode",
      command: "/usr/bin/opencode",
      args: ["acp"],
      source: "JetBrains Air",
    });
  });

  it("skips discovered kernels already configured with the same name and command", () => {
    const configured: KernelConfig = {
      id: "mine",
      name: "OpenCode",
      command: "/usr/bin/opencode",
    };
    const { kernels } = mergeDiscoveredKernels({
      configured: [configured],
      discovered,
    });
    expect(kernels.map((k) => k.id)).toEqual(["mine", "claude-code-acp"]);
  });

  it("suffixes ids that collide with configured or reserved ids", () => {
    const configured: KernelConfig = {
      id: "opencode",
      name: "OpenCode Two",
      command: "/other/opencode",
    };
    const { kernels } = mergeDiscoveredKernels({
      configured: [configured],
      discovered,
    });
    expect(kernels.map((k) => k.id)).toEqual([
      "opencode",
      "opencode-2",
      "claude-code-acp",
    ]);
  });

  it("builds stable slugs for display names", () => {
    expect(kernelIdFromName("OMP (Oh My Pi)")).toBe("omp-oh-my-pi");
    expect(kernelIdFromName("  ")).toBe("external");
  });
});
