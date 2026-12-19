/**
 * 行内补全（FIM）设置的纯函数层：与宿主无关，可单测。
 *
 * 选项优先级（低 → 高，后者覆盖前者）：
 *   1. 内置默认值（DEFAULT_AUTOCOMPLETE_OPTS）
 *   2. 配置文件的 tabAutocompleteOptions
 *   3. 宿主设置（如编辑器里的 fim.* 设置，经注入回调传入）
 *   4. 模型自身的 autocompleteOptions
 * 宿主设置未填（null/undefined）时不覆盖下层；任一层出现越界值都会被
 * clamp 到 FIM_LIMITS 范围内，非有限数值直接忽略（视为未设置）。
 */

export interface FimHostSettings {
  /** 指定补全模型 title；空字符串/未设置表示跟随 autocomplete 角色所选模型。 */
  modelTitle?: string | null;
  debounceDelayMs?: number | null;
  maxPromptTokens?: number | null;
  /** 前缀占提示词的比例，0–1。 */
  prefixPercentage?: number | null;
}

/** 宿主与界面之间传递的完整补全设置。 */
export interface FimIdeSettings {
  enabled: boolean;
  modelTitle: string;
  debounceDelayMs: number | null;
  maxPromptTokens: number | null;
  prefixPercentage: number | null;
}

export const FIM_LIMITS = {
  debounceDelayMs: { min: 0, max: 2000 },
  maxPromptTokens: { min: 128, max: 32768 },
  prefixPercentage: { min: 0.05, max: 0.95 },
} as const;

export interface FimNumericOptions {
  debounceDelay?: number;
  maxPromptTokens?: number;
  prefixPercentage?: number;
}

function clampValue(
  value: unknown,
  limits: { min: number; max: number },
  round: boolean,
): number | undefined {
  if (typeof value !== "number" || !Number.isFinite(value)) {
    return undefined;
  }
  const clamped = Math.min(limits.max, Math.max(limits.min, value));
  return round ? Math.round(clamped) : clamped;
}

/** 只保留合法且已 clamp 的宿主数值设置；未设置项不出现在结果里。 */
export function clampFimHostSettings(raw: FimHostSettings | undefined | null): {
  debounceDelayMs?: number;
  maxPromptTokens?: number;
  prefixPercentage?: number;
  modelTitle?: string;
} {
  const result: ReturnType<typeof clampFimHostSettings> = {};

  if (!raw) {
    return result;
  }
  const debounceDelayMs = clampValue(
    raw.debounceDelayMs,
    FIM_LIMITS.debounceDelayMs,
    true,
  );
  if (debounceDelayMs !== undefined) {
    result.debounceDelayMs = debounceDelayMs;
  }
  const maxPromptTokens = clampValue(
    raw.maxPromptTokens,
    FIM_LIMITS.maxPromptTokens,
    true,
  );
  if (maxPromptTokens !== undefined) {
    result.maxPromptTokens = maxPromptTokens;
  }
  const prefixPercentage = clampValue(
    raw.prefixPercentage,
    FIM_LIMITS.prefixPercentage,
    false,
  );
  if (prefixPercentage !== undefined) {
    result.prefixPercentage = prefixPercentage;
  }
  if (typeof raw.modelTitle === "string" && raw.modelTitle.trim()) {
    result.modelTitle = raw.modelTitle.trim();
  }
  return result;
}

/** 把一层数值选项 clamp 后并入累积结果（后层覆盖前层）。 */
function mergeLayer(
  acc: Required<FimNumericOptions>,
  layer: FimNumericOptions | undefined | null,
): void {
  if (!layer) {
    return;
  }
  const debounceDelay = clampValue(
    layer.debounceDelay,
    FIM_LIMITS.debounceDelayMs,
    true,
  );
  if (debounceDelay !== undefined) {
    acc.debounceDelay = debounceDelay;
  }
  const maxPromptTokens = clampValue(
    layer.maxPromptTokens,
    FIM_LIMITS.maxPromptTokens,
    true,
  );
  if (maxPromptTokens !== undefined) {
    acc.maxPromptTokens = maxPromptTokens;
  }
  const prefixPercentage = clampValue(
    layer.prefixPercentage,
    FIM_LIMITS.prefixPercentage,
    false,
  );
  if (prefixPercentage !== undefined) {
    acc.prefixPercentage = prefixPercentage;
  }
}

export interface ResolveFimOptionsInput {
  defaults: Required<FimNumericOptions>;
  configOptions?: FimNumericOptions | null;
  hostSettings?: FimHostSettings | null;
  modelOptions?: FimNumericOptions | null;
}

/**
 * 按文件头注明的优先级解析三个数值选项，结果必定在合法范围内。
 * defaults 本身也过一遍 clamp，避免内置值改坏时越界传播。
 */
export function resolveFimOptions(
  input: ResolveFimOptionsInput,
): Required<FimNumericOptions> {
  const acc: Required<FimNumericOptions> = {
    debounceDelay: 0,
    maxPromptTokens: FIM_LIMITS.maxPromptTokens.min,
    prefixPercentage: FIM_LIMITS.prefixPercentage.min,
  };
  mergeLayer(acc, input.defaults);
  mergeLayer(acc, input.configOptions);
  const host = clampFimHostSettings(input.hostSettings);
  mergeLayer(acc, {
    debounceDelay: host.debounceDelayMs,
    maxPromptTokens: host.maxPromptTokens,
    prefixPercentage: host.prefixPercentage,
  });
  mergeLayer(acc, input.modelOptions);
  return acc;
}

export type FimModelSource = "fim-setting" | "autocomplete-role" | "none";

export interface PickFimModelResult<T> {
  model?: T;
  source: FimModelSource;
  /** 指定了 title 却找不到模型时的明确错误；此时不静默回退到角色模型。 */
  error?: string;
}

export interface PickFimModelInput<T extends { title?: string }> {
  modelTitle?: string | null;
  /** autocomplete 角色下的候选模型，优先在此匹配。 */
  autocompleteModels?: readonly T[] | null;
  /** 全部已配置模型，角色候选里找不到时再在此匹配。 */
  allModels?: readonly T[] | null;
  /** autocomplete 角色当前所选模型，title 为空时使用。 */
  selectedAutocompleteModel?: T | null;
}

/**
 * 选择补全模型：
 * - 设置了 title：先在 autocomplete 角色候选中按 title 匹配，
 *   再在全部模型中匹配；都找不到则返回 error 且不回退。
 * - 未设置 title：使用 autocomplete 角色所选模型；没有则 source 为 none。
 */
export function pickFimModel<T extends { title?: string }>(
  input: PickFimModelInput<T>,
): PickFimModelResult<T> {
  const title =
    typeof input.modelTitle === "string" ? input.modelTitle.trim() : "";
  if (title) {
    const match =
      input.autocompleteModels?.find((m) => m.title === title) ??
      input.allModels?.find((m) => m.title === title);
    if (match) {
      return { model: match, source: "fim-setting" };
    }
    return {
      source: "none",
      error: `补全模型「${title}」未找到：请检查 models.fim 设置，或到模型配置页重新选择。`,
    };
  }
  if (input.selectedAutocompleteModel) {
    return {
      model: input.selectedAutocompleteModel,
      source: "autocomplete-role",
    };
  }
  return { source: "none" };
}
