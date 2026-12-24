import { describe, expect, it } from "vitest";
import type { AcpConfigOption } from "./acpTypes";
import {
  availableLevels,
  currentSelectOptionName,
  favoriteKey,
  favoritesFirst,
  flattenSelectOptions,
  formatModelPrice,
  formatUsdPerMTok,
  initialSelectorState,
  kernelLevelAvailable,
  nativeConfigOptions,
  normalizeSelectorState,
  partitionConfigOptions,
  reduceSelector,
} from "./selectorState";

const empty = { historyEmpty: true, kernelLocked: false };
const withHistory = { historyEmpty: false, kernelLocked: true };
const lockedEmpty = { historyEmpty: true, kernelLocked: true };

describe("selector levels", () => {
  it("empty unlocked session has three levels starting at kernel", () => {
    expect(availableLevels(empty)).toEqual(["kernel", "model", "edit"]);
    expect(initialSelectorState(empty).level).toBe("kernel");
    expect(kernelLevelAvailable(empty)).toBe(true);
  });

  it("session with messages has two levels, no kernel", () => {
    expect(availableLevels(withHistory)).toEqual(["model", "edit"]);
    expect(initialSelectorState(withHistory).level).toBe("model");
  });

  it("locked kernel hides the kernel level even before history renders", () => {
    expect(kernelLevelAvailable(lockedEmpty)).toBe(false);
    expect(initialSelectorState(lockedEmpty).level).toBe("model");
  });

  it("walks kernel -> model -> edit and back", () => {
    let state = initialSelectorState(empty);
    state = reduceSelector(state, { type: "selectKernel" }, empty);
    expect(state.level).toBe("model");
    state = reduceSelector(
      state,
      { type: "openEdit", targetId: "sonnet" },
      empty,
    );
    expect(state).toEqual({ level: "edit", editTargetId: "sonnet" });
    state = reduceSelector(state, { type: "back" }, empty);
    expect(state.level).toBe("model");
    state = reduceSelector(state, { type: "back" }, empty);
    expect(state.level).toBe("kernel");
  });

  it("back from model stays put when kernel level is unavailable", () => {
    const state = { level: "model" as const, editTargetId: null };
    expect(reduceSelector(state, { type: "back" }, withHistory)).toBe(state);
  });

  it("lock drops the kernel level; normalize clamps stale state", () => {
    const kernel = { level: "kernel" as const, editTargetId: null };
    expect(reduceSelector(kernel, { type: "lock" }, withHistory).level).toBe(
      "model",
    );
    expect(normalizeSelectorState(kernel, withHistory).level).toBe("model");
    expect(normalizeSelectorState(kernel, empty)).toBe(kernel);
  });
});

const externalOptions: AcpConfigOption[] = [
  {
    type: "select",
    id: "model",
    name: "Model",
    category: "model",
    currentValue: "sonnet",
    options: [
      {
        group: "claude",
        name: "Claude",
        options: [
          { value: "opus", name: "Opus" },
          { value: "sonnet", name: "Sonnet" },
        ],
      },
      { value: "haiku", name: "Haiku" },
    ],
  },
  {
    type: "select",
    id: "mode",
    name: "Mode",
    category: "mode",
    currentValue: "plan",
    options: [{ value: "plan", name: "Plan" }],
  },
  {
    type: "select",
    id: "ctx",
    name: "Context",
    category: "model_config",
    currentValue: "200K",
    options: [{ value: "200K", name: "200K" }],
  },
  {
    type: "select",
    id: "effort",
    name: "Effort",
    category: "thought_level",
    currentValue: "high",
    options: [{ value: "high", name: "High" }],
  },
  {
    type: "boolean",
    id: "fast",
    name: "Fast",
    category: "speed",
    currentValue: true,
  },
  {
    type: "select",
    id: "weird",
    name: "Weird",
    category: "vendor_custom",
    currentValue: "a",
    options: [{ value: "a", name: "A" }],
  },
  { type: "boolean", id: "uncategorized", name: "Plain", currentValue: false },
];

describe("partitionConfigOptions", () => {
  it("routes categories and keeps unknown ones in Options", () => {
    const parts = partitionConfigOptions(externalOptions);
    expect(parts.model?.id).toBe("model");
    expect(parts.mode?.id).toBe("mode");
    expect(parts.context.map((o) => o.id)).toEqual(["ctx"]);
    expect(parts.effort.map((o) => o.id)).toEqual(["effort"]);
    expect(parts.options.map((o) => o.id)).toEqual([
      "fast",
      "weird",
      "uncategorized",
    ]);
  });

  it("flattens grouped options with group names", () => {
    const parts = partitionConfigOptions(externalOptions);
    const flat = flattenSelectOptions(parts.model!);
    expect(flat).toEqual([
      { value: "opus", name: "Opus", groupName: "Claude" },
      { value: "sonnet", name: "Sonnet", groupName: "Claude" },
      { value: "haiku", name: "Haiku" },
    ]);
    expect(currentSelectOptionName(parts.model)).toBe("Sonnet");
  });
});

describe("nativeConfigOptions", () => {
  it("adapts models + prefs into the unified shape", () => {
    const options = nativeConfigOptions({
      models: [
        {
          value: "deepseek-flash",
          title: "deepseek-flash",
          tag: "API.DEEPSEEK.COM",
          contextLength: 500_000,
        },
      ],
      selectedTitle: "deepseek-flash",
      panelModel: {
        value: "deepseek-flash",
        title: "deepseek-flash",
        contextLength: 500_000,
      },
      prefs: { context: "128K", effort: "Max", fast: true, maxMode: true },
    });
    const parts = partitionConfigOptions(options);
    expect(parts.model?.currentValue).toBe("deepseek-flash");
    expect(parts.context[0]).toMatchObject({ currentValue: "128K" });
    expect(parts.effort[0]).toMatchObject({ currentValue: "Max" });
    expect(parts.options).toEqual([
      expect.objectContaining({ id: "fast", currentValue: true }),
      expect.objectContaining({ id: "maxMode", currentValue: true }),
    ]);
    // 128K preset survives for a 500K model.
    const context = parts.context[0];
    if (context.type === "select") {
      expect(flattenSelectOptions(context).map((o) => o.value)).toContain(
        "128K",
      );
    }
  });
});

describe("price and favorite helpers", () => {
  it("formats per-million prices compactly", () => {
    expect(formatUsdPerMTok(3)).toBe("$3");
    expect(formatUsdPerMTok(0.15)).toBe("$0.15");
    expect(formatUsdPerMTok(12.5)).toBe("$12.5");
    expect(formatModelPrice({ input: 3, output: 15 })).toBe("$3 / $15");
  });

  it("scopes favorite keys to the backend and moves favorites first", () => {
    expect(favoriteKey("claude-code", "sonnet")).toBe("claude-code::sonnet");
    const items = ["alpha", "beta", "gamma"];
    expect(
      favoritesFirst(items, [favoriteKey("tnt", "gamma")], (item) =>
        favoriteKey("tnt", item),
      ),
    ).toEqual(["gamma", "alpha", "beta"]);
    expect(favoritesFirst(items, [], (item) => item)).toEqual(items);
  });

  it("labels the native details controls as Reasoning and Fast mode", () => {
    const parts = partitionConfigOptions(
      nativeConfigOptions({
        models: [],
        prefs: {},
      }),
    );
    expect(parts.effort[0]).toMatchObject({ name: "Reasoning" });
    expect(parts.options[0]).toMatchObject({ id: "fast", name: "Fast mode" });
  });
});
