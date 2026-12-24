import chalk from "chalk";
import { t } from "core/i18n/index.js";
import { BUILTIN_MARKETPLACE_NAME } from "core/plugins/bundledMarketplace.js";
import {
  ensureDefaultMarketplace,
  loadMarketplaceCatalogs,
  searchCatalogPlugins,
} from "core/plugins/discover.js";
import { runMarketplaceCommand } from "core/plugins/marketplaceCommand.js";
import { createDefaultDeps } from "core/plugins/marketplaceManager.js";
import { loadKnownMarketplaces } from "core/plugins/marketplaceRegistry.js";
import {
  listInstalledPlugins as pluginSnapshot,
  setPluginEnabled,
} from "core/plugins/pluginEnablementActions.js";
import {
  describePluginInstallSource,
  installPluginWithDependencies,
  uninstallPlugin,
} from "core/plugins/pluginInstall.js";

import type { SlashCommandResult } from "../types.js";

/**
 * The outcome of one plugin command, shared by the slash handler and the
 * `tnt plugin` argv subcommand so the two surfaces cannot drift: same
 * resolution, same trust gate, same text. `ok` is what the argv form turns
 * into its exit code.
 */
export interface PluginCommandOutcome {
  output: string;
  ok: boolean;
  openPluginsBrowser?: boolean;
}

export interface PluginCommandOptions {
  /**
   * Interactive confirmation for installs, given the source disclosure.
   * Hosts with a free terminal (the argv subcommand on a TTY) supply it;
   * hosts without one (TUI, headless) leave it out and the install stops
   * at the disclosure until re-run with `--yes`.
   */
  confirm?: (disclosure: string) => Promise<boolean>;
}

function splitPluginReference(reference: string): {
  name: string;
  marketplace?: string;
} {
  const at = reference.lastIndexOf("@");
  if (at <= 0) return { name: reference };
  return { name: reference.slice(0, at), marketplace: reference.slice(at + 1) };
}

/**
 * A bare plugin name is only unambiguous when exactly one marketplace knows it,
 * so anything else asks the user to name the marketplace instead of guessing.
 */
function resolveMarketplace(
  name: string,
  explicit?: string,
): { marketplace?: string; problem?: string } {
  if (explicit) return { marketplace: explicit };
  const registered = Object.keys(loadKnownMarketplaces());
  if (registered.length === 1) return { marketplace: registered[0] };
  if (registered.length === 0) {
    return { problem: t("plugin.needMarketplace") };
  }
  return {
    problem: t("plugin.chooseMarketplace", {
      list: registered.join(", "),
      name,
    }),
  };
}

async function handleInstall(
  reference: string | undefined,
  confirmed: boolean,
  options: PluginCommandOptions,
): Promise<PluginCommandOutcome> {
  if (!reference) {
    return { output: t("plugin.installUsage"), ok: false };
  }
  const { name, marketplace } = splitPluginReference(reference);
  // A bare install with nothing registered auto-adds the official catalogue
  // instead of dead-ending on "add a marketplace first". The bundled
  // marketplace needs neither registration nor network access.
  if (
    marketplace !== BUILTIN_MARKETPLACE_NAME &&
    Object.keys(loadKnownMarketplaces()).length === 0
  ) {
    const ensured = await ensureDefaultMarketplace();
    if (!ensured.registered) {
      return { output: ensured.message, ok: false };
    }
  }
  const resolved = resolveMarketplace(name, marketplace);
  if (!resolved.marketplace) {
    return { output: resolved.problem ?? t("plugin.noMarketplace"), ok: false };
  }
  try {
    // Trust gate: disclose where the code comes from before fetching any of
    // it, and install only on an explicit confirmation (`--yes`, or the
    // host's interactive prompt). Typing the command is not consent to run
    // whatever a marketplace entry points at.
    const source = describePluginInstallSource(resolved.marketplace, name);
    const disclosure = [
      t("plugin.installSource", {
        id: source.id,
        marketplace: source.marketplace,
        marketplaceSource: source.marketplaceSource,
        pluginSource: source.pluginSource,
      }),
      // Every transitive dependency with its own marketplace/source:
      // confirming the top plugin must not silently consent to code
      // from another catalogue.
      ...source.dependencySources.map((dependency) =>
        t("plugin.dependencySource", {
          id: dependency.id,
          marketplace: dependency.marketplace,
          marketplaceSource: dependency.marketplaceSource,
          pluginSource: dependency.pluginSource,
          cross: dependency.crossMarketplace
            ? t("plugin.dependencyCrossMarketplace")
            : "",
        }),
      ),
    ].join("\n");
    if (!confirmed) {
      if (!options.confirm) {
        return {
          output: `${disclosure}\n${t("plugin.installConfirmHint", { reference })}`,
          ok: false,
        };
      }
      if (!(await options.confirm(disclosure))) {
        return { output: t("plugin.installDeclined"), ok: false };
      }
    }
    const plan = await installPluginWithDependencies(
      resolved.marketplace,
      name,
      createDefaultDeps(),
    );
    const installed = plan.installed[plan.installed.length - 1];
    const sha = installed.gitCommitSha
      ? ` at ${installed.gitCommitSha.slice(0, 8)}`
      : "";
    const lines = [
      disclosure,
      `${installed.reused ? t("plugin.alreadyInstalled", { id: installed.id, version: installed.version }) : t("plugin.installed", { id: installed.id, version: installed.version })}${sha}`,
      `  ${installed.installPath}`,
    ];
    const dependencies = plan.installed.slice(0, -1);
    if (dependencies.length > 0) {
      lines.push(
        t("plugin.dependenciesInstalled", {
          list: dependencies.map((entry) => entry.id).join(", "),
        }),
      );
    }
    return { output: lines.join("\n"), ok: true };
  } catch (error) {
    return {
      output: t("plugin.installFailed", {
        reference,
        message: (error as Error).message,
      }),
      ok: false,
    };
  }
}

function handleUninstall(reference: string | undefined): PluginCommandOutcome {
  if (!reference) {
    return { output: t("plugin.uninstallUsage"), ok: false };
  }
  const { name, marketplace } = splitPluginReference(reference);
  const resolved = resolveMarketplace(name, marketplace);
  if (!resolved.marketplace) {
    return { output: resolved.problem ?? t("plugin.noMarketplace"), ok: false };
  }
  const id = `${name}@${resolved.marketplace}`;
  const removed = uninstallPlugin(id);
  return {
    output: removed
      ? t("plugin.uninstallDone", { id })
      : t("plugin.uninstallMissing", { id }),
    ok: removed > 0,
  };
}

function handleSetEnabled(
  reference: string | undefined,
  enabled: boolean,
): PluginCommandOutcome {
  if (!reference) {
    return {
      output: t(enabled ? "plugin.enableUsage" : "plugin.disableUsage"),
      ok: false,
    };
  }
  try {
    const snapshot = setPluginEnabled(reference, enabled);
    const plugin = snapshot.plugins.find(
      (entry) => entry.name === reference || entry.id === reference,
    );
    return {
      output: t(enabled ? "plugin.enabledDone" : "plugin.disabledDone", {
        name: plugin?.id ?? reference,
      }),
      ok: true,
    };
  } catch (error) {
    return {
      output: t("plugin.enableFailed", {
        name: reference,
        message: (error as Error).message,
      }),
      ok: false,
    };
  }
}

/** `/plugins search <keyword>`: keyword filter over every registered catalog. */
async function handleSearch(
  keyword: string | undefined,
): Promise<PluginCommandOutcome> {
  const ensured = await ensureDefaultMarketplace();
  const notes = ensured.registered ? [chalk.dim(ensured.message)] : [];
  const matches = searchCatalogPlugins(
    loadMarketplaceCatalogs(),
    keyword ?? "",
  );
  if (matches.length === 0) {
    return {
      output: [...notes, t("plugin.searchNoMatches")].join("\n"),
      ok: true,
    };
  }
  const lines = matches.slice(0, 30).map((match) => {
    const category = match.plugin.category ? ` [${match.plugin.category}]` : "";
    return `  ${chalk.cyan(match.plugin.name)}${chalk.dim(`@${match.marketplace}`)}${category} - ${match.plugin.description ?? ""}`;
  });
  const more =
    matches.length > 30 ? chalk.dim(`\n${t("plugin.searchTruncated")}`) : "";
  return {
    output:
      [
        ...notes,
        t("plugin.searchHeader", { count: matches.length }),
        ...lines,
      ].join("\n") + more,
    ok: true,
  };
}

/**
 * The installed-plugin listing, as text. Both the terminal (which opens the
 * plugin browser) and a surface without one (headless, `tnt serve`'s message
 * route) read this, so the two never disagree about what is installed.
 * Disabled plugins are listed with their state: hiding them would make
 * `/plugins enable` undiscoverable exactly when it is needed.
 */
function listInstalledPlugins(): PluginCommandOutcome {
  const installed = pluginSnapshot().plugins;
  const marketplaces = Object.keys(loadKnownMarketplaces()).length;

  if (installed.length === 0) {
    const lines = [
      t("plugin.none"),
      t("plugin.addMarketplaceHint"),
      t("plugin.installHint"),
      t("plugin.placeHint"),
    ];
    if (marketplaces > 0) {
      lines.push(t("plugin.marketplacesRegistered", { count: marketplaces }));
    }
    return { output: chalk.dim(lines.join("\n")), ok: true };
  }

  const lines = installed.map((plugin) => {
    const note = plugin.id === plugin.name ? "" : ` (${plugin.id})`;
    const desc = plugin.description ? ` - ${plugin.description}` : "";
    const state = plugin.enabled
      ? chalk.green(t("plugin.stateEnabled"))
      : chalk.yellow(t("plugin.stateDisabled"));
    return `  ${chalk.cyan(plugin.name)}${chalk.dim(note)} [${state}]${desc}`;
  });

  return {
    output: [
      chalk.bold(t("plugin.installedHeader", { count: installed.length })),
      "",
      ...lines,
      "",
      chalk.dim(t("plugin.marketplacesRegistered", { count: marketplaces })),
      "",
      chalk.dim(t("plugin.usageHint")),
    ].join("\n"),
    ok: true,
  };
}

/**
 * One plugin command, whichever surface asked. The slash handler and
 * `tnt plugin …` both land here; `--yes`/`-y` anywhere in the arguments is
 * the explicit install confirmation.
 */
export async function runPluginCommand(
  args: string[] = [],
  options: PluginCommandOptions = {},
): Promise<PluginCommandOutcome> {
  const confirmed = args.includes("--yes") || args.includes("-y");
  const rest = args.filter((arg) => arg !== "--yes" && arg !== "-y");

  if (rest[0] === "marketplace") {
    const result = await runMarketplaceCommand(rest.slice(1));
    return { output: result.output, ok: true };
  }
  if (rest[0] === "install") {
    return await handleInstall(rest[1], confirmed, options);
  }
  if (rest[0] === "uninstall") {
    return handleUninstall(rest[1]);
  }
  if (rest[0] === "enable") {
    return handleSetEnabled(rest[1], true);
  }
  if (rest[0] === "disable") {
    return handleSetEnabled(rest[1], false);
  }
  if (rest[0] === "search") {
    return await handleSearch(rest.slice(1).join(" "));
  }
  if (rest[0] === "list") {
    return listInstalledPlugins();
  }

  // No recognized subcommand opens the browser, the way the reference client
  // treats a bare /plugin; text mode stays reachable through the subcommands.
  // The text listing is what a surface without a browser gets, so the result
  // carries both: the terminal opens the screen, a headless run prints it.
  if (rest.length === 0) {
    return { ...listInstalledPlugins(), openPluginsBrowser: true };
  }

  // An unrecognized subcommand prints the listing rather than failing: the
  // reference client treats a bare invocation as "show me the plugins".
  return listInstalledPlugins();
}

export async function handlePlugins(
  args: string[] = [],
): Promise<SlashCommandResult> {
  const outcome = await runPluginCommand(args);
  return {
    output: outcome.output,
    ...(outcome.openPluginsBrowser ? { openPluginsBrowser: true } : {}),
  };
}
