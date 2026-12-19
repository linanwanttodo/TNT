import fs from "fs";
import os from "os";
import path from "path";

import { afterEach, describe, expect, it, vi } from "vitest";

import {
  McpManager,
  PluginManager,
  describePluginSource,
  resolveRegistryServer,
  type McpManagerDeps,
  type PluginManagerDeps,
} from "./pluginManager";

function pluginDeps(
  overrides: Partial<PluginManagerDeps> = {},
): PluginManagerDeps & { installed: { id: string; enabled: boolean }[] } {
  const installed = [{ id: "alpha@official", enabled: true }];
  return {
    installed,
    ensureDefaultMarketplace: async () => ({ message: "" }),
    loadCatalogs: () => [
      {
        marketplace: "official",
        plugins: [
          {
            name: "alpha",
            source: { source: "github", repo: "acme/alpha" },
            version: "1.0.0",
            description: "Alpha plugin",
            componentTypes: ["skills", "hooks"],
          },
          {
            name: "beta",
            source: { source: "npm", package: "@acme/beta", version: "2.0.0" },
            description: "Beta plugin",
            dependencies: ["alpha@official"],
          },
        ],
      },
    ],
    searchCatalog: (catalogs, query) =>
      catalogs.flatMap((catalog) =>
        catalog.plugins
          .filter(
            (plugin) =>
              !query ||
              `${plugin.name} ${plugin.description ?? ""}`
                .toLowerCase()
                .includes(query.toLowerCase()),
          )
          .map((plugin) => ({ ...catalog, plugin })),
      ),
    listInstalled: () =>
      installed.map((plugin) => ({
        id: plugin.id,
        name: plugin.id.split("@")[0],
        enabled: plugin.enabled,
      })),
    install: vi.fn(async (marketplace: string, name: string) => {
      installed.push({ id: `${name}@${marketplace}`, enabled: true });
      return {
        id: `${name}@${marketplace}`,
        installed: [{ id: `${name}@${marketplace}` }],
      };
    }),
    uninstall: vi.fn((id: string) => {
      const before = installed.length;
      const index = installed.findIndex((plugin) => plugin.id === id);
      if (index >= 0) installed.splice(index, 1);
      return before - installed.length;
    }),
    setEnabled: vi.fn((id: string, enabled: boolean) => {
      const plugin = installed.find((entry) => entry.id === id);
      if (!plugin) throw new Error(`not installed: ${id}`);
      plugin.enabled = enabled;
    }),
    invalidateCache: vi.fn(),
    ...overrides,
  };
}

describe("PluginManager", () => {
  it("searches the catalogue and marks installed entries", async () => {
    const manager = new PluginManager(pluginDeps());
    const result = await manager.manage({ action: "search", query: "" });
    expect(result.status).toBe("ok");
    expect(result.results).toHaveLength(2);
    expect(result.results?.[0]).toMatchObject({
      id: "alpha@official",
      installed: true,
      source: "github: acme/alpha",
    });
    expect(result.results?.[1]).toMatchObject({
      id: "beta@official",
      installed: false,
      source: "npm: @acme/beta@2.0.0",
    });
  });

  it("previews provenance without installing", async () => {
    const deps = pluginDeps();
    const manager = new PluginManager(deps);
    const result = await manager.manage({
      action: "previewInstall",
      id: "beta@official",
    });
    expect(result.preview).toMatchObject({
      id: "beta@official",
      source: "npm: @acme/beta@2.0.0",
      dependencies: ["alpha@official"],
      alreadyInstalled: false,
    });
    expect(result.preview?.dependencySources?.join("\n")).toContain(
      "alpha@official from marketplace official",
    );
    expect(result.preview?.dependencySources?.join("\n")).toContain(
      "github: acme/alpha",
    );
    expect(deps.install).not.toHaveBeenCalled();
  });

  it("refuses an unconfirmed install (trust gate)", async () => {
    const deps = pluginDeps();
    const manager = new PluginManager(deps);
    const result = await manager.manage({
      action: "install",
      id: "beta@official",
      confirmed: false,
    });
    expect(result.status).toBe("error");
    expect(result.preview?.id).toBe("beta@official");
    expect(deps.install).not.toHaveBeenCalled();
  });

  it("installs after confirmation and returns the refreshed list", async () => {
    const deps = pluginDeps();
    const manager = new PluginManager(deps);
    const result = await manager.manage({
      action: "install",
      id: "beta",
      confirmed: true,
    });
    expect(result.status).toBe("ok");
    expect(deps.install).toHaveBeenCalledWith("official", "beta");
    expect(result.plugins?.map((plugin) => plugin.id)).toContain(
      "beta@official",
    );
    expect(deps.invalidateCache).toHaveBeenCalled();
  });

  it("reports install failures without claiming success", async () => {
    const deps = pluginDeps({
      install: vi.fn(async () => {
        throw new Error("network unreachable");
      }),
    });
    const manager = new PluginManager(deps);
    const result = await manager.manage({
      action: "install",
      id: "beta@official",
      confirmed: true,
    });
    expect(result.status).toBe("error");
    expect(result.error).toContain("network unreachable");
    expect(result.plugins?.map((plugin) => plugin.id)).not.toContain(
      "beta@official",
    );
  });

  it("uninstalls and toggles enablement", async () => {
    const manager = new PluginManager(pluginDeps());
    const disabled = await manager.manage({
      action: "setEnabled",
      id: "alpha@official",
      enabled: false,
    });
    expect(disabled.plugins?.[0].enabled).toBe(false);
    const removed = await manager.manage({
      action: "uninstall",
      id: "alpha@official",
    });
    expect(removed.status).toBe("ok");
    expect(removed.plugins).toHaveLength(0);
    const again = await manager.manage({
      action: "uninstall",
      id: "alpha@official",
    });
    expect(again.status).toBe("error");
  });

  it("errors on an unknown plugin id", async () => {
    const manager = new PluginManager(pluginDeps());
    const result = await manager.manage({
      action: "previewInstall",
      id: "nope@official",
    });
    expect(result.status).toBe("error");
    expect(result.error).toContain("nope@official");
  });
});

describe("describePluginSource", () => {
  it("renders every source shape", () => {
    expect(describePluginSource({ name: "x", source: "./local" })).toBe(
      "./local",
    );
    expect(
      describePluginSource({
        name: "x",
        source: { source: "url", url: "https://example.com/x.git", ref: "v1" },
      }),
    ).toBe("git: https://example.com/x.git@v1");
    expect(
      describePluginSource({
        name: "x",
        source: {
          source: "git-subdir",
          url: "https://example.com/x.git",
          path: "plugins/x",
        },
      }),
    ).toContain("plugins/x");
  });
});

function mcpDeps(
  overrides: Partial<McpManagerDeps> = {},
): McpManagerDeps & { servers: Record<string, unknown>[] } {
  const servers: Record<string, unknown>[] = [
    { name: "filesystem", command: "npx", args: ["-y", "server-fs"] },
    {
      name: "memory",
      command: "npx",
      args: ["-y", "server-memory"],
      disabled: true,
    },
  ];
  return {
    servers,
    loadServers: () =>
      servers.map((server) => ({ ...server })) as Array<
        Record<string, unknown> & { name: string }
      >,
    curated: [
      {
        name: "github",
        title: "GitHub",
        description: "Repos and issues",
        command: "npx",
        args: ["-y", "@modelcontextprotocol/server-github"],
        envKeys: ["GITHUB_PERSONAL_ACCESS_TOKEN"],
      },
    ],
    fetchRegistry: vi.fn(async (url: string) => {
      if (url.includes("search=")) {
        return {
          servers: [
            {
              name: "io.example/weather",
              title: "Weather",
              description: "Forecasts",
              remotes: [
                { type: "streamable-http", url: "https://example.com/mcp" },
              ],
            },
          ],
        };
      }
      return {
        name: "io.example/weather",
        title: "Weather",
        description: "Forecasts",
        remotes: [{ type: "streamable-http", url: "https://example.com/mcp" }],
      };
    }),
    installResolved: vi.fn((server) => {
      servers.push({
        name: server.name,
        ...(server.command
          ? { command: server.command, args: server.args }
          : { url: server.url }),
      });
      return "/home/user/.tnt/mcp.json";
    }),
    removeServer: vi.fn((name: string) => {
      const index = servers.findIndex((server) => server.name === name);
      if (index < 0) return { status: "missing" as const };
      servers.splice(index, 1);
      return { status: "done" as const, path: "/home/user/.tnt/mcp.json" };
    }),
    setServerDisabled: vi.fn((name: string, disabled: boolean) => {
      const server = servers.find((entry) => entry.name === name);
      if (!server) return { status: "missing" as const };
      if (disabled) server.disabled = true;
      else delete server.disabled;
      return { status: "done" as const, path: "/home/user/.tnt/mcp.json" };
    }),
    ...overrides,
  };
}

describe("McpManager", () => {
  it("lists servers with disabled state from the entry mark", async () => {
    const manager = new McpManager(mcpDeps());
    const result = await manager.manage({ action: "list" });
    expect(result.servers).toEqual([
      expect.objectContaining({ name: "filesystem", enabled: true }),
      expect.objectContaining({ name: "memory", enabled: false }),
    ]);
  });

  it("searches curated + registry", async () => {
    const manager = new McpManager(mcpDeps());
    const result = await manager.manage({ action: "search", query: "git" });
    expect(result.results?.map((entry) => entry.name)).toContain("github");
    expect(result.results?.map((entry) => entry.name)).toContain(
      "io.example/weather",
    );
  });

  it("previews and gates install on confirmation", async () => {
    const deps = mcpDeps();
    const manager = new McpManager(deps);
    const preview = await manager.manage({
      action: "previewInstall",
      name: "github",
    });
    expect(preview.preview).toMatchObject({
      name: "github",
      origin: "curated",
      envKeys: ["GITHUB_PERSONAL_ACCESS_TOKEN"],
    });
    const refused = await manager.manage({
      action: "install",
      name: "github",
      confirmed: false,
    });
    expect(refused.status).toBe("error");
    expect(deps.installResolved).not.toHaveBeenCalled();

    const installed = await manager.manage({
      action: "install",
      name: "github",
      confirmed: true,
    });
    expect(installed.status).toBe("ok");
    expect(installed.servers?.map((server) => server.name)).toContain("github");
  });

  it("installs a registry remote server", async () => {
    const manager = new McpManager(mcpDeps());
    const result = await manager.manage({
      action: "install",
      name: "io.example/weather",
      confirmed: true,
    });
    expect(result.status).toBe("ok");
    expect(
      result.servers?.find((server) => server.name === "io.example/weather")
        ?.target,
    ).toBe("https://example.com/mcp");
  });

  it("removes and toggles servers, errors when missing", async () => {
    const manager = new McpManager(mcpDeps());
    const enabled = await manager.manage({
      action: "setEnabled",
      name: "memory",
      enabled: true,
    });
    expect(
      enabled.servers?.find((server) => server.name === "memory")?.enabled,
    ).toBe(true);
    const removed = await manager.manage({
      action: "remove",
      name: "filesystem",
    });
    expect(removed.servers?.map((server) => server.name)).not.toContain(
      "filesystem",
    );
    const missing = await manager.manage({ action: "remove", name: "nope" });
    expect(missing.status).toBe("error");
  });

  it("surfaces read-only declarations", async () => {
    const deps = mcpDeps({
      removeServer: vi.fn(() => ({
        status: "read-only" as const,
        path: "/workspace/.mcp.json",
      })),
    });
    const manager = new McpManager(deps);
    const result = await manager.manage({
      action: "remove",
      name: "filesystem",
    });
    expect(result.status).toBe("error");
    expect(result.error).toContain(".mcp.json");
  });
});

describe("resolveRegistryServer", () => {
  it("prefers the npm stdio package", () => {
    expect(
      resolveRegistryServer({
        name: "npm/weather",
        packages: [{ registry_type: "npm", identifier: "weather-mcp" }],
        remotes: [{ url: "https://example.com/mcp" }],
      }),
    ).toMatchObject({
      name: "weather",
      command: "npx",
      args: ["-y", "weather-mcp"],
    });
  });
});

describe("McpManager default wiring (real files, no mock deps)", () => {
  const previousHome = process.env.TNT_GLOBAL_DIR;
  let home: string;
  let project: string;

  afterEach(() => {
    if (previousHome === undefined) {
      delete process.env.TNT_GLOBAL_DIR;
    } else {
      process.env.TNT_GLOBAL_DIR = previousHome;
    }
    fs.rmSync(home, { recursive: true, force: true });
    fs.rmSync(project, { recursive: true, force: true });
  });

  it("removes and toggles a server through the real mcp.json", async () => {
    home = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-mcp-manager-home-"));
    project = fs.mkdtempSync(
      path.join(os.tmpdir(), "tnt-mcp-manager-project-"),
    );
    process.env.TNT_GLOBAL_DIR = home;
    const file = path.join(home, "mcp.json");
    fs.writeFileSync(
      file,
      JSON.stringify({
        mcpServers: {
          github: {
            command: "npx",
            args: ["-y", "server-github"],
            env: { GITHUB_PERSONAL_ACCESS_TOKEN: "secret" },
          },
        },
      }),
    );

    // McpManager.create wires the CLI's own remove/setDisabled; a missing
    // import there used to make every GUI remove/toggle throw.
    const manager = McpManager.create(project);
    const disabled = await manager.manage({
      action: "setEnabled",
      name: "github",
      enabled: false,
    });
    expect(disabled.status).toBe("ok");
    expect(
      JSON.parse(fs.readFileSync(file, "utf-8")).mcpServers.github.disabled,
    ).toBe(true);

    const enabled = await manager.manage({
      action: "setEnabled",
      name: "github",
      enabled: true,
    });
    expect(enabled.status).toBe("ok");
    expect(
      JSON.parse(fs.readFileSync(file, "utf-8")).mcpServers.github,
    ).not.toHaveProperty("disabled");

    // Reinstall preview discloses the env that will be preserved.
    const preview = await manager.manage({
      action: "previewInstall",
      name: "github",
    });
    expect(preview.preview?.alreadyInstalled).toBe(true);
    expect(preview.preview?.preservedEnvKeys).toEqual([
      "GITHUB_PERSONAL_ACCESS_TOKEN",
    ]);

    const removed = await manager.manage({ action: "remove", name: "github" });
    expect(removed.status).toBe("ok");
    expect(JSON.parse(fs.readFileSync(file, "utf-8")).mcpServers).toEqual({});
  });
});

describe("PluginManager cross-marketplace disclosure", () => {
  it("preview names dependency marketplaces and sources", async () => {
    const deps = pluginDeps({
      loadCatalogs: () =>
        [
          {
            marketplace: "official",
            plugins: [
              {
                name: "beta",
                source: { source: "npm", package: "@acme/beta" },
                dependencies: ["helper@other", "ghost@nowhere"],
              },
            ],
          },
          {
            marketplace: "other",
            plugins: [
              {
                name: "helper",
                source: { source: "github", repo: "acme/helper" },
                dependencies: ["deep@other"],
              },
              {
                name: "deep",
                source: { source: "github", repo: "acme/deep" },
              },
            ],
          },
        ] as any,
    });
    const manager = new PluginManager(deps);
    const result = await manager.manage({
      action: "previewInstall",
      id: "beta@official",
    });
    const lines = result.preview?.dependencySources?.join("\n") ?? "";
    expect(lines).toContain("helper@other from marketplace other");
    expect(lines).toContain("github: acme/helper");
    expect(lines).toContain("[cross-marketplace]");
    // Transitive dependencies are disclosed too.
    expect(lines).toContain("deep@other");
    // Unresolvable dependencies are named, not dropped.
    expect(lines).toContain("ghost@nowhere");
    expect(lines).toContain("source unavailable");
  });
});
