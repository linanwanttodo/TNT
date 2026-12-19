import type {
  InstalledPluginView,
  McpCatalogEntryView,
  McpInstallPreview,
  McpManageRequest,
  McpManageResult,
  McpServerView,
  PluginCatalogEntryView,
  PluginInstallPreview,
  PluginManageRequest,
  PluginManageResult,
} from "core/protocol/coreWebview";

import {
  getUserSettingsPath,
  readSettingsStringArray,
  writeSettingsValue,
} from "../../../cli/src/config/settingsFiles";
import {
  loadMcpJsonServers,
  removeMcpServer,
  setMcpServerDisabled,
  type McpServerEditResult,
} from "../../../cli/src/config/mcpConfig";
import { env } from "../../../cli/src/config/env";
import {
  MCP_MARKETPLACE,
  installResolvedServer,
  resolveRegistryServer,
  type MarketplaceServer,
  type RegistryServerEntry,
  type ResolvedMarketplaceServer,
} from "../../../cli/src/mcp/marketplace";

export { resolveRegistryServer };
import {
  ensureDefaultMarketplace,
  loadMarketplaceCatalogs,
  searchCatalogPlugins,
  type CatalogEntry,
} from "../../../cli/src/plugins/discover";
import { invalidatePluginCache } from "../../../cli/src/plugins/loader";
import { createDefaultDeps } from "../../../cli/src/plugins/marketplaceManager";
import type { MarketplacePluginEntry } from "../../../cli/src/plugins/marketplaceTypes";
import {
  listInstalledPlugins as listPluginSnapshot,
  setPluginEnabled,
} from "../../../cli/src/plugins/pluginEnablementActions";
import {
  installPluginWithDependencies,
  uninstallPlugin,
} from "../../../cli/src/plugins/pluginInstall";
import { assertPublicHttpUrl } from "../../../cli/src/utils/urlGuard";

/**
 * Host-side plugin + MCP management for the VS Code pane.
 *
 * Everything here operates on the same files the CLI uses — the marketplace
 * registry / installed-plugin tree, the user settings `enabledPlugins`
 * list, and the shared `mcp.json` — by importing the CLI's own execution
 * functions, so installing from the pane and installing from the terminal
 * cannot drift apart. MCP remove/enable/disable use the CLI's own
 * `removeMcpServer`/`setMcpServerDisabled` (a `disabled: true` mark on the
 * mcp.json entry, honoured by the shared loader).
 *
 * Installs are trust-gated in two steps: `previewInstall` resolves the
 * provenance (source, version, declared components, dependencies) without
 * fetching code, and `install` refuses unless the caller confirms — the
 * GUI confirms in a dialog, the slash command requires a trailing
 * `confirm` argument.
 */

export interface PluginManagerDeps {
  ensureDefaultMarketplace: () => Promise<{ message: string }>;
  loadCatalogs: () => CatalogEntry[];
  searchCatalog: typeof searchCatalogPlugins;
  listInstalled: () => InstalledPluginView[];
  install: (
    marketplace: string,
    name: string,
  ) => Promise<{ id: string; installed: { id: string }[] }>;
  uninstall: (id: string) => number;
  setEnabled: (id: string, enabled: boolean) => void;
  invalidateCache: () => void;
}

export function snapshotToViews(
  plugins: ReturnType<typeof listPluginSnapshot>["plugins"],
): InstalledPluginView[] {
  return plugins.map((plugin) => ({
    id: plugin.id,
    name: plugin.name,
    version: plugin.version,
    description: plugin.description,
    enabled: plugin.enabled,
    contributions: {
      skills: plugin.skills,
      commands: plugin.commands,
      agents: plugin.agents,
      mcpServers: plugin.mcpServers,
    },
  }));
}

function defaultPluginDeps(cwd: string): PluginManagerDeps {
  return {
    ensureDefaultMarketplace,
    loadCatalogs: loadMarketplaceCatalogs,
    searchCatalog: searchCatalogPlugins,
    listInstalled: () => snapshotToViews(listPluginSnapshot(cwd).plugins),
    install: (marketplace, name) =>
      installPluginWithDependencies(marketplace, name, createDefaultDeps()),
    uninstall: uninstallPlugin,
    setEnabled: (id, enabled) => {
      setPluginEnabled(id, enabled, cwd);
    },
    invalidateCache: invalidatePluginCache,
  };
}

/** Human-readable provenance for a catalogue entry's source. */
export function describePluginSource(entry: MarketplacePluginEntry): string {
  const source = entry.source;
  if (typeof source === "string") {
    return source;
  }
  switch (source.source) {
    case "github":
      return `github: ${source.repo}${source.ref ? `@${source.ref}` : ""}`;
    case "npm":
      return `npm: ${source.package}${source.version ? `@${source.version}` : ""}`;
    case "url":
      return "type" in source && source.type === "zip"
        ? `zip: ${source.url}`
        : `git: ${source.url}${"ref" in source && source.ref ? `@${source.ref}` : ""}`;
    case "git-subdir":
      return `git: ${source.url} (${source.path})${source.ref ? `@${source.ref}` : ""}`;
    case "pip":
      return `pip: ${source.package ?? entry.name}`;
    default:
      return JSON.stringify(source);
  }
}

function splitId(id: string): { name: string; marketplace?: string } {
  const at = id.lastIndexOf("@");
  if (at <= 0) {
    return { name: id };
  }
  return { name: id.slice(0, at), marketplace: id.slice(at + 1) };
}

export class PluginManager {
  constructor(private readonly deps: PluginManagerDeps) {}

  static create(cwd: string = process.cwd()): PluginManager {
    return new PluginManager(defaultPluginDeps(cwd));
  }

  list(): { plugins: InstalledPluginView[]; error?: string } {
    try {
      return { plugins: this.deps.listInstalled() };
    } catch (error) {
      return {
        plugins: [],
        error: error instanceof Error ? error.message : String(error),
      };
    }
  }

  private catalogViews(
    query: string,
    installed: InstalledPluginView[],
  ): PluginCatalogEntryView[] {
    const byId = new Map(installed.map((plugin) => [plugin.id, plugin]));
    const byName = new Map(installed.map((plugin) => [plugin.name, plugin]));
    return this.deps
      .searchCatalog(this.deps.loadCatalogs(), query)
      .slice(0, 100)
      .map(({ marketplace, plugin }) => {
        const id = `${plugin.name}@${marketplace}`;
        const found = byId.get(id) ?? byName.get(plugin.name);
        return {
          id,
          name: plugin.name,
          marketplace,
          version: plugin.version,
          description: plugin.description,
          author: plugin.author?.name,
          category: plugin.category,
          tags: plugin.tags,
          source: describePluginSource(plugin),
          componentTypes: plugin.componentTypes,
          dependencies: plugin.dependencies,
          installed: !!found,
          enabled: found?.enabled,
        };
      });
  }

  /** Resolve an id (or bare name) to exactly one catalogue entry. */
  private resolveEntry(id: string): {
    marketplace: string;
    plugin: MarketplacePluginEntry;
  } {
    const { name, marketplace } = splitId(id.trim());
    const matches: { marketplace: string; plugin: MarketplacePluginEntry }[] =
      [];
    for (const catalog of this.deps.loadCatalogs()) {
      if (marketplace && catalog.marketplace !== marketplace) {
        continue;
      }
      for (const plugin of catalog.plugins) {
        if (plugin.name === name) {
          matches.push({ marketplace: catalog.marketplace, plugin });
        }
      }
    }
    if (matches.length === 0) {
      throw new Error(
        `No plugin named "${id}" in the registered marketplaces. Search first, or add a marketplace from the CLI.`,
      );
    }
    if (matches.length > 1) {
      throw new Error(
        `"${name}" exists in more than one marketplace: ${matches
          .map((match) => `${name}@${match.marketplace}`)
          .join(", ")}. Use the full id.`,
      );
    }
    return matches[0];
  }

  /**
   * Walk the transitive dependency closure over the loaded catalogues,
   * rendering each dependency with its own marketplace and source.
   * Cross-marketplace dependencies are marked; one that cannot be
   * resolved from the catalogues is still named, never silently dropped
   * from the trust disclosure.
   */
  private dependencySources(
    marketplace: string,
    plugin: MarketplacePluginEntry,
  ): string[] {
    const catalogs = this.deps.loadCatalogs();
    const lines: string[] = [];
    const visited = new Set<string>([`${plugin.name}@${marketplace}`]);
    const walk = (
      parentMarketplace: string,
      parent: MarketplacePluginEntry,
    ): void => {
      for (const reference of parent.dependencies ?? []) {
        const at = reference.lastIndexOf("@");
        const depName = at > 0 ? reference.slice(0, at) : reference;
        const depMarketplace =
          at > 0 ? reference.slice(at + 1) : parentMarketplace;
        const depId = `${depName}@${depMarketplace}`;
        if (visited.has(depId)) continue;
        visited.add(depId);
        const cross =
          depMarketplace !== marketplace ? " [cross-marketplace]" : "";
        const entry = catalogs
          .find((catalog) => catalog.marketplace === depMarketplace)
          ?.plugins.find((candidate) => candidate.name === depName);
        if (!entry) {
          lines.push(
            `${depId} — source unavailable (not in the registered marketplaces)${cross}`,
          );
          continue;
        }
        lines.push(
          `${depId} from marketplace ${depMarketplace}; source: ${describePluginSource(entry)}${cross}`,
        );
        walk(depMarketplace, entry);
      }
    };
    walk(marketplace, plugin);
    return lines;
  }

  private preview(id: string): PluginInstallPreview {
    const { marketplace, plugin } = this.resolveEntry(id);
    const fullId = `${plugin.name}@${marketplace}`;
    const installed = this.deps
      .listInstalled()
      .some((entry) => entry.id === fullId || entry.name === plugin.name);
    return {
      id: fullId,
      name: plugin.name,
      marketplace,
      version: plugin.version,
      description: plugin.description,
      author: plugin.author?.name,
      source: describePluginSource(plugin),
      componentTypes: plugin.componentTypes,
      dependencies: plugin.dependencies ?? [],
      dependencySources: this.dependencySources(marketplace, plugin),
      alreadyInstalled: installed,
    };
  }

  async manage(request: PluginManageRequest): Promise<PluginManageResult> {
    try {
      switch (request.action) {
        case "search": {
          let warning: string | undefined;
          try {
            const seeded = await this.deps.ensureDefaultMarketplace();
            warning = seeded.message || undefined;
          } catch (error) {
            warning = error instanceof Error ? error.message : String(error);
          }
          return {
            status: "ok",
            results: this.catalogViews(request.query, this.list().plugins),
            warning,
          };
        }
        case "previewInstall":
          return { status: "ok", preview: this.preview(request.id) };
        case "install": {
          const preview = this.preview(request.id);
          if (!request.confirmed) {
            return {
              status: "error",
              error:
                "Install not confirmed. Review the source and confirm before installing.",
              preview,
            };
          }
          const plan = await this.deps.install(
            preview.marketplace,
            preview.name,
          );
          this.deps.invalidateCache();
          const extra =
            plan.installed.length > 1
              ? ` (with ${plan.installed.length - 1} dependenc${plan.installed.length === 2 ? "y" : "ies"})`
              : "";
          return {
            status: "ok",
            message: `Installed ${preview.id}${extra}.`,
            plugins: this.list().plugins,
          };
        }
        case "uninstall": {
          const removed = this.deps.uninstall(request.id);
          this.deps.invalidateCache();
          if (removed === 0) {
            return {
              status: "error",
              error: `Plugin "${request.id}" is not installed (nothing removed).`,
              plugins: this.list().plugins,
            };
          }
          return {
            status: "ok",
            message: `Uninstalled ${request.id}.`,
            plugins: this.list().plugins,
          };
        }
        case "setEnabled": {
          this.deps.setEnabled(request.id, request.enabled);
          this.deps.invalidateCache();
          return {
            status: "ok",
            message: `${request.enabled ? "Enabled" : "Disabled"} ${request.id}.`,
            plugins: this.list().plugins,
          };
        }
      }
    } catch (error) {
      return {
        status: "error",
        error: error instanceof Error ? error.message : String(error),
        plugins: this.list().plugins,
      };
    }
  }
}

/* ------------------------------------------------------------------ MCP */

const MCP_REGISTRY_URL = "https://registry.modelcontextprotocol.io/v0/servers";
const MCP_SERVER_URL = "https://registry.modelcontextprotocol.io/v0/servers/";

export interface McpManagerDeps {
  /** Servers from the shared mcp.json files, disabled ones included. */
  loadServers: () => Array<Record<string, unknown> & { name: string }>;
  curated: MarketplaceServer[];
  fetchRegistry: (url: string) => Promise<unknown>;
  installResolved: (server: ResolvedMarketplaceServer) => string;
  removeServer: (name: string) => McpServerEditResult;
  setServerDisabled: (name: string, disabled: boolean) => McpServerEditResult;
}

async function fetchRegistryJson(url: string): Promise<unknown> {
  const target = await assertPublicHttpUrl(url);
  const response = await fetch(target, {
    headers: { Accept: "application/json" },
    signal: AbortSignal.timeout(15000),
  });
  if (!response.ok) {
    throw new Error(`HTTP ${response.status} from ${url}`);
  }
  return response.json();
}

function defaultMcpDeps(cwd: string): McpManagerDeps {
  return {
    loadServers: () => loadMcpJsonServers(cwd, { includeDisabled: true }),
    curated: MCP_MARKETPLACE,
    fetchRegistry: fetchRegistryJson,
    installResolved: (server) => installResolvedServer(server),
    removeServer: (name) => removeMcpServer(name, cwd),
    setServerDisabled: (name, disabled) =>
      setMcpServerDisabled(name, disabled, cwd),
  };
}

function serverTarget(server: Record<string, unknown>): string | undefined {
  if (typeof server.command === "string") {
    const args = Array.isArray(server.args)
      ? server.args.filter((arg) => typeof arg === "string").join(" ")
      : "";
    return args ? `${server.command} ${args}` : server.command;
  }
  if (typeof server.url === "string") {
    return server.url;
  }
  return undefined;
}

export class McpManager {
  constructor(private readonly deps: McpManagerDeps) {}

  static create(cwd: string = process.cwd()): McpManager {
    return new McpManager(defaultMcpDeps(cwd));
  }

  list(): McpServerView[] {
    return this.deps.loadServers().map((server) => ({
      name: server.name,
      target: serverTarget(server),
      enabled: server.disabled !== true,
      envKeys:
        server.env && typeof server.env === "object"
          ? Object.keys(server.env as Record<string, unknown>)
          : undefined,
    }));
  }

  private curatedViews(query: string): McpCatalogEntryView[] {
    const installed = new Set(this.list().map((server) => server.name));
    const needle = query.trim().toLowerCase();
    return this.deps.curated
      .filter(
        (server) =>
          !needle ||
          `${server.name} ${server.title} ${server.description}`
            .toLowerCase()
            .includes(needle),
      )
      .map((server) => ({
        name: server.name,
        title: server.title,
        description: server.description,
        origin: "curated" as const,
        target: `${server.command} ${server.args.join(" ")}`,
        envKeys: server.envKeys,
        installed: installed.has(server.name),
      }));
  }

  private async registrySearch(query: string): Promise<McpCatalogEntryView[]> {
    const url = new URL(MCP_REGISTRY_URL);
    url.searchParams.set("search", query);
    url.searchParams.set("limit", "20");
    const payload = await this.deps.fetchRegistry(url.toString());
    const servers = Array.isArray(payload)
      ? (payload as RegistryServerEntry[])
      : Array.isArray((payload as { servers?: unknown })?.servers)
        ? (payload as { servers: RegistryServerEntry[] }).servers
        : [];
    const installed = new Set(this.list().map((server) => server.name));
    return servers.flatMap((entry) => {
      let resolved: ResolvedMarketplaceServer;
      try {
        resolved = resolveRegistryServer(entry);
      } catch {
        // An entry with an invalid name/identifier is not installable;
        // skip it instead of failing the whole search.
        return [];
      }
      return [{
        name: resolved.name,
        title: resolved.title,
        description: resolved.description,
        origin: "registry" as const,
        target: resolved.command
          ? `${resolved.command} ${(resolved.args ?? []).join(" ")}`
          : resolved.url,
        envKeys: resolved.envKeys,
        installed: installed.has(resolved.name),
      }];
    });
  }

  private async resolveForInstall(
    name: string,
  ): Promise<{
    preview: McpInstallPreview;
    resolved: ResolvedMarketplaceServer;
  }> {
    const existing = this.list().find((server) => server.name === name);
    const installed = !!existing;
    const preservedEnvKeys = existing?.envKeys?.length
      ? existing.envKeys
      : undefined;
    const curated = this.deps.curated.find((server) => server.name === name);
    if (curated) {
      return {
        preview: {
          name: curated.name,
          title: curated.title,
          description: curated.description,
          origin: "curated",
          target: `${curated.command} ${curated.args.join(" ")}`,
          envKeys: curated.envKeys,
          alreadyInstalled: installed,
          preservedEnvKeys,
        },
        resolved: {
          name: curated.name,
          title: curated.title,
          description: curated.description,
          command: curated.command,
          args: curated.args,
          envKeys: curated.envKeys,
        },
      };
    }
    const payload = await this.deps.fetchRegistry(
      `${MCP_SERVER_URL}${encodeURIComponent(name)}`,
    );
    const entry = (
      Array.isArray(payload)
        ? (payload as RegistryServerEntry[])[0]
        : (payload as RegistryServerEntry)
    ) as RegistryServerEntry | undefined;
    if (!entry || (!entry.name && !entry.title)) {
      throw new Error(
        `No MCP server named "${name}" in the curated list or the public registry.`,
      );
    }
    const resolved = resolveRegistryServer(entry);
    if (!resolved.command && !resolved.url) {
      throw new Error(
        `MCP server "${name}" has no installable transport (no npm package or remote URL).`,
      );
    }
    return {
      preview: {
        name: resolved.name,
        title: resolved.title,
        description: resolved.description,
        origin: "registry",
        target: resolved.command
          ? `${resolved.command} ${(resolved.args ?? []).join(" ")}`
          : resolved.url,
        envKeys: resolved.envKeys,
        alreadyInstalled: installed,
        preservedEnvKeys,
      },
      resolved,
    };
  }

  async manage(request: McpManageRequest): Promise<McpManageResult> {
    try {
      switch (request.action) {
        case "list":
          return { status: "ok", servers: this.list() };
        case "search": {
          const curated = this.curatedViews(request.query);
          if (!request.query.trim()) {
            return { status: "ok", results: curated, servers: this.list() };
          }
          try {
            const registry = await this.registrySearch(request.query);
            const seen = new Set(curated.map((entry) => entry.name));
            return {
              status: "ok",
              results: [
                ...curated,
                ...registry.filter((entry) => !seen.has(entry.name)),
              ],
              servers: this.list(),
            };
          } catch (error) {
            return {
              status: "ok",
              results: curated,
              servers: this.list(),
              warning: `Registry search failed: ${error instanceof Error ? error.message : String(error)}`,
            };
          }
        }
        case "previewInstall": {
          const { preview } = await this.resolveForInstall(request.name);
          return { status: "ok", preview };
        }
        case "install": {
          const { preview, resolved } = await this.resolveForInstall(
            request.name,
          );
          if (!request.confirmed) {
            return {
              status: "error",
              error:
                "Install not confirmed. Review the launch command and confirm before installing.",
              preview,
            };
          }
          const file = this.deps.installResolved(resolved);
          // Installing replaces the entry wholesale, which also clears a
          // stale `disabled: true` mark: installing is enabling.
          return {
            status: "ok",
            message: `Installed MCP server ${resolved.name} into ${file}.`,
            servers: this.list(),
          };
        }
        case "remove": {
          const result = this.deps.removeServer(request.name);
          if (result.status !== "done") {
            return {
              status: "error",
              error:
                result.status === "read-only"
                  ? `MCP server "${request.name}" is declared in the read-only ${result.path}, so it cannot be removed here.`
                  : `MCP server "${request.name}" is not configured.`,
              servers: this.list(),
            };
          }
          return {
            status: "ok",
            message: `Removed MCP server ${request.name}.`,
            servers: this.list(),
          };
        }
        case "setEnabled": {
          const result = this.deps.setServerDisabled(
            request.name,
            !request.enabled,
          );
          if (result.status !== "done") {
            return {
              status: "error",
              error:
                result.status === "read-only"
                  ? `MCP server "${request.name}" is declared in the read-only ${result.path}, so it cannot be ${request.enabled ? "enabled" : "disabled"} here.`
                  : `MCP server "${request.name}" is not configured.`,
              servers: this.list(),
            };
          }
          return {
            status: "ok",
            message: `${request.enabled ? "Enabled" : "Disabled"} MCP server ${request.name}.`,
            servers: this.list(),
          };
        }
      }
    } catch (error) {
      return {
        status: "error",
        error: error instanceof Error ? error.message : String(error),
        servers: this.list(),
      };
    }
  }
}
