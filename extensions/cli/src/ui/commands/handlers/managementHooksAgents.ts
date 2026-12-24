import {
  DISABLED_HOOKS_KEY,
  hookIdentity,
  loadDisabledHookIdentities,
} from "core/hooks/hookConfig.js";
import { HOOK_EVENT_NAMES, type HookHandler } from "core/hooks/types.js";
import { t } from "core/i18n/index.js";
import { loadAllPlugins } from "core/plugins/loader.js";
import {
  getEffectiveSettingsFilePaths,
  getUserSettingsPath,
  readSettingsFile,
  writeSettingsValue,
} from "core/settings/settingsFiles.js";
import { BUILT_IN_AGENTS } from "core/subagent/builtInAgents.js";

import {
  isSubagentEnabled,
  subagentStateKey,
} from "../../../subagent/agentState.js";
import {
  loadMarkdownAgents,
  markdownAgentIsEnabled,
} from "../../../subagent/markdownAgents.js";
import type { SlashCommandResult } from "../types.js";

import { cwdOf, layerLabel, type ManagementDeps } from "./managementHelpers.js";

// ---------------------------------------------------------------------------
// /hooks
// ---------------------------------------------------------------------------

export interface ListedHook {
  event: string;
  matcher?: string;
  handler: HookHandler;
  source: string;
  identity: string;
  disabled: boolean;
  /** The declaration itself carries `enabled: false`. */
  declaredOff: boolean;
}

function hookTarget(handler: HookHandler): string {
  return handler.type === "command"
    ? handler.command
    : handler.type === "http"
      ? handler.url
      : handler.prompt;
}

/** Every hook the loader would merge, in load order, with its source. */
export function listHooks(deps: ManagementDeps = {}): ListedHook[] {
  const cwd = cwdOf(deps);
  const disabledIdentities = loadDisabledHookIdentities(cwd, deps.homeDir);
  const listed: ListedHook[] = [];
  const collect = (
    hooks: Record<string, unknown> | undefined,
    source: string,
  ) => {
    if (!hooks) return;
    const events = [
      ...HOOK_EVENT_NAMES.filter((event) => event in hooks),
      ...Object.keys(hooks).filter(
        (event) => !(HOOK_EVENT_NAMES as readonly string[]).includes(event),
      ),
    ];
    for (const event of events) {
      const groups = hooks[event];
      if (!Array.isArray(groups)) continue;
      for (const group of groups) {
        const matcher =
          typeof group?.matcher === "string" ? group.matcher : undefined;
        const handlers = Array.isArray(group?.hooks) ? group.hooks : [];
        for (const handler of handlers) {
          if (!handler || typeof handler !== "object") continue;
          const identity = hookIdentity(event, matcher, handler as HookHandler);
          listed.push({
            event,
            matcher,
            handler: handler as HookHandler,
            source,
            identity,
            disabled: disabledIdentities.has(identity),
            declaredOff: (handler as HookHandler).enabled === false,
          });
        }
      }
    }
  };

  for (const file of getEffectiveSettingsFilePaths(cwd, deps.homeDir)) {
    const settings = readSettingsFile(file);
    collect(
      settings?.hooks as Record<string, unknown> | undefined,
      `${layerLabel(file, cwd)}: ${file}`,
    );
  }
  try {
    collect(loadAllPlugins().hooks.config as Record<string, unknown>, "plugin");
  } catch {
    // A broken plugin tree must not take the listing down with it.
  }
  return listed;
}

export function handleHooks(
  args: string[] = [],
  deps: ManagementDeps = {},
): SlashCommandResult {
  const sub = (args[0] ?? "list").trim().toLowerCase();
  const hooks = listHooks(deps);

  if (sub === "enable" || sub === "disable") {
    const index = Number.parseInt(args[1] ?? "", 10);
    const hook =
      Number.isInteger(index) && index >= 1 ? hooks[index - 1] : undefined;
    if (!hook) {
      return {
        output: t("hooks.toggleUsage", { sub }),
        localOnly: true,
      };
    }
    if (sub === "enable" && hook.declaredOff && !hook.disabled) {
      return {
        output: t("hooks.declaredOff", { index, source: hook.source }),
        localOnly: true,
      };
    }
    const file = getUserSettingsPath(deps.homeDir);
    const settings = readSettingsFile(file) ?? {};
    const current = Array.isArray(settings[DISABLED_HOOKS_KEY])
      ? (settings[DISABLED_HOOKS_KEY] as string[])
      : [];
    const next =
      sub === "disable"
        ? [...new Set([...current, hook.identity])]
        : current.filter((entry) => entry !== hook.identity);
    writeSettingsValue(file, DISABLED_HOOKS_KEY, next);
    return {
      output: t("hooks.toggled", {
        action:
          sub === "disable"
            ? t("hooks.action.disabled")
            : t("hooks.action.enabled"),
        index,
        event: hook.event,
        target: hookTarget(hook.handler),
      }),
      localOnly: true,
    };
  }

  if (hooks.length === 0) {
    return {
      output: t("hooks.none"),
      localOnly: true,
    };
  }
  const lines = hooks.map((hook, index) => {
    const state =
      hook.disabled || hook.declaredOff
        ? t("hooks.state.disabled")
        : t("hooks.state.enabled");
    const matcher = hook.matcher ? ` [${hook.matcher}]` : "";
    return t("hooks.row", {
      index: index + 1,
      event: hook.event,
      matcher,
      type: hook.handler.type,
      target: hookTarget(hook.handler),
      state,
      source: hook.source,
    });
  });
  return {
    output: [t("cmd.hooks.list"), ...lines, t("hooks.toggleHint")].join("\n"),
    localOnly: true,
  };
}

// ---------------------------------------------------------------------------
// /agents
// ---------------------------------------------------------------------------

export function handleAgents(
  _args: string[] = [],
  deps: ManagementDeps = {},
): SlashCommandResult {
  const cwd = cwdOf(deps);
  const lines: string[] = [t("agents.title")];

  for (const agent of BUILT_IN_AGENTS) {
    const enabled = isSubagentEnabled(subagentStateKey("builtin", agent.name));
    lines.push(
      t("agents.builtin", {
        name: agent.name,
        disabled: enabled ? "" : t("agents.disabled"),
        description: agent.description,
      }),
    );
  }
  for (const agent of loadMarkdownAgents(cwd, deps.homeDir)) {
    const enabled = markdownAgentIsEnabled(agent);
    lines.push(
      t("agents.markdown", {
        name: agent.name,
        scope: agent.scope,
        disabled: enabled ? "" : t("agents.disabled"),
        description: agent.description,
        path: agent.path,
      }),
    );
  }
  try {
    for (const agent of loadAllPlugins().agents) {
      lines.push(
        t("agents.plugin", {
          name: agent.name,
          description: agent.description ?? "",
        }),
      );
    }
  } catch {
    // Plugin agents are one source of three; a broken tree keeps the rest.
  }
  return { output: lines.join("\n"), localOnly: true };
}
