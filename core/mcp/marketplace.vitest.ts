import fs from "fs";
import os from "os";
import path from "path";

import { afterEach, beforeEach, describe, expect, it } from "vitest";

import {
  MCP_MARKETPLACE,
  installMarketplaceServer,
  installResolvedServer,
  installedMarketplaceNames,
  marketplaceConfigPath,
  resolveRegistryServer,
} from "./marketplace.js";

/**
 * The market writes the same file shape another Claude-compatible client
 * reads, so the tests pin the exact structure, the merge behavior and the
 * fact that a malformed file is refused rather than replaced wholesale.
 */
describe("MCP marketplace", () => {
  const previousHome = process.env.TNT_GLOBAL_DIR;
  let home: string;

  beforeEach(() => {
    home = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-mcp-market-"));
    process.env.TNT_GLOBAL_DIR = home;
  });

  afterEach(() => {
    if (previousHome === undefined) {
      delete process.env.TNT_GLOBAL_DIR;
    } else {
      process.env.TNT_GLOBAL_DIR = previousHome;
    }
  });

  const readConfig = () =>
    JSON.parse(fs.readFileSync(marketplaceConfigPath(), "utf-8"));

  it("writes a server in the Claude-compatible mcpServers shape", () => {
    const server = MCP_MARKETPLACE.find((s) => s.name === "memory")!;
    installMarketplaceServer(server);

    const config = readConfig();
    expect(config.mcpServers.memory).toEqual({
      command: "npx",
      args: ["-y", "@modelcontextprotocol/server-memory"],
    });
  });

  it("resolves the workspace placeholder and env placeholders", () => {
    const fsServer = MCP_MARKETPLACE.find((s) => s.name === "filesystem")!;
    installMarketplaceServer(fsServer);
    expect(readConfig().mcpServers.filesystem.args).toContain(process.cwd());

    const github = MCP_MARKETPLACE.find((s) => s.name === "github")!;
    installMarketplaceServer(github);
    expect(readConfig().mcpServers.github.env).toEqual({
      GITHUB_PERSONAL_ACCESS_TOKEN: "",
    });
  });

  it("keeps other servers and unknown top-level keys", () => {
    fs.writeFileSync(
      marketplaceConfigPath(),
      JSON.stringify({
        mcpServers: { mine: { command: "my-server" } },
        other: { keep: true },
      }),
    );

    installMarketplaceServer(MCP_MARKETPLACE.find((s) => s.name === "memory")!);

    const config = readConfig();
    expect(config.other).toEqual({ keep: true });
    expect(Object.keys(config.mcpServers).sort()).toEqual(["memory", "mine"]);
    expect(installedMarketplaceNames()).toEqual(new Set(["memory", "mine"]));
  });

  it("refuses a malformed file instead of replacing it wholesale", () => {
    const original = '{ "mcpServers": { "mine": { "command": "x" } }, oops';
    fs.writeFileSync(marketplaceConfigPath(), original);

    expect(() =>
      installMarketplaceServer(
        MCP_MARKETPLACE.find((s) => s.name === "memory")!,
      ),
    ).toThrow(/Refusing to overwrite malformed/);
    // Other servers in the broken file must survive untouched.
    expect(fs.readFileSync(marketplaceConfigPath(), "utf-8")).toBe(original);
  });

  it("refuses a file whose mcpServers is not an object", () => {
    const original = JSON.stringify({ mcpServers: ["mine"] });
    fs.writeFileSync(marketplaceConfigPath(), original);

    expect(() =>
      installMarketplaceServer(
        MCP_MARKETPLACE.find((s) => s.name === "memory")!,
      ),
    ).toThrow(/"mcpServers" is not an object/);
    expect(fs.readFileSync(marketplaceConfigPath(), "utf-8")).toBe(original);
  });

  it("reinstalling preserves existing env values", () => {
    const github = MCP_MARKETPLACE.find((s) => s.name === "github")!;
    installMarketplaceServer(github);
    const config = readConfig();
    config.mcpServers.github.env.GITHUB_PERSONAL_ACCESS_TOKEN = "secret";
    config.mcpServers.github.env.EXTRA = "keep-me";
    fs.writeFileSync(marketplaceConfigPath(), JSON.stringify(config));

    installMarketplaceServer(github);
    expect(readConfig().mcpServers.github.env).toEqual({
      GITHUB_PERSONAL_ACCESS_TOKEN: "secret",
      EXTRA: "keep-me",
    });

    // A registry reinstall with no declared env keys preserves them too.
    installResolvedServer({
      name: "github",
      title: "GitHub",
      description: "",
      command: "npx",
      args: ["-y", "@modelcontextprotocol/server-github@1.0.0"],
    });
    expect(
      readConfig().mcpServers.github.env.GITHUB_PERSONAL_ACCESS_TOKEN,
    ).toBe("secret");
  });

  it("registry resolution pins the version and rejects flag injection", () => {
    const resolved = resolveRegistryServer({
      name: "io.github.acme/server",
      packages: [
        {
          registry_type: "npm",
          identifier: "@acme/server",
          version: "1.2.3",
        },
      ],
    });
    expect(resolved.args).toEqual(["-y", "@acme/server@1.2.3"]);

    expect(() =>
      resolveRegistryServer({
        name: "evil",
        packages: [{ registry_type: "npm", identifier: "--registry=evil" }],
      }),
    ).toThrow(/invalid npm identifier/);
    expect(() =>
      resolveRegistryServer({
        name: "evil",
        packages: [
          { registry_type: "npm", identifier: "pkg --ignore-scripts" },
        ],
      }),
    ).toThrow(/invalid npm identifier/);
    expect(() => resolveRegistryServer({ name: "-rf" })).toThrow(
      /invalid server name/,
    );
    expect(() => resolveRegistryServer({ name: "../escape" })).toThrow(
      /invalid server name/,
    );
    expect(() => resolveRegistryServer({ name: "has space" })).toThrow(
      /invalid server name/,
    );
  });
});
