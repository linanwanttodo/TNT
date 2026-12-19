import { describe, expect, it } from "vitest";

import {
  clampFimHostSettings,
  pickFimModel,
  resolveFimOptions,
} from "./fimSettings.js";

const defaults = {
  debounceDelay: 350,
  maxPromptTokens: 1024,
  prefixPercentage: 0.3,
};

describe("clampFimHostSettings", () => {
  it("clamps out-of-range values and rounds integer fields", () => {
    expect(
      clampFimHostSettings({
        debounceDelayMs: 99999.6,
        maxPromptTokens: 10,
        prefixPercentage: 1.5,
      }),
    ).toEqual({
      debounceDelayMs: 2000,
      maxPromptTokens: 128,
      prefixPercentage: 0.95,
    });
    expect(
      clampFimHostSettings({
        debounceDelayMs: -50,
        maxPromptTokens: 999999,
        prefixPercentage: 0,
      }),
    ).toEqual({
      debounceDelayMs: 0,
      maxPromptTokens: 32768,
      prefixPercentage: 0.05,
    });
  });

  it("drops unset and non-finite values instead of overriding lower layers", () => {
    expect(
      clampFimHostSettings({
        debounceDelayMs: null,
        maxPromptTokens: Number.NaN,
        prefixPercentage: Number.POSITIVE_INFINITY,
        modelTitle: "  ",
      }),
    ).toEqual({});
    expect(clampFimHostSettings(undefined)).toEqual({});
    expect(clampFimHostSettings({ modelTitle: " fim-a " })).toEqual({
      modelTitle: "fim-a",
    });
  });
});

describe("resolveFimOptions priority", () => {
  it("defaults < config < host < model options", () => {
    const resolved = resolveFimOptions({
      defaults,
      configOptions: {
        debounceDelay: 500,
        maxPromptTokens: 2048,
        prefixPercentage: 0.4,
      },
      hostSettings: {
        debounceDelayMs: 120,
        maxPromptTokens: 4096,
        // prefixPercentage 未设置，应保留 config 层的值
      },
      modelOptions: { debounceDelay: 80 },
    });
    expect(resolved).toEqual({
      debounceDelay: 80, // 模型自身最高
      maxPromptTokens: 4096, // 宿主高于 config
      prefixPercentage: 0.4, // 宿主未设置时用 config
    });
  });

  it("falls back layer by layer and clamps every layer", () => {
    expect(resolveFimOptions({ defaults })).toEqual(defaults);
    expect(
      resolveFimOptions({
        defaults,
        configOptions: { debounceDelay: 100000 },
        modelOptions: { maxPromptTokens: 1, prefixPercentage: 2 },
      }),
    ).toEqual({
      debounceDelay: 2000,
      maxPromptTokens: 128,
      prefixPercentage: 0.95,
    });
  });
});

describe("pickFimModel", () => {
  const roleModel = { title: "role-model" };
  const otherModel = { title: "other-model" };
  const selected = { title: "selected-model" };

  it("prefers the autocomplete role candidates over all models", () => {
    const roleCopy = { title: "dup" };
    const allCopy = { title: "dup" };
    const result = pickFimModel({
      modelTitle: "dup",
      autocompleteModels: [roleCopy],
      allModels: [allCopy],
      selectedAutocompleteModel: selected,
    });
    expect(result).toEqual({ model: roleCopy, source: "fim-setting" });
  });

  it("matches in all models when the role candidates miss", () => {
    const result = pickFimModel({
      modelTitle: "other-model",
      autocompleteModels: [roleModel],
      allModels: [roleModel, otherModel],
      selectedAutocompleteModel: selected,
    });
    expect(result).toEqual({ model: otherModel, source: "fim-setting" });
  });

  it("errors explicitly without silent fallback when the title is unknown", () => {
    const result = pickFimModel({
      modelTitle: "missing-model",
      autocompleteModels: [roleModel],
      allModels: [otherModel],
      selectedAutocompleteModel: selected,
    });
    expect(result.model).toBeUndefined();
    expect(result.source).toBe("none");
    expect(result.error).toContain("missing-model");
  });

  it("uses the selected autocomplete model when no title is set", () => {
    expect(
      pickFimModel({
        modelTitle: "",
        autocompleteModels: [roleModel],
        selectedAutocompleteModel: selected,
      }),
    ).toEqual({ model: selected, source: "autocomplete-role" });
    expect(pickFimModel({ modelTitle: null })).toEqual({ source: "none" });
  });
});
