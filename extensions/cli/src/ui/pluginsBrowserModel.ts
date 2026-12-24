import fs from "fs";

import { t } from "core/i18n/index.js";
import {
  BUILTIN_MARKETPLACE_NAME,
  getBuiltinMarketplaceCatalog,
} from "core/plugins/bundledMarketplace.js";
import { getPluginSearchRoots } from "core/plugins/directories.js";
import {
  searchCatalogPlugins,
  type CatalogEntry,
} from "core/plugins/discover.js";
import { loadAllPlugins } from "core/plugins/loader.js";
import {
  discoverInstalledPlugins,
  type LoadedPlugin,
} from "core/plugins/manifest.js";
import { parseMarketplaceManifest } from "core/plugins/marketplaceManager.js";
import {
  loadInstalledPlugins,
  loadKnownMarketplaces,
} from "core/plugins/marketplaceRegistry.js";
import type {
  MarketplacePluginEntry,
  MarketplaceSource,
  PluginSource,
} from "core/plugins/marketplaceTypes.js";
import {
  componentsFor,
  hasComponents,
  type PluginComponents,
} from "core/plugins/pluginComponents.js";

export { componentsFor, hasComponents, type PluginComponents };

import type { Theme } from "./theme/tokens.js";

export type StatusKind =
  "enabled" | "disabled" | "update" | "pending" | "error" | "not-installed";

export interface InstalledEntry {
  plugin: LoadedPlugin;
  version?: string;
  enabled: boolean;
}

export interface ListRow {
  key: string;
  name: string;
  marketplace: string;
  detail: string;
  installed: boolean;
  version?: string;
  updateVersion?: string;
  enabled?: boolean;
  /** Install count from the official marketplace statistics, when known. */
  installs?: number;
  /** Declared capability kinds from the catalogue entry, when stated. */
  componentTypes?: string[];
  /** Second line for marketplace rows: where the catalogue comes from. */
  sourceLine?: string;
  /** The synthetic "+ Add marketplace" row at the top of that tab. */
  kind?: "add-marketplace";
}

export interface DetailTarget {
  name: string;
  marketplace: string;
}

export interface BrowserSnapshot {
  all: InstalledEntry[];
  unknownEnabled: string[];
}

export function splitPluginId(id: string): {
  name: string;
  marketplace: string;
} {
  const at = id.lastIndexOf("@");
  return at > 0
    ? { name: id.slice(0, at), marketplace: id.slice(at + 1) }
    : { name: id, marketplace: "" };
}

export function describeSource(source: PluginSource | undefined): string {
  if (!source) return "";
  if (typeof source === "string") return source;
  switch (source.source) {
    case "npm":
      return `npm:${source.package}`;
    case "github":
      return `github:${source.repo}`;
    case "url":
      return `url:${source.url}`;
    case "git-subdir":
      return `git:${source.url} (${source.path})`;
    case "pip":
      return `pip:${source.package ?? ""}`;
    default:
      return "";
  }
}

/**
 * Reads every registered marketplace, keeping the names that failed instead of
 * dropping them. A single unreadable cache must leave the other catalogs on
 * screen and surface which marketplace is missing.
 */
export function loadCatalogs(): {
  catalogs: CatalogEntry[];
  failed: string[];
} {
  const known = loadKnownMarketplaces();
  const catalogs: CatalogEntry[] = [];
  const failed: string[] = [];
  for (const marketplace of Object.keys(known).sort()) {
    try {
      const manifest = parseMarketplaceManifest(
        JSON.parse(
          fs.readFileSync(known[marketplace].installLocation, "utf-8"),
        ),
      );
      catalogs.push({ marketplace, plugins: manifest.plugins });
    } catch {
      failed.push(marketplace);
    }
  }
  if (
    !catalogs.some((entry) => entry.marketplace === BUILTIN_MARKETPLACE_NAME)
  ) {
    catalogs.push(getBuiltinMarketplaceCatalog());
  }
  return { catalogs, failed };
}

export function updateVersionFor(
  installed: InstalledEntry | undefined,
  entry: MarketplacePluginEntry | undefined,
): string | undefined {
  if (!installed || !entry?.version) return undefined;
  return entry.version === (installed.version ?? "0.0.0")
    ? undefined
    : entry.version;
}

export function loadBrowserSnapshot(): BrowserSnapshot {
  const loaded = loadAllPlugins();
  const enabledIds = new Set(loaded.plugins.map((plugin) => plugin.id));
  const registry = loadInstalledPlugins();
  const all: InstalledEntry[] = discoverInstalledPlugins(
    getPluginSearchRoots(),
  ).map((plugin) => ({
    plugin,
    version: registry.plugins[plugin.id]?.[0]?.version ?? plugin.version,
    enabled: enabledIds.has(plugin.id),
  }));
  return { all, unknownEnabled: loaded.unknownEnabledPlugins };
}

export function installedRowsFor(
  snapshot: BrowserSnapshot,
  catalogs: CatalogEntry[] | null,
): ListRow[] {
  return snapshot.all.map((installed) => {
    const { name, marketplace } = splitPluginId(installed.plugin.id);
    const entry = catalogs
      ?.find((catalog) => catalog.marketplace === marketplace)
      ?.plugins.find((plugin) => plugin.name === name);
    return {
      key: installed.plugin.id,
      name,
      marketplace,
      detail: installed.plugin.description ?? "",
      installed: true,
      version: installed.version,
      enabled: installed.enabled,
      updateVersion: updateVersionFor(installed, entry),
    };
  });
}

export function discoverRowsFor(
  catalogs: CatalogEntry[] | null,
  query: string,
  snapshot: BrowserSnapshot,
  installCounts?: Map<string, number>,
): ListRow[] {
  if (catalogs === null) return [];
  const rows = searchCatalogPlugins(catalogs, query).map((match) => {
    const key = `${match.plugin.name}@${match.marketplace}`;
    const installed = snapshot.all.find(
      (candidate) => candidate.plugin.id === key,
    );
    return {
      key,
      name: match.plugin.name,
      marketplace: match.marketplace,
      detail: match.plugin.description ?? "",
      installed: Boolean(installed),
      version: match.plugin.version,
      enabled: installed?.enabled,
      updateVersion: updateVersionFor(installed, match.plugin),
      installs: installCounts?.get(key),
      componentTypes: match.plugin.componentTypes,
    };
  });
  return rows.sort((a, b) => {
    const countA = a.installs ?? 0;
    const countB = b.installs ?? 0;
    if (countA !== countB) return countB - countA;
    return a.name.localeCompare(b.name);
  });
}

/** Rows for errors: catalogs that failed to load and enabled-but-missing plugins. */
export function errorRowsFor(
  failed: string[],
  unknownEnabled: string[],
): ListRow[] {
  return [
    ...failed.map((name) => ({
      key: `catalog:${name}`,
      name: t("plugins.browser.marketplaceRow", { name }),
      marketplace: name,
      detail: t("plugins.browser.catalogWarning", { names: name }),
      installed: false,
    })),
    ...unknownEnabled.map((id) => ({
      key: `enabled:${id}`,
      name: id,
      marketplace: "",
      detail: t("plugins.browser.unknownEnabledWarning", { names: id }),
      installed: false,
    })),
  ];
}

/** Rows for the stats tab: one row per fact a reader may want to check. */
export function statsRowsFor(
  installed: number,
  marketplaces: number,
  catalog: number,
): ListRow[] {
  return [
    {
      key: "stats:total",
      name: t("plugins.browser.statsSummary", {
        plugins: installed,
        marketplaces,
        catalog,
      }),
      marketplace: "",
      detail: "",
      installed: false,
    },
  ];
}

/** Rows for installed services: MCP servers, skills and commands from plugins. */
export function serviceRowsFor(snapshot: BrowserSnapshot): ListRow[] {
  const rows: ListRow[] = [];
  for (const installed of snapshot.all) {
    const components = componentsFor(installed.plugin);
    if (!hasComponents(components)) continue;
    for (const [field, label] of [
      ["mcpServers", "plugins.browser.servicesMcp"],
      ["skills", "plugins.browser.servicesSkills"],
      ["commands", "plugins.browser.servicesCommands"],
      ["agents", "plugins.browser.servicesAgents"],
      ["hooks", "plugins.browser.componentHooks"],
    ] as const) {
      const values = components[field];
      if (values.length === 0) continue;
      rows.push({
        key: `service:${installed.plugin.id}:${field}`,
        name: `${installed.plugin.id} · ${t(label, { list: values.join(", ") })}`,
        marketplace: "",
        detail: "",
        installed: true,
      });
    }
  }
  return rows;
}

/** Human-readable provenance for a registered marketplace's source. */
export function describeMarketplaceSource(source: MarketplaceSource): string {
  switch (source.source) {
    case "github":
      return source.repo;
    case "git":
    case "url":
      return source.url;
    case "npm":
      return `npm:${source.package}`;
    case "file":
    case "directory":
      return source.path;
  }
}

/** "2h ago" for a real recorded timestamp; undefined when there is none. */
export function relativeUpdated(
  lastUpdated: string | undefined,
  now: number = Date.now(),
): string | undefined {
  if (!lastUpdated) return undefined;
  const then = new Date(lastUpdated).getTime();
  if (!Number.isFinite(then)) return undefined;
  const minutes = Math.floor((now - then) / 60000);
  if (minutes < 1) return t("plugins.browser.updatedJustNow");
  if (minutes < 60)
    return t("plugins.browser.updatedMinutes", { count: minutes });
  const hours = Math.floor(minutes / 60);
  if (hours < 24) return t("plugins.browser.updatedHours", { count: hours });
  return t("plugins.browser.updatedDays", { count: Math.floor(hours / 24) });
}

/**
 * Rows for the Marketplaces tab: the add row first, then one row per
 * registered source with its real available/installed counts and the
 * recorded update time. A catalogue that failed to load says so instead of
 * showing a made-up zero.
 */
export function marketplaceRowsFor(
  catalogs: CatalogEntry[] | null,
  installedIds: string[] = [],
): ListRow[] {
  const known = loadKnownMarketplaces();
  const rows: ListRow[] = [
    {
      key: "marketplace:add",
      name: t("plugins.browser.addMarketplace"),
      marketplace: "",
      detail: t("plugins.browser.addMarketplaceHint"),
      installed: false,
      kind: "add-marketplace",
    },
  ];
  for (const name of Object.keys(known).sort()) {
    const record = known[name];
    const available = catalogs?.find((c) => c.marketplace === name)?.plugins
      .length;
    const installed = installedIds.filter((id) =>
      id.endsWith(`@${name}`),
    ).length;
    const updated = relativeUpdated(record.lastUpdated);
    const detail =
      available === undefined
        ? updated
          ? t("plugins.browser.marketplaceStatsUnknown", { installed, updated })
          : t("plugins.browser.marketplaceUnknownCount")
        : updated
          ? t("plugins.browser.marketplaceStats", {
              available,
              installed,
              updated,
            })
          : t("plugins.browser.marketplaceStatsNoUpdate", {
              available,
              installed,
            });
    rows.push({
      key: name,
      name,
      marketplace: "",
      detail,
      installed: installed > 0,
      sourceLine: describeMarketplaceSource(record.source),
    });
  }
  return rows;
}

export function detailStatusKind(
  installed: InstalledEntry | undefined,
  id: string,
  busy: string | null,
  error: string | undefined,
  updateTo: string | undefined,
): StatusKind {
  if (installed === undefined) return "not-installed";
  if (busy === id) return "pending";
  if (error !== undefined) return "error";
  if (installed.enabled === false) return "disabled";
  if (updateTo !== undefined) return "update";
  return "enabled";
}

export function statusLabel(kind: StatusKind): string {
  switch (kind) {
    case "enabled":
      return t("plugins.browser.statusEnabled");
    case "disabled":
      return t("plugins.browser.statusDisabled");
    case "update":
      return t("plugins.browser.statusUpdate");
    case "pending":
      return t("plugins.browser.statusPending");
    case "error":
      return t("plugins.browser.statusError");
    case "not-installed":
      return t("plugins.browser.statusNotInstalled");
  }
}

/** Resolved by the caller's useTheme(): this module renders nothing itself. */
export function statusColor(kind: StatusKind, theme: Theme): string {
  switch (kind) {
    case "enabled":
      return "green";
    case "disabled":
      return theme.status.idle;
    case "update":
      return "cyan";
    case "pending":
      return theme.status.idle;
    case "error":
      return "red";
    case "not-installed":
      return "gray";
  }
}
