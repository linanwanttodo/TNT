import type { AgentModelPrefs } from "../../util/localStorage";
import type { AcpConfigOption, AcpSelectOptionItem } from "./acpTypes";

/**
 * Pure state machine + config-option shaping for the three-level selector
 * (kernel -> model -> edit panel).
 *
 * Levels available depend on the session:
 * - Empty, unlocked session: kernel, model, edit (three levels). The kernel
 *   can still change because no message has been sent on it yet.
 * - Session with messages, or kernel locked by the first send: model, edit
 *   (two levels). Each agent keeps its own session format, so the kernel
 *   cannot be swapped mid-conversation.
 */

export type SelectorLevel = "kernel" | "model" | "edit";

export interface SelectorContext {
  historyEmpty: boolean;
  kernelLocked: boolean;
}

export interface SelectorState {
  level: SelectorLevel;
  /** Model value whose Edit panel is open (level === "edit"). */
  editTargetId: string | null;
}

export type SelectorAction =
  | { type: "open" }
  | { type: "back" }
  | { type: "selectKernel" }
  | { type: "openEdit"; targetId: string }
  | { type: "closeEdit" }
  | { type: "lock" };

export function kernelLevelAvailable(ctx: SelectorContext): boolean {
  return ctx.historyEmpty && !ctx.kernelLocked;
}

export function availableLevels(ctx: SelectorContext): SelectorLevel[] {
  return kernelLevelAvailable(ctx)
    ? ["kernel", "model", "edit"]
    : ["model", "edit"];
}

/** Level the popover opens on: kernel first for a fresh session. */
export function initialSelectorState(ctx: SelectorContext): SelectorState {
  return {
    level: kernelLevelAvailable(ctx) ? "kernel" : "model",
    editTargetId: null,
  };
}

export function reduceSelector(
  state: SelectorState,
  action: SelectorAction,
  ctx: SelectorContext,
): SelectorState {
  switch (action.type) {
    case "open":
      return initialSelectorState(ctx);
    case "selectKernel":
      // Picking a kernel always advances to its model list.
      return { level: "model", editTargetId: null };
    case "openEdit":
      return { level: "edit", editTargetId: action.targetId };
    case "closeEdit":
      return { level: "model", editTargetId: null };
    case "back":
      if (state.level === "edit") {
        return { level: "model", editTargetId: null };
      }
      if (state.level === "model" && kernelLevelAvailable(ctx)) {
        return { level: "kernel", editTargetId: null };
      }
      return state;
    case "lock":
      // First message sent: the kernel level disappears for good.
      if (state.level === "kernel") {
        return { level: "model", editTargetId: null };
      }
      return state;
  }
}

/** Clamp a state to what the context allows (e.g. after history fills). */
export function normalizeSelectorState(
  state: SelectorState,
  ctx: SelectorContext,
): SelectorState {
  if (state.level === "kernel" && !kernelLevelAvailable(ctx)) {
    return { level: "model", editTargetId: null };
  }
  return state;
}

// ---------------------------------------------------------------------------
// Config option partitioning (external kernels render dynamically by category)
// ---------------------------------------------------------------------------

export interface PartitionedConfigOptions {
  /** category "model": rendered as the model list. */
  model: Extract<AcpConfigOption, { type: "select" }> | null;
  /** category "mode": rendered by ModeSelect, not in the model popover. */
  mode: Extract<AcpConfigOption, { type: "select" }> | null;
  /** category "model_config": Context section of the Edit panel. */
  context: AcpConfigOption[];
  /** category "thought_level": Effort section of the Edit panel. */
  effort: AcpConfigOption[];
  /**
   * Everything else (speed, booleans, unknown categories): Options section.
   * Unknown categories are kept, never dropped.
   */
  options: AcpConfigOption[];
}

export function partitionConfigOptions(
  configOptions: AcpConfigOption[],
): PartitionedConfigOptions {
  const partitioned: PartitionedConfigOptions = {
    model: null,
    mode: null,
    context: [],
    effort: [],
    options: [],
  };
  for (const option of configOptions) {
    switch (option.category) {
      case "model":
        if (option.type === "select" && !partitioned.model) {
          partitioned.model = option;
        } else {
          partitioned.options.push(option);
        }
        break;
      case "mode":
        if (option.type === "select" && !partitioned.mode) {
          partitioned.mode = option;
        } else {
          partitioned.options.push(option);
        }
        break;
      case "model_config":
        partitioned.context.push(option);
        break;
      case "thought_level":
        partitioned.effort.push(option);
        break;
      default:
        partitioned.options.push(option);
    }
  }
  return partitioned;
}

export interface FlatSelectOption extends AcpSelectOptionItem {
  /** Group heading this item belongs to, when the agent groups options. */
  groupName?: string;
}

export function flattenSelectOptions(
  option: Extract<AcpConfigOption, { type: "select" }>,
): FlatSelectOption[] {
  const flat: FlatSelectOption[] = [];
  for (const entry of option.options) {
    if ("group" in entry) {
      for (const item of entry.options) {
        flat.push({ ...item, groupName: entry.name });
      }
    } else {
      flat.push(entry);
    }
  }
  return flat;
}

export function currentSelectOptionName(
  option: Extract<AcpConfigOption, { type: "select" }> | null,
): string | undefined {
  if (!option) {
    return undefined;
  }
  return (
    flattenSelectOptions(option).find(
      (item) => item.value === option.currentValue,
    )?.name ?? option.currentValue
  );
}

// ---------------------------------------------------------------------------
// Native kernel adapter: existing model config + agentModelConfigs prefs
// shaped as AcpConfigOption[] so both kernels render through one path.
//
// Only controls backed by a real model capability are exposed: reasoning
// depth when the model supports reasoning, and context-window sizes the
// model actually declares. Everything the native engine has no operation
// for stays out of the panel.
// ---------------------------------------------------------------------------

export const NATIVE_EFFORTS = [
  "Low",
  "Medium",
  "High",
  "Extra High",
  "Max",
] as const;

export interface NativeModelOption {
  value: string;
  title: string;
  /** Provider/endpoint tag shown next to the model name. */
  tag?: string;
  disabled?: boolean;
  contextLength?: number;
  /** The model supports a reasoning-depth setting. */
  supportsReasoning?: boolean;
}

/** Favorites are scoped to the backend whose model list reported the model. */
export function favoriteKey(kernelId: string, modelValue: string): string {
  return `${kernelId}::${modelValue}`;
}

/** Stable order: favorites first, everything else keeps its previous order. */
export function favoritesFirst<T>(
  items: T[],
  favorites: string[],
  keyOf: (item: T) => string,
): T[] {
  if (favorites.length === 0) {
    return items;
  }
  const set = new Set(favorites);
  return [
    ...items.filter((item) => set.has(keyOf(item))),
    ...items.filter((item) => !set.has(keyOf(item))),
  ];
}

export function formatContextLength(value?: number): string {
  if (!value || value <= 0) {
    return "";
  }
  if (value >= 1_000_000) {
    return `${Number((value / 1_000_000).toFixed(1))}M`;
  }
  return `${Math.round(value / 1000)}K`;
}

/**
 * Context sizes the model can actually run: the declared window and the
 * smaller standard presets. Never offers a window larger than the model
 * declares.
 */
export function nativeContextPresets(model?: NativeModelOption): string[] {
  const declared = model?.contextLength;
  if (!declared || declared <= 0) {
    return [];
  }
  const values = new Map<string, number>();
  values.set(formatContextLength(declared), declared);
  for (const preset of [100_000, 128_000, 200_000, 500_000, 1_000_000]) {
    if (preset < declared) {
      values.set(formatContextLength(preset), preset);
    }
  }
  return [...values.entries()]
    .sort((a, b) => a[1] - b[1])
    .map(([label]) => label);
}

export function nativeConfigOptions(input: {
  models: NativeModelOption[];
  selectedTitle?: string;
  /** Model the Edit panel is showing; prefs belong to it. */
  panelModel?: NativeModelOption | null;
  prefs: AgentModelPrefs;
}): AcpConfigOption[] {
  const { models, selectedTitle, panelModel, prefs } = input;
  const options: AcpConfigOption[] = [
    {
      type: "select",
      id: "model",
      name: "Model",
      category: "model",
      currentValue: selectedTitle ?? "",
      options: models.map((model) => ({
        value: model.value,
        name: model.title,
        description: model.tag,
      })),
    },
  ];

  const contextValues = nativeContextPresets(panelModel ?? undefined);
  if (contextValues.length > 0) {
    options.push({
      type: "select",
      id: "context",
      name: "Context",
      category: "model_config",
      currentValue:
        prefs.context && contextValues.includes(prefs.context)
          ? prefs.context
          : contextValues[contextValues.length - 1],
      options: contextValues.map((value) => ({ value, name: value })),
    });
  }

  if (panelModel?.supportsReasoning) {
    const effortValues: readonly string[] = NATIVE_EFFORTS;
    options.push({
      type: "select",
      id: "effort",
      name: "Reasoning",
      category: "thought_level",
      currentValue:
        prefs.effort && effortValues.includes(prefs.effort)
          ? prefs.effort
          : "High",
      options: effortValues.map((value) => ({ value, name: value })),
    });
  }

  return options;
}
