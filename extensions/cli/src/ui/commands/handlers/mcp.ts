import { t } from "../../../i18n/index.js";
import { assertPublicHttpUrl } from "../../../utils/urlGuard.js";
import type { SlashCommandResult } from "../types.js";

/**
 * `/mcp` is a parent: entering it lists the configured servers, and `market`
 * opens the catalog. Anything that is not a known child keeps the historical
 * behavior (open the list), so `/mcp` alone stays useful.
 */
export interface McpCommandDeps {
  /** Registry fetch, injectable so tests never touch the network. */
  fetchJson?: (url: string) => Promise<unknown>;
  cwd?: string;
}

export async function handleMcp(
  args: string[] = [],
  deps: McpCommandDeps = {},
): Promise<SlashCommandResult> {
  const sub = (args[0] ?? "").trim().toLowerCase();
  if (sub === "market") {
    return { openMcpMarketplace: true };
  }
  if (sub === "search") {
    return await handleMcpSearch(args.slice(1).join(" "), deps);
  }
  if (sub === "install") {
    const confirmed = args.includes("--yes") || args.includes("-y");
    const name = args.slice(1).find((arg) => arg !== "--yes" && arg !== "-y");
    return await handleMcpInstall(name, confirmed, deps);
  }
  if (sub === "remove" || sub === "enable" || sub === "disable") {
    return await handleMcpEdit(sub, args[1], deps);
  }
  // `/mcp` alone lists the configured servers from mcp.json, like Claude Code:
  // the reader sees what is set up before deciding to search or install.
  // Disabled servers are listed with their state, or `/mcp enable` would be
  // undiscoverable exactly when it is needed.
  const { loadMcpJsonServers } = await import("../../../config/mcpConfig.js");
  const servers = loadMcpJsonServers(deps.cwd ?? process.cwd(), {
    includeDisabled: true,
  });
  if (servers.length > 0) {
    const lines = servers.map(
      (server) =>
        `  ${server.name}: ${serverTarget(server)}${server.disabled === true ? ` [${t("mcp.stateDisabled")}]` : ""}`,
    );
    return {
      output: [
        t("cmd.mcpListHeader"),
        "",
        lines.join("\n"),
        "",
        t("cmd.mcpListHint"),
      ].join("\n"),
    };
  }
  return { openMcpSelector: true };
}

/** What a server entry launches: its command, its URL, or neither. */
function serverTarget(server: Record<string, unknown>): string {
  if (typeof server.command === "string") return server.command;
  if (typeof server.url === "string") return server.url;
  return t("cmd.mcpListUnknown");
}

/**
 * The public MCP registry the reference client queries; the DXT payload is
 * fetched per entry on install. Both endpoints are plain https GETs.
 */
const MCP_REGISTRY_URL = "https://registry.modelcontextprotocol.io/v0/servers";
const MCP_SERVER_URL = "https://registry.modelcontextprotocol.io/v0/servers/";

interface RegistryServer {
  name?: string;
  title?: string;
  description?: string;
  version?: string;
  packages?: Array<{
    registry_type?: string;
    identifier?: string;
    version?: string;
    transport?: string;
  }>;
  remotes?: Array<{ type?: string; url?: string }>;
}

interface ResolvedServer {
  name: string;
  title: string;
  description: string;
  /** stdio launch or a remote URL, resolved from the registry entry. */
  command?: string;
  args?: string[];
  url?: string;
  transport?: "sse" | "streamable-http";
}

function registryHeaders(): Record<string, string> {
  return { Accept: "application/json" };
}

async function fetchRegistryJson(url: string): Promise<unknown> {
  // The host is the public registry constant; the guard still pins the
  // protocol and the resolved addresses before anything goes out.
  const target = await assertPublicHttpUrl(url);
  const response = await fetch(target, {
    headers: registryHeaders(),
    signal: AbortSignal.timeout(15000),
  });
  if (!response.ok) {
    throw new Error(`HTTP ${response.status} from ${url}`);
  }
  return response.json();
}

/**
 * Resolves one registry entry into an installable shape: the first stdio
 * package wins, else the first remote; npm packages launch through npx.
 */
function resolveServer(entry: RegistryServer): ResolvedServer {
  const name = (entry.name ?? "").replace(/^npm\//, "") || "unknown";
  const pkg = (entry.packages ?? []).find(
    (candidate) => candidate.registry_type === "npm" && candidate.identifier,
  );
  const remote = (entry.remotes ?? []).find((candidate) => candidate.url);
  const identifier = pkg?.identifier;
  return {
    name,
    title: entry.title ?? name,
    description: entry.description ?? "",
    command: pkg ? "npx" : undefined,
    args: identifier ? ["-y", identifier] : undefined,
    url: remote?.url,
    transport: remote?.type === "sse" ? "sse" : "streamable-http",
  };
}

/**
 * `/mcp remove|enable|disable <name>`: edits the mcp.json that declares the
 * server. A server only declared in the read-only `.mcp.json` layer is
 * reported as such instead of pretending the edit landed.
 */
async function handleMcpEdit(
  action: "remove" | "enable" | "disable",
  rawName: string | undefined,
  deps: McpCommandDeps,
): Promise<SlashCommandResult> {
  const name = (rawName ?? "").trim();
  if (name === "") {
    return { output: t(`mcp.${action}Usage`) };
  }
  const { removeMcpServer, setMcpServerDisabled } =
    await import("../../../config/mcpConfig.js");
  const cwd = deps.cwd ?? process.cwd();
  const result =
    action === "remove"
      ? removeMcpServer(name, cwd)
      : setMcpServerDisabled(name, action === "disable", cwd);
  if (result.status === "missing") {
    return { output: t("mcp.removeMissing", { name }) };
  }
  if (result.status === "read-only") {
    return { output: t("mcp.removeReadOnly", { name, path: result.path }) };
  }
  const key =
    action === "remove"
      ? "mcp.removeDone"
      : action === "enable"
        ? "mcp.enableDone"
        : "mcp.disableDone";
  return { output: t(key, { name, path: result.path }) };
}

/** `/mcp search <keyword>`: search the public MCP registry. */
async function handleMcpSearch(
  keyword: string | undefined,
  deps: McpCommandDeps = {},
): Promise<SlashCommandResult> {
  const query = (keyword ?? "").trim();
  if (query === "") {
    return { output: t("mcp.search.usage") };
  }
  try {
    const url = new URL(MCP_REGISTRY_URL);
    url.searchParams.set("search", query);
    url.searchParams.set("limit", "20");
    const payload = await (deps.fetchJson ?? fetchRegistryJson)(url.toString());
    const servers = Array.isArray(payload)
      ? (payload as RegistryServer[])
      : Array.isArray((payload as { servers?: unknown }).servers)
        ? (payload as { servers: RegistryServer[] }).servers
        : [];
    if (servers.length === 0) {
      return { output: t("mcp.search.noMatches", { query }) };
    }
    const lines = servers.map((entry) => {
      const resolved = resolveServer(entry);
      return `  ${resolved.name} - ${resolved.description}`;
    });
    return {
      output: [
        t("mcp.search.header", { count: servers.length }),
        ...lines,
      ].join("\n"),
    };
  } catch (error) {
    return {
      output: t("mcp.search.failed", {
        message: error instanceof Error ? error.message : String(error),
      }),
    };
  }
}

/**
 * `/mcp install <name> [--yes]`: fetch the entry, disclose where it comes
 * from and what it will run, and write it to mcp.json only on explicit
 * confirmation. Without `--yes` nothing is written.
 */
async function handleMcpInstall(
  rawName: string | undefined,
  confirmed: boolean,
  deps: McpCommandDeps = {},
): Promise<SlashCommandResult> {
  const name = (rawName ?? "").trim();
  if (name === "") {
    return { output: t("mcp.install.usage") };
  }
  try {
    const payload = await (deps.fetchJson ?? fetchRegistryJson)(
      `${MCP_SERVER_URL}${encodeURIComponent(name)}`,
    );
    const entry = (
      Array.isArray(payload)
        ? (payload as RegistryServer[])[0]
        : (payload as RegistryServer)
    ) as RegistryServer | undefined;
    if (!entry) {
      return { output: t("mcp.search.noMatches", { query: name }) };
    }
    const resolved = resolveServer(entry);
    const target = resolved.command
      ? `Runs: ${resolved.command} ${(resolved.args ?? []).join(" ")}`.trim()
      : `Remote: ${resolved.url ?? ""} (${resolved.transport ?? "streamable-http"})`;
    const disclosure = t("mcp.installSource", {
      name: resolved.name,
      registry: MCP_REGISTRY_URL,
      target,
    });
    if (!confirmed) {
      return {
        output: `${disclosure}\n${t("mcp.installConfirmHint", { name })}`,
      };
    }
    const { installResolvedServer } =
      await import("../../../mcp/marketplace.js");
    const path = installResolvedServer({
      name: resolved.name,
      title: resolved.title,
      description: resolved.description,
      command: resolved.command,
      args: resolved.args,
      url: resolved.url,
      transport: resolved.transport,
    });
    return {
      output: `${disclosure}\n${t("mcp.install.done", { name: resolved.title, path })}`,
    };
  } catch (error) {
    return {
      output: t("mcp.install.failed", {
        name,
        message: error instanceof Error ? error.message : String(error),
      }),
    };
  }
}

export const MCP_SUBCOMMANDS = [
  { name: "list", description: t("mcp.sub.list") },
  { name: "market", description: t("mcp.sub.market") },
  { name: "search", description: t("mcp.sub.search") },
  { name: "install", description: t("mcp.sub.install") },
  { name: "remove", description: t("mcp.sub.remove") },
  { name: "enable", description: t("mcp.sub.enable") },
  { name: "disable", description: t("mcp.sub.disable") },
];
