import fs from "fs";
import path from "path";

import { t } from "../i18n/index.js";

import { getMarketplaceRecord } from "./bundledMarketplace.js";
import { invalidatePluginCache } from "./loader.js";
import { parseMarketplaceManifest } from "./marketplaceManager.js";
import {
  loadInstalledPlugins,
  recordPluginInstallation,
  removePluginInstallation,
  restorePluginInstallations,
} from "./marketplaceRegistry.js";
import {
  MarketplaceDeps,
  ensureGitCheckout,
  githubCloneUrls,
  unpackNpm,
} from "./marketplaceSources.js";
import { installZipPlugin } from "./pluginArchive.js";
import {
  PluginInstallError,
  describePluginInstallSource,
  describeSource,
  installPathFor,
  marketplaceRootOf,
  parseDependency,
  reduceToDeclaredPluginSubdir,
  resolveInstallSource,
  resolveRelativeSource,
  takeSubdir,
  type PluginDependencySource,
  type PluginInstallSource,
} from "./pluginInstallSource.js";

export {
  PluginInstallError,
  describePluginInstallSource,
  describeSource,
  type PluginDependencySource,
  type PluginInstallSource,
};

export interface InstalledPlugin {
  id: string;
  installPath: string;
  version: string;
  gitCommitSha?: string;
  reused: boolean;
  /**
   * A directory already sat at installPath before this attempt (an older
   * install or an orphan). Rollback must not delete it as if this attempt
   * had created it.
   */
  targetExisted?: boolean;
}

/** Resolve the marketplace manifest entry and target location for an install. */
function loadInstallTarget(marketplaceName: string, pluginName: string) {
  const record = getMarketplaceRecord(marketplaceName);
  if (!record) {
    throw new PluginInstallError(
      t("plugins.noMarketplace", { name: marketplaceName }),
    );
  }
  if (!fs.existsSync(record.installLocation)) {
    throw new PluginInstallError(
      t("plugins.marketplaceNotFetched", { name: marketplaceName }),
    );
  }
  const manifest = parseMarketplaceManifest(
    JSON.parse(fs.readFileSync(record.installLocation, "utf-8")),
  );
  const entry = manifest.plugins.find(
    (candidate) => candidate.name === pluginName,
  );
  if (!entry) {
    throw new PluginInstallError(
      t("plugins.marketplaceHasNoPlugin", {
        marketplace: marketplaceName,
        plugin: pluginName,
      }),
    );
  }
  const version = entry.version ?? "0.0.0";
  return {
    installLocation: record.installLocation,
    entry,
    id: `${pluginName}@${marketplaceName}`,
    version,
    target: installPathFor(marketplaceName, pluginName, version),
  };
}

/** Materialise the plugin tree in `staging`, returning the cloned commit. */
async function stagePluginSource(options: {
  source: ReturnType<typeof resolveInstallSource>;
  marketplaceName: string;
  pluginName: string;
  id: string;
  installLocation: string;
  target: string;
  staging: string;
  deps: MarketplaceDeps;
}): Promise<string | undefined> {
  const {
    source,
    marketplaceName,
    pluginName,
    id,
    installLocation,
    target,
    staging,
    deps,
  } = options;
  const { kind, value, ref, subPath, zipSource } = source;
  let gitCommitSha: string | undefined;
  if (zipSource) {
    await installZipPlugin(zipSource, staging, pluginName, deps);
  } else if (kind === "relative") {
    const sourceDir = resolveRelativeSource(
      marketplaceRootOf(installLocation),
      value,
      marketplaceName,
    );
    fs.mkdirSync(path.dirname(staging), { recursive: true });
    fs.cpSync(sourceDir, staging, { recursive: true });
  } else if (kind === "github" || kind === "git" || kind === "gitSubdir") {
    if (!deps.gitAvailable()) {
      throw new PluginInstallError(t("plugins.needsGit", { id }));
    }
    const urls =
      kind === "github" ? await githubCloneUrls(deps, value) : [value];
    // A subdirectory source is cloned somewhere temporary and then reduced to
    // the directory the manifest named.
    const cloneTarget = subPath
      ? path.join(path.dirname(target), `${path.basename(target)}.tmp-clone`)
      : staging;
    try {
      await ensureGitCheckout(deps, urls, cloneTarget, { ref });
      if (subPath) {
        const inner = takeSubdir(cloneTarget, subPath, id);
        fs.cpSync(inner, staging, { recursive: true });
      } else {
        // A directory-listing entry names a whole marketplace repository
        // (the community directory lists repo roots). The clone above is
        // that repo; reduce it to the subdirectory the repo's own
        // marketplace.json names for this plugin, or the loader finds no
        // plugin manifest at the root.
        reduceToDeclaredPluginSubdir(cloneTarget, staging, pluginName);
      }
    } finally {
      if (subPath) {
        fs.rmSync(cloneTarget, { recursive: true, force: true });
      }
    }
    const head = await deps.run("git", ["rev-parse", "HEAD"], {
      cwd: staging,
      env: {},
    });
    if (head.code === 0) gitCommitSha = head.stdout.trim();
  } else {
    const manifestPath = await unpackNpm(deps, value, staging);
    const packageDir = path.dirname(manifestPath);
    if (path.basename(packageDir) === "package") {
      for (const child of fs.readdirSync(packageDir)) {
        fs.renameSync(path.join(packageDir, child), path.join(staging, child));
      }
      fs.rmSync(packageDir, { recursive: true, force: true });
    }
  }

  if (!fs.existsSync(staging)) {
    throw new PluginInstallError(
      t("plugins.sourceMissing", {
        source: value,
        marketplace: marketplaceName,
      }),
    );
  }
  return gitCommitSha;
}

/** Swap a completed staging tree into place and record the installation. */
function commitStagedInstall(options: {
  id: string;
  target: string;
  staging: string;
  backup: string;
  version: string;
  targetExisted: boolean;
  gitCommitSha?: string;
}): void {
  const { id, target, staging, backup, version, targetExisted, gitCommitSha } =
    options;
  // Atomic-ish swap: move the old tree aside, move the new one in, and
  // keep the backup until the registry record is written. Any failure
  // before that restores the previous tree byte for byte.
  fs.mkdirSync(path.dirname(target), { recursive: true });
  fs.rmSync(backup, { recursive: true, force: true });
  if (targetExisted) {
    fs.renameSync(target, backup);
  }
  let swapped = false;
  try {
    fs.renameSync(staging, target);
    swapped = true;
    recordPluginInstallation(id, {
      scope: "user",
      installPath: target,
      version,
      installedAt: new Date().toISOString(),
      gitCommitSha,
    });
  } catch (error) {
    if (swapped) {
      fs.rmSync(target, { recursive: true, force: true });
      swapped = false;
    }
    if (targetExisted && fs.existsSync(backup)) {
      fs.renameSync(backup, target);
    }
    throw error;
  }
  fs.rmSync(backup, { recursive: true, force: true });
}

export async function installPlugin(
  marketplaceName: string,
  pluginName: string,
  deps: MarketplaceDeps,
): Promise<InstalledPlugin> {
  const { installLocation, entry, id, version, target } = loadInstallTarget(
    marketplaceName,
    pluginName,
  );

  const already = loadInstalledPlugins().plugins[id]?.find(
    (candidate) => candidate.installPath === target,
  );
  if (already && fs.existsSync(target)) {
    return {
      id,
      installPath: target,
      version,
      gitCommitSha: already.gitCommitSha,
      reused: true,
    };
  }

  const source = resolveInstallSource(entry.source);
  const targetExisted = fs.existsSync(target);
  // Snapshot this id's records so a failure restores exactly what was
  // there — never every record the id has (an older version included).
  const priorRecords = loadInstalledPlugins().plugins[id]?.map((record) => ({
    ...record,
  }));
  // Build the new tree beside the target and swap it in only once it is
  // complete. Writing straight into an existing target (rm, then copy)
  // destroyed the previous install when the copy failed halfway.
  const staging = `${target}.tmp-install-${process.pid}-${Date.now()}`;
  const backup = `${target}.tmp-backup-${process.pid}-${Date.now()}`;
  let gitCommitSha: string | undefined;
  try {
    fs.rmSync(staging, { recursive: true, force: true });
    gitCommitSha = await stagePluginSource({
      source,
      marketplaceName,
      pluginName,
      id,
      installLocation,
      target,
      staging,
      deps,
    });
    commitStagedInstall({
      id,
      target,
      staging,
      backup,
      version,
      targetExisted,
      gitCommitSha,
    });
  } catch (error) {
    // A failed install leaves the previous state untouched: the staging
    // tree goes, the target was never written in place, and the registry
    // returns to its snapshot (only this attempt's record is undone).
    fs.rmSync(staging, { recursive: true, force: true });
    fs.rmSync(backup, { recursive: true, force: true });
    try {
      restorePluginInstallations(id, priorRecords);
    } catch {
      // The original error is the one the caller needs.
    }
    invalidatePluginCache();
    throw error;
  }

  invalidatePluginCache();
  return {
    id,
    installPath: target,
    version,
    gitCommitSha,
    reused: false,
    targetExisted,
  };
}

export interface InstallPlan {
  id: string;
  /** Every plugin that ended up installed, dependencies first. */
  installed: InstalledPlugin[];
}

/**
 * Installs a plugin after its dependencies. A declaration may name another
 * marketplace, which is only allowed when the declaring marketplace lists that
 * marketplace in allowCrossMarketplaceDependenciesOn; anything else would let
 * one catalogue pull code from an unrelated one.
 */
export async function installPluginWithDependencies(
  marketplaceName: string,
  pluginName: string,
  deps: MarketplaceDeps,
): Promise<InstallPlan> {
  const visited = new Set<string>();
  const visiting = new Set<string>();
  const order: { marketplace: string; name: string; id: string }[] = [];

  const manifestFor = (marketplace: string) => {
    const record = getMarketplaceRecord(marketplace);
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
    return parseMarketplaceManifest(
      JSON.parse(fs.readFileSync(record.installLocation, "utf-8")),
    );
  };

  const visit = (marketplace: string, name: string, path: string[]): void => {
    const id = `${name}@${marketplace}`;
    if (visited.has(id)) return;
    if (visiting.has(id)) {
      throw new PluginInstallError(
        t("plugins.dependencyCycle", { path: [...path, id].join(" -> ") }),
      );
    }
    const manifest = manifestFor(marketplace);
    const entry = manifest.plugins.find((candidate) => candidate.name === name);
    if (!entry) {
      throw new PluginInstallError(
        t("plugins.marketplaceHasNoPlugin", {
          marketplace,
          plugin: name,
        }),
      );
    }
    visiting.add(id);
    for (const reference of entry.dependencies ?? []) {
      const dependency = parseDependency(reference, marketplace);
      if (
        dependency.marketplace !== marketplace &&
        !(manifest.allowCrossMarketplaceDependenciesOn ?? []).includes(
          dependency.marketplace,
        )
      ) {
        throw new PluginInstallError(
          t("plugins.dependencyNotAllowed", {
            id,
            reference,
            marketplace,
            target: dependency.marketplace,
          }),
        );
      }
      visit(dependency.marketplace, dependency.name, [...path, id]);
    }
    visiting.delete(id);
    visited.add(id);
    order.push({ marketplace, name, id });
  };

  visit(marketplaceName, pluginName, []);

  // Snapshot every record before the attempt so rollback restores each
  // id exactly as it was — deleting by id would also erase an older
  // version's record that this attempt never touched.
  const priorById = new Map(
    Object.entries(loadInstalledPlugins().plugins).map(([id, records]) => [
      id,
      records.map((record) => ({ ...record })),
    ]),
  );
  const installed: InstalledPlugin[] = [];
  try {
    for (const step of order) {
      installed.push(await installPlugin(step.marketplace, step.name, deps));
    }
  } catch (error) {
    // Roll back what this attempt newly installed (dependencies first in
    // `installed`, so reverse order unwinds dependents before their deps).
    // Plugins that were already installed (`reused`) are not this attempt's
    // to remove, and a directory that predated the attempt stays.
    for (const entry of [...installed].reverse()) {
      if (entry.reused) continue;
      try {
        restorePluginInstallations(entry.id, priorById.get(entry.id));
      } catch {
        // Keep unwinding the rest; the original error wins.
      }
      if (!entry.targetExisted) {
        // Discovery scans the cache tree, so the record alone is not the
        // install: the files this attempt wrote have to go too.
        fs.rmSync(entry.installPath, { recursive: true, force: true });
      }
    }
    invalidatePluginCache();
    throw error;
  }
  return { id: `${pluginName}@${marketplaceName}`, installed };
}

export function uninstallPlugin(id: string): number {
  const removed = removePluginInstallation(id);
  invalidatePluginCache();
  return removed;
}
