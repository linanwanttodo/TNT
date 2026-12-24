import type * as acp from "@agentclientprotocol/sdk";
import type { ModelConfig } from "@tnt/config-yaml";
import {
  getProjectSettingsPath,
  writeSettingsValue,
} from "core/settings/settingsFiles.js";

import type { PermissionMode } from "core/permissions/types.js";
import {
  getReasoningOverride,
  parseReasoningDepth,
  REASONING_DEPTH_VALUES,
  restoreReasoningOverride,
  setReasoningOverride,
  type ReasoningDepth,
} from "core/session/reasoningOverride.js";

import { invalidParams } from "./errors.js";

/**
 * The permission modes an ACP client may pick, in picker order. The ids are
 * TNT's own `PermissionMode` values: `session/set_mode` and the `mode`
 * config option are two spellings of the same switch, so both read this list.
 */
export const ACP_MODES: Array<{ id: PermissionMode; name: string }> = [
  { id: "default", name: "Manual" },
  { id: "acceptEdits", name: "Accept edits" },
  { id: "plan", name: "Plan" },
  { id: "auto", name: "Auto" },
  { id: "bypassPermissions", name: "Bypass permissions" },
];

export const ACP_MODE_IDS = new Set<PermissionMode>(
  ACP_MODES.map((mode) => mode.id),
);

export function modeState(mode: PermissionMode): acp.SessionModeState {
  const current = ACP_MODE_IDS.has(mode) ? mode : "default";
  return {
    currentModeId: current,
    availableModes: ACP_MODES.map((entry) => ({
      id: entry.id,
      name: entry.name,
    })),
  };
}

/** Validates a mode id from either `session/set_mode` or the config option. */
export function parseModeId(value: unknown): PermissionMode {
  if (typeof value === "string" && ACP_MODE_IDS.has(value as PermissionMode)) {
    return value as PermissionMode;
  }
  throw invalidParams(`Unknown mode: ${String(value)}`);
}

const THOUGHT_LEVEL_NAMES: Record<ReasoningDepth, string> = {
  default: "Default",
  off: "Off",
  low: "Low",
  medium: "Medium",
  high: "High",
  xhigh: "Extra high",
  max: "Max",
};

/**
 * Every depth `/think` accepts, as picker values. `default` leads even though
 * it is not a level of its own: it is the only way back to the model's own
 * setting, and it is the effective value when neither a `/think` choice nor
 * the model config pins a depth, so the select's current value is always one
 * of its options.
 */
export const THOUGHT_LEVEL_OPTIONS: Array<{
  value: ReasoningDepth;
  name: string;
}> = (["default", ...REASONING_DEPTH_VALUES] as ReasoningDepth[]).map(
  (value) => ({ value, name: THOUGHT_LEVEL_NAMES[value] }),
);

const THOUGHT_LEVEL_IDS = new Set<string>(
  THOUGHT_LEVEL_OPTIONS.map((option) => option.value),
);

/**
 * The thought level in effect for the next request, mirroring
 * `effectiveReasoningDepth` in the `/think` handler: a pinned depth wins,
 * `default` (or no pin) falls back to the model's configured effort, a model
 * configured with reasoning off reads as `off`, and a model that configures
 * neither reads as `default` rather than an invented level.
 *
 * Restoring first matters at session creation, before any prompt has run
 * `getDefaultCompletionOptions`: without it a persisted `/think` choice would
 * be invisible to the client until the first turn.
 */
export function effectiveThoughtLevel(
  model?: ModelConfig | null,
): ReasoningDepth {
  restoreReasoningOverride();
  const override = getReasoningOverride();
  if (override && override !== "default") {
    return override;
  }
  const options = model?.defaultCompletionOptions;
  if (options?.reasoning === false) {
    return "off";
  }
  return parseReasoningDepth(options?.reasoningEffort ?? "") ?? "default";
}

/**
 * Pins a thought level the way `/think` does: the live session override the
 * streaming layer reads, plus `reasoningEffort` in the project settings so
 * the choice survives a restart. The settings write goes first so a failed
 * write leaves the live value untouched instead of reporting an error for a
 * change that half-applied.
 */
export function applyThoughtLevel(depth: ReasoningDepth): void {
  writeSettingsValue(getProjectSettingsPath(), "reasoningEffort", depth);
  setReasoningOverride(depth);
}

export interface ConfigOptionModel {
  index: number;
  name: string;
  provider: string;
}

export interface BuildConfigOptionsInput {
  models: ConfigOptionModel[];
  currentModelIndex: number;
  mode: PermissionMode;
  thoughtLevel: ReasoningDepth;
}

/**
 * The session's config options: model, mode and thought level.
 *
 * Model values stay the chat-model index as a string, as they were when model
 * was the only option, so clients built against that keep working. The model
 * option is omitted when no chat model is configured — a select with no
 * options has no valid current value — while mode and thought level are
 * always present: there is no per-model reasoning capability flag to gate the
 * latter on (`defaultCompletionOptions.reasoning: false` is a default the
 * override can lift, and adapters only forward the effort to providers that
 * accept it), so it is offered for every model.
 */
export function buildConfigOptions(
  input: BuildConfigOptionsInput,
): acp.SessionConfigOption[] {
  const options: acp.SessionConfigOption[] = [];

  if (input.models.length > 0) {
    const current = Math.max(0, input.currentModelIndex);
    options.push({
      type: "select",
      id: "model",
      name: "Model",
      category: "model",
      currentValue: String(current),
      options: input.models.map((model) => ({
        value: String(model.index),
        name: `${model.name} (${model.provider})`,
      })),
    });
  }

  options.push(
    {
      type: "select",
      id: "mode",
      name: "Mode",
      category: "mode",
      currentValue: ACP_MODE_IDS.has(input.mode) ? input.mode : "default",
      options: ACP_MODES.map((mode) => ({
        value: mode.id,
        name: mode.name,
      })),
    },
    {
      type: "select",
      id: "thought_level",
      name: "Thought level",
      category: "thought_level",
      currentValue: input.thoughtLevel,
      options: THOUGHT_LEVEL_OPTIONS.map((option) => ({ ...option })),
    },
  );

  return options;
}

export interface ApplyConfigOptionDeps {
  /** How many chat models `switchModel` can address, for range validation. */
  availableModelCount: number;
  switchModel: (index: number) => Promise<void>;
  switchMode: (mode: PermissionMode) => void;
  setThoughtLevel: (depth: ReasoningDepth) => void;
}

/** What an applied option changed, so the caller can notify the client. */
export type AppliedConfigOption =
  | { configId: "model"; modelIndex: number }
  | { configId: "mode"; mode: PermissionMode }
  | { configId: "thought_level"; thoughtLevel: ReasoningDepth };

/**
 * Validates and applies one `session/set_config_option` request. Unknown ids
 * and values outside the advertised options are `invalidParams`, including a
 * model index that is not a plain non-negative integer string in range —
 * `switchModel`'s own range error is a plain `Error`, which would surface to
 * the client as an internal error for what is a bad parameter.
 */
export async function applyConfigOption(
  configId: string,
  value: unknown,
  deps: ApplyConfigOptionDeps,
): Promise<AppliedConfigOption> {
  switch (configId) {
    case "model": {
      if (typeof value !== "string" || !/^\d+$/.test(value)) {
        throw invalidParams(`Invalid model index: ${String(value)}`);
      }
      const index = Number.parseInt(value, 10);
      if (index >= deps.availableModelCount) {
        throw invalidParams(`Invalid model index: ${value}`);
      }
      await deps.switchModel(index);
      return { configId: "model", modelIndex: index };
    }
    case "mode": {
      const mode = parseModeId(value);
      deps.switchMode(mode);
      return { configId: "mode", mode };
    }
    case "thought_level": {
      if (typeof value !== "string" || !THOUGHT_LEVEL_IDS.has(value)) {
        throw invalidParams(`Invalid thought level: ${String(value)}`);
      }
      const thoughtLevel = value as ReasoningDepth;
      deps.setThoughtLevel(thoughtLevel);
      return { configId: "thought_level", thoughtLevel };
    }
    default:
      throw invalidParams(`Unknown config option: ${configId}`);
  }
}
