import fs from "fs";
import path from "path";

import { t } from "core/i18n/index.js";
import { getPluginCacheDirectory } from "core/plugins/directories.js";

import { parseMarketplaceManifest } from "./marketplaceManager.js";
import { loadKnownMarketplaces } from "./marketplaceRegistry.js";
import { resolveWithin } from "./marketplaceSources.js";
import { PluginSource, sanitizeSegment } from "./marketplaceTypes.js";

export class PluginInstallError extends Error {}

/** Resolve a relative marketplace source, refusing anything that escapes it. */
export function resolveRelativeSource(
  marketplaceRoot: string,
  value: string,
  marketplaceName: string,
): string {
  let source: string;
  try {
    source = resolveWithin(marketplaceRoot, value);
  } catch {
    source = "";
  }
  if (!source || !fs.existsSync(source)) {
    throw new PluginInstallError(
      t("plugins.sourceMissing", {
        source: value,
        marketplace: marketplaceName,
      }),
    );
  }
  return source;
}

/** Resolve and check a cloned subdirectory, cleaning the clone up on failure. */
export function takeSubdir(
  cloneTarget: string,
  subPath: string,
  id: string,
): string {
  let inner: string;
  try {
    inner = resolveWithin(cloneTarget, subPath);
  } catch {
    inner = "";
  }
  if (!inner || !fs.existsSync(inner)) {
    fs.rmSync(cloneTarget, { recursive: true, force: true });
    throw new PluginInstallError(
      t("plugins.subdirMissing", { id, path: subPath }),
    );
  }
  return inner;
}

/** One-line rendering of a marketplace or plugin source, for trust prompts. */
export function describeSource(source: unknown): string {
  if (typeof source === "string") return source;
  if (source && typeof source === "object") {
    const detail = source as Record<string, unknown>;
    const parts = [
      detail.source,
      detail.repo ?? detail.url ?? detail.package ?? detail.path,
      detail.ref ? `ref ${String(detail.ref)}` : undefined,
      detail.version ? `version ${String(detail.version)}` : undefined,
      detail.registry ? `registry ${String(detail.registry)}` : undefined,
    ].filter((part) => typeof part === "string" && part !== "");
    if (parts.length > 0) return parts.join(" ");
  }
  return JSON.stringify(source) ?? String(source);
}

export interface PluginDependencySource {
  id: string;
  marketplace: string;
  marketplaceSource: string;
  pluginSource: string;
  /** The dependency comes from a different marketplace than its parent. */
  crossMarketplace: boolean;
}

export interface PluginInstallSource {
  id: string;
  marketplace: string;
  marketplaceSource: string;
  pluginSource: string;
  dependencies: string[];
  /**
   * The full transitive dependency closure with each dependency's own
   * marketplace and source, so the trust gate discloses every catalogue
   * code will be fetched from — not just the top plugin's.
   */
  dependencySources: PluginDependencySource[];
}

/**
 * Where an install would fetch code from, resolved without installing
 * anything. The trust gate shows this before any bytes move; it throws the
 * same errors the install itself would for an unknown marketplace/plugin.
 */
export function describePluginInstallSource(
  marketplaceName: string,
  pluginName: string,
): PluginInstallSource {
  const manifestFor = (marketplace: string) => {
    const record = loadKnownMarketplaces()[marketplace];
    if (!record) {
      throw new PluginInstallError(
        t("plugins.noMarketplace", { name: marketplace }),
      );
    }
    if (!fs.existsSync(record.installLocation)) {
      throw new PluginInstallError(
        t("plugins.marketplaceNotFetched", { name: marketplace }),
      );
    }
    return {
      record,
      manifest: parseMarketplaceManifest(
        JSON.parse(fs.readFileSync(record.installLocation, "utf-8")),
      ),
    };
  };
  const entryFor = (marketplace: string, name: string) => {
    const { record, manifest } = manifestFor(marketplace);
    const entry = manifest.plugins.find((candidate) => candidate.name === name);
    if (!entry) {
      throw new PluginInstallError(
        t("plugins.marketplaceHasNoPlugin", {
          marketplace,
          plugin: name,
        }),
      );
    }
    return { record, manifest, entry };
  };

  const { record, entry } = entryFor(marketplaceName, pluginName);
  const dependencySources: PluginDependencySource[] = [];
  const visited = new Set<string>([`${pluginName}@${marketplaceName}`]);
  const walk = (
    parentMarketplace: string,
    parentEntry: typeof entry,
    parentManifest: ReturnType<typeof manifestFor>["manifest"],
  ): void => {
    for (const reference of parentEntry.dependencies ?? []) {
      const dependency = parseDependency(reference, parentMarketplace);
      const depId = `${dependency.name}@${dependency.marketplace}`;
      if (
        dependency.marketplace !== parentMarketplace &&
        !(parentManifest.allowCrossMarketplaceDependenciesOn ?? []).includes(
          dependency.marketplace,
        )
      ) {
        throw new PluginInstallError(
          t("plugins.dependencyNotAllowed", {
            id: `${parentEntry.name}@${parentMarketplace}`,
            reference,
            marketplace: parentMarketplace,
            target: dependency.marketplace,
          }),
        );
      }
      if (visited.has(depId)) continue;
      visited.add(depId);
      const dep = entryFor(dependency.marketplace, dependency.name);
      dependencySources.push({
        id: depId,
        marketplace: dependency.marketplace,
        marketplaceSource: describeSource(dep.record.source),
        pluginSource: describeSource(dep.entry.source),
        crossMarketplace: dependency.marketplace !== marketplaceName,
      });
      walk(dependency.marketplace, dep.entry, dep.manifest);
    }
  };
  walk(marketplaceName, entry, entryFor(marketplaceName, pluginName).manifest);

  return {
    id: `${pluginName}@${marketplaceName}`,
    marketplace: marketplaceName,
    marketplaceSource: describeSource(record.source),
    pluginSource: describeSource(entry.source),
    dependencies: entry.dependencies ?? [],
    dependencySources,
  };
}

/**
 * Where a plugin entry's `source` is read from. A relative path resolves inside
 * the marketplace that declared it; the remote forms reuse the fetch machinery
 * the marketplace layer already uses. The object forms are what a catalogue
 * written for the reference tool uses, so both spellings are accepted.
 */
function classifyPluginSource(source: PluginSource): {
  kind: "relative" | "github" | "git" | "gitSubdir" | "npm";
  value: string;
  ref?: string;
  subPath?: string;
} {
  if (typeof source !== "string") {
    const detail = source as Record<string, unknown>;
    switch (detail.source) {
      case "npm":
        if (typeof detail.package !== "string" || !detail.package) {
          throw new PluginInstallError(t("plugins.npmNeedsPackage"));
        }
        return { kind: "npm", value: detail.package };
      case "github":
        if (typeof detail.repo !== "string" || !detail.repo) {
          throw new PluginInstallError(t("plugins.githubNeedsRepo"));
        }
        return {
          kind: "github",
          value: detail.repo,
          ref: typeof detail.ref === "string" ? detail.ref : undefined,
        };
      case "url":
        if (typeof detail.url !== "string" || !detail.url) {
          throw new PluginInstallError(t("plugins.urlNeedsUrl"));
        }
        // A url source is fetched as a git repository, which is what the name
        // means wherever it appears.
        return {
          kind: "git",
          value: detail.url,
          ref: typeof detail.ref === "string" ? detail.ref : undefined,
        };
      case "git-subdir":
        if (
          typeof detail.url !== "string" ||
          typeof detail.path !== "string" ||
          !detail.url ||
          !detail.path
        ) {
          throw new PluginInstallError(t("plugins.gitSubdirNeedsUrlAndPath"));
        }
        return {
          kind: "gitSubdir",
          value: detail.url,
          ref: typeof detail.ref === "string" ? detail.ref : undefined,
          subPath: detail.path,
        };
      case "pip":
        throw new PluginInstallError(t("plugins.pipUnsupported"));
      default:
        throw new PluginInstallError(
          t("plugins.unsupportedSourceType", { type: String(detail.source) }),
        );
    }
  }

  if (source.startsWith("github:")) {
    return { kind: "github", value: source.slice("github:".length) };
  }
  if (source.startsWith("git:")) {
    return { kind: "git", value: source.slice("git:".length) };
  }
  if (source.startsWith("url:")) {
    return { kind: "git", value: source.slice("url:".length) };
  }
  if (source.startsWith("npm:")) {
    return { kind: "npm", value: source.slice("npm:".length) };
  }
  if (/^[a-z][a-z0-9+.-]*:/i.test(source)) {
    throw new PluginInstallError(t("plugins.unsupportedSource", { source }));
  }
  return { kind: "relative", value: source };
}

export function resolveInstallSource(source: PluginSource) {
  if (typeof source === "object" && "type" in source && source.type === "zip") {
    return {
      kind: "zip",
      value: source.url,
      ref: undefined,
      subPath: undefined,
      zipSource: source,
    };
  }
  return { ...classifyPluginSource(source), zipSource: undefined };
}

export function marketplaceRootOf(manifestPath: string): string {
  // The manifest normally sits at .claude-plugin/marketplace.json; a `file`
  // source points at that file directly, so one more level can be missing.
  const container = path.dirname(manifestPath);
  return path.basename(container) === ".claude-plugin"
    ? path.dirname(container)
    : container;
}

export function installPathFor(
  marketplace: string,
  plugin: string,
  version: string,
): string {
  return path.join(
    getPluginCacheDirectory(),
    sanitizeSegment(marketplace),
    sanitizeSegment(plugin),
    sanitizeSegment(version),
  );
}

/**
 * Reduce a cloned marketplace repository to the plugin subdirectory its own
 * marketplace.json names. Community directory listings carry repo-level
 * sources, so the clone starts as the whole repo; a plugin the loader can use
 * is the named subdirectory inside it.
 */
export function reduceToDeclaredPluginSubdir(
  clone: string,
  target: string,
  pluginName: string,
): boolean {
  const pluginManifest = path.join(clone, ".claude-plugin", "plugin.json");
  if (fs.existsSync(pluginManifest)) return false;
  const marketplaceFile = path.join(
    clone,
    ".claude-plugin",
    "marketplace.json",
  );
  if (!fs.existsSync(marketplaceFile)) return false;
  let manifest;
  try {
    manifest = parseMarketplaceManifest(
      JSON.parse(fs.readFileSync(marketplaceFile, "utf-8")),
    );
  } catch {
    return false;
  }
  const entry =
    manifest.plugins.find((candidate) => candidate.name === pluginName) ??
    manifest.plugins.find(
      (candidate) =>
        typeof candidate.source === "string" &&
        path.basename(candidate.source) === pluginName,
    );
  const relative =
    entry && typeof entry.source === "string" ? entry.source : undefined;
  if (!relative) return false;
  let inner: string;
  try {
    inner = resolveWithin(clone, relative);
  } catch {
    return false;
  }
  if (!fs.existsSync(inner)) return false;
  const staging = path.join(
    path.dirname(target),
    `${path.basename(target)}.tmp-reduce`,
  );
  fs.rmSync(staging, { recursive: true, force: true });
  fs.cpSync(inner, staging, { recursive: true });
  fs.rmSync(target, { recursive: true, force: true });
  fs.cpSync(staging, target, { recursive: true });
  fs.rmSync(staging, { recursive: true, force: true });
  return true;
}

export function parseDependency(
  reference: string,
  defaultMarketplace: string,
): { name: string; marketplace: string } {
  const at = reference.lastIndexOf("@");
  if (at <= 0) return { name: reference, marketplace: defaultMarketplace };
  return {
    name: reference.slice(0, at),
    marketplace: reference.slice(at + 1),
  };
}
