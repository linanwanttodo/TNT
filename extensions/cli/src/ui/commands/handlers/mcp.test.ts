import fs from "fs";
import os from "os";
import path from "path";

import { afterEach, beforeEach, describe, expect, it } from "vitest";

import { handleMcp } from "./mcp.js";

/**
 * `/mcp` is a parent now: the market child opens the catalog, everything else
 * (including no argument at all) keeps opening the configured-server list.
 */
describe("handleMcp", () => {
  let home: string;
  let previousHome: string | undefined;

  beforeEach(() => {
    previousHome = process.env.TNT_GLOBAL_DIR;
    home = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-mcp-handler-"));
    process.env.TNT_GLOBAL_DIR = home;
  });

  afterEach(() => {
    if (previousHome === undefined) {
      delete process.env.TNT_GLOBAL_DIR;
    } else {
      process.env.TNT_GLOBAL_DIR = previousHome;
    }
    fs.rmSync(home, { recursive: true, force: true });
  });

  function writeServers(servers: Record<string, unknown>): void {
    fs.writeFileSync(
      path.join(home, "mcp.json"),
      JSON.stringify({ mcpServers: servers }),
    );
  }

  it("opens the configured-server list by default", async () => {
    await expect(handleMcp([])).resolves.toEqual({ openMcpSelector: true });
    await expect(handleMcp(["list"])).resolves.toEqual({
      openMcpSelector: true,
    });
  });

  it("opens the marketplace for the market child", async () => {
    await expect(handleMcp(["market"])).resolves.toEqual({
      openMcpMarketplace: true,
    });
    await expect(handleMcp(["MARKET"])).resolves.toEqual({
      openMcpMarketplace: true,
    });
  });

  it("lists disabled servers with their state", async () => {
    writeServers({
      on: { command: "on-server" },
      off: { command: "off-server", disabled: true },
    });
    const result = await handleMcp(["list"]);
    expect(result.output).toContain("on: on-server");
    expect(result.output).toContain("off: off-server [disabled]");
  });

  it("removes, disables and enables servers in mcp.json", async () => {
    writeServers({
      alpha: { command: "alpha-server" },
      beta: { url: "https://example.com/mcp" },
    });

    const disabled = await handleMcp(["disable", "alpha"]);
    expect(disabled.output).toContain("Disabled MCP server alpha");
    expect(
      JSON.parse(fs.readFileSync(path.join(home, "mcp.json"), "utf-8"))
        .mcpServers.alpha.disabled,
    ).toBe(true);

    const enabled = await handleMcp(["enable", "alpha"]);
    expect(enabled.output).toContain("Enabled MCP server alpha");

    const removed = await handleMcp(["remove", "beta"]);
    expect(removed.output).toContain("Removed MCP server beta");
    const servers = JSON.parse(
      fs.readFileSync(path.join(home, "mcp.json"), "utf-8"),
    ).mcpServers;
    expect(Object.keys(servers)).toEqual(["alpha"]);

    const missing = await handleMcp(["remove", "ghost"]);
    expect(missing.output).toContain("No MCP server named ghost");
  });

  it("discloses the install source and writes nothing without --yes", async () => {
    const fetchJson = async () => ({
      name: "io.github.example/weather",
      title: "Weather",
      description: "Forecasts",
      packages: [{ registry_type: "npm", identifier: "@example/weather-mcp" }],
    });

    const gated = await handleMcp(["install", "weather"], { fetchJson });
    expect(gated.output).toContain("registry.modelcontextprotocol.io");
    expect(gated.output).toContain("npx -y @example/weather-mcp");
    expect(gated.output).toContain("--yes");
    expect(fs.existsSync(path.join(home, "mcp.json"))).toBe(false);

    const installed = await handleMcp(["install", "weather", "--yes"], {
      fetchJson,
    });
    expect(installed.output).toContain("Added Weather");
    const servers = JSON.parse(
      fs.readFileSync(path.join(home, "mcp.json"), "utf-8"),
    ).mcpServers;
    expect(servers["io.github.example/weather"]).toEqual({
      command: "npx",
      args: ["-y", "@example/weather-mcp"],
    });
  });
});
