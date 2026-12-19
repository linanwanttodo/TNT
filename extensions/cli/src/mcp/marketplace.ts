import fs from "fs";
import path from "path";

import { writeFileAtomically } from "core/util/atomicWrite.js";

import { env } from "../config/env.js";

/**
 * A curated set of MCP servers offered by `/mcp market`. Entries are written
 * to mcp.json in the same shape another Claude-compatible client uses -
 * `mcpServers.<name>` with `command`/`args`/`env` - so either client can read
 * a file the other wrote.
 */
export interface MarketplaceServer {
  /** Key under `mcpServers`. */
  name: string;
  title: string;
  description: string;
  command: string;
  args: string[];
  /** Environment variables the server needs; written as empty placeholders. */
  envKeys?: string[];
  homepage?: string;
}

/**
 * A server resolved from an online registry: either a stdio launch (command +
 * args) or a remote endpoint (url + transport). Exactly one of the two shapes
 * is present.
 */
export interface ResolvedMarketplaceServer {
  name: string;
  title: string;
  description: string;
  command?: string;
  args?: string[];
  url?: string;
  transport?: "sse" | "streamable-http";
  envKeys?: string[];
}

export const MCP_MARKETPLACE: MarketplaceServer[] = [
  {
    name: "filesystem",
    title: "Filesystem",
    description: "Read and write files inside the directories you allow",
    command: "npx",
    args: ["-y", "@modelcontextprotocol/server-filesystem", "<cwd>"],
  },
  {
    name: "github",
    title: "GitHub",
    description: "Repositories, issues and pull requests",
    command: "npx",
    args: ["-y", "@modelcontextprotocol/server-github"],
    envKeys: ["GITHUB_PERSONAL_ACCESS_TOKEN"],
  },
  {
    name: "memory",
    title: "Memory",
    description: "A persistent knowledge graph for the assistant",
    command: "npx",
    args: ["-y", "@modelcontextprotocol/server-memory"],
  },
  {
    name: "sequential-thinking",
    title: "Sequential thinking",
    description: "Structured step-by-step reasoning helper",
    command: "npx",
    args: ["-y", "@modelcontextprotocol/server-sequential-thinking"],
  },
  {
    name: "fetch",
    title: "Fetch",
    description: "Fetch a URL and convert it for the model",
    command: "uvx",
    args: ["mcp-server-fetch"],
  },
  {
    name: "time",
    title: "Time",
    description: "Current time and timezone conversion",
    command: "uvx",
    args: ["mcp-server-time"],
  },
  {
    name: "puppeteer",
    title: "Puppeteer",
    description: "Drive a headless browser",
    command: "npx",
    args: ["-y", "@modelcontextprotocol/server-puppeteer"],
  },
];

export function marketplaceConfigPath(home: string = env.continueHome): string {
  return path.join(home, "mcp.json");
}

/** Names already present in the user's mcp.json. */
export function installedMarketplaceNames(
  home: string = env.continueHome,
): Set<string> {
  try {
    const file = marketplaceConfigPath(home);
    if (!fs.existsSync(file)) return new Set();
    const parsed = JSON.parse(fs.readFileSync(file, "utf-8"));
    const servers = parsed?.mcpServers;
    return new Set(
      servers && typeof servers === "object" ? Object.keys(servers) : [],
    );
  } catch {
    return new Set();
  }
}

/**
 * Adds (or replaces) one server in the user's mcp.json. Other servers and
 * unknown top-level keys are preserved; the write is atomic. A remote shape
 * replaces the stdio command with `{url, type}` for registry-resolved servers.
 */
export function installMarketplaceServer(
  server: MarketplaceServer,
  home: string = env.continueHome,
  remote?: { url: string; type: "sse" | "streamable-http" },
): string {
  const file = marketplaceConfigPath(home);
  let document: Record<string, unknown> = {};
  if (fs.existsSync(file)) {
    // A malformed existing file is never replaced wholesale: it may hold
    // other servers (and their env secrets) that a parse failure would
    // silently destroy. Refuse and let the user fix the file.
    let parsed: unknown;
    try {
      parsed = JSON.parse(fs.readFileSync(file, "utf-8"));
    } catch (error) {
      throw new Error(
        `Refusing to overwrite malformed ${file}: ${
          error instanceof Error ? error.message : String(error)
        }. Fix the JSON and retry; the file was left untouched.`,
      );
    }
    if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) {
      throw new Error(
        `Refusing to overwrite ${file}: expected a JSON object. The file was left untouched.`,
      );
    }
    document = parsed as Record<string, unknown>;
    if (
      document.mcpServers !== undefined &&
      (typeof document.mcpServers !== "object" ||
        document.mcpServers === null ||
        Array.isArray(document.mcpServers))
    ) {
      throw new Error(
        `Refusing to overwrite ${file}: "mcpServers" is not an object. The file was left untouched.`,
      );
    }
  }

  const servers =
    document.mcpServers &&
    typeof document.mcpServers === "object" &&
    !Array.isArray(document.mcpServers)
      ? (document.mcpServers as Record<string, unknown>)
      : {};

  // Reinstalling must not silently wipe the env the user already filled
  // in (API tokens live there): keep every existing value, and only add
  // empty placeholders for declared keys that are not set yet. The trust
  // preview shows the launch target, so a changed command is visible
  // before the preserved env would be handed to it.
  const existing = servers[server.name];
  const existingEnv =
    existing &&
    typeof existing === "object" &&
    !Array.isArray(existing) &&
    (existing as Record<string, unknown>).env &&
    typeof (existing as Record<string, unknown>).env === "object" &&
    !Array.isArray((existing as Record<string, unknown>).env)
      ? {
          ...((existing as Record<string, unknown>).env as Record<
            string,
            unknown
          >),
        }
      : {};
  for (const key of server.envKeys ?? []) {
    if (!(key in existingEnv)) {
      existingEnv[key] = "";
    }
  }
  const envField =
    Object.keys(existingEnv).length > 0 ? { env: existingEnv } : {};

  servers[server.name] = remote
    ? {
        url: remote.url,
        type: remote.type,
        ...envField,
      }
    : {
        command: server.command,
        args: server.args.map((arg) => (arg === "<cwd>" ? process.cwd() : arg)),
        ...envField,
      };

  document.mcpServers = servers;
  fs.mkdirSync(path.dirname(file), { recursive: true });
  writeFileAtomically(file, `${JSON.stringify(document, null, 2)}\n`);
  return file;
}

/**
 * Writes a registry-resolved server into mcp.json: a stdio shape for command
 * servers, `{url, type}` for remotes - both in the compatible mcpServers form.
 */
export function installResolvedServer(
  server: ResolvedMarketplaceServer,
  home: string = env.continueHome,
): string {
  // Validate before touching the file: a rejected install must not leave a
  // half-written entry behind (the write itself is atomic).
  if (!server.name.trim()) {
    throw new Error("Server has no name to install under");
  }
  if (!server.command && !server.url) {
    throw new Error(`Server ${server.name} has no installable transport`);
  }
  if (server.url) {
    const parsed = new URL(server.url);
    if (parsed.protocol !== "https:" && parsed.protocol !== "http:") {
      throw new Error(`Server ${server.name} has a non-http remote URL`);
    }
  }
  return installMarketplaceServer(
    {
      name: server.name,
      title: server.title,
      description: server.description,
      command: server.command ?? "",
      args: server.args ?? [],
      envKeys: server.envKeys,
    },
    home,
    server.url
      ? { url: server.url, type: server.transport ?? "streamable-http" }
      : undefined,
  );
}

/** One entry from the public MCP registry, as both surfaces consume it. */
export interface RegistryServerEntry {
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

const REGISTRY_NAME_PATTERN = /^[A-Za-z0-9][A-Za-z0-9._\/-]*$/;
const NPM_IDENTIFIER_PATTERN =
  /^(?:@[A-Za-z0-9][A-Za-z0-9._-]*\/)?[A-Za-z0-9][A-Za-z0-9._-]*$/;
const VERSION_PATTERN = /^[A-Za-z0-9][A-Za-z0-9._+-]*$/;

/**
 * A registry name becomes an mcp.json key and a lookup argument. Anything
 * with whitespace, control characters, a leading dash (flag-shaped) or a
 * `..` segment is not a name this client will store or act on.
 */
export function isValidRegistryServerName(name: string): boolean {
  return (
    REGISTRY_NAME_PATTERN.test(name) &&
    !name.includes("..") &&
    !name.endsWith("/") &&
    !name.includes("//")
  );
}

/**
 * Resolve one registry entry into an installable shape, validating the
 * fields that end up in a launch command:
 *
 * - the server name must be a plain registry name (see above);
 * - an npm identifier must be a plain package name — a leading `-` would
 *   be parsed by npx as a flag, and whitespace/control characters have no
 *   business in argv;
 * - when the registry pins a package version, the npx argument pins it
 *   too (`pkg@1.2.3`), so a later publish cannot change what a confirmed
 *   install runs.
 *
 * Throws on an invalid name/identifier; callers listing search results
 * should skip entries that throw rather than fail the whole list.
 */
export function resolveRegistryServer(
  entry: RegistryServerEntry,
): ResolvedMarketplaceServer {
  const name = (entry.name ?? "").replace(/^npm\//, "");
  if (!isValidRegistryServerName(name)) {
    throw new Error(
      `Registry entry has an invalid server name: ${JSON.stringify(entry.name ?? "")}`,
    );
  }
  const pkg = (entry.packages ?? []).find(
    (candidate) => candidate.registry_type === "npm" && candidate.identifier,
  );
  const remote = (entry.remotes ?? []).find((candidate) => candidate.url);
  let args: string[] | undefined;
  if (pkg?.identifier) {
    // An identifier may already carry a version suffix (pkg@1.2.3,
    // @scope/pkg@1.2.3); split it off so the pin below is the only one.
    const at = pkg.identifier.lastIndexOf("@");
    const bare = at > 0 ? pkg.identifier.slice(0, at) : pkg.identifier;
    const identifierVersion = at > 0 ? pkg.identifier.slice(at + 1) : undefined;
    if (
      !NPM_IDENTIFIER_PATTERN.test(bare) ||
      (identifierVersion !== undefined &&
        !VERSION_PATTERN.test(identifierVersion))
    ) {
      throw new Error(
        `Registry entry ${name} has an invalid npm identifier: ${JSON.stringify(pkg.identifier)}`,
      );
    }
    const version = pkg.version ?? identifierVersion ?? entry.version;
    const pinned =
      version && VERSION_PATTERN.test(version) ? `${bare}@${version}` : bare;
    args = ["-y", pinned];
  }
  return {
    name,
    title: entry.title ?? name,
    description: entry.description ?? "",
    command: pkg ? "npx" : undefined,
    args,
    url: pkg ? undefined : remote?.url,
    transport: remote?.type === "sse" ? "sse" : "streamable-http",
  };
}
