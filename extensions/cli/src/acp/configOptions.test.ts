import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import {
  getReasoningOverride,
  setReasoningOverride,
} from "core/session/reasoningOverride.js";

const writeSettingsValue = vi.fn();
vi.mock("core/settings/settingsFiles.js", () => ({
  getProjectSettingsPath: () => "/tmp/project/.tnt/settings.json",
  writeSettingsValue: (...args: unknown[]) => writeSettingsValue(...args),
  // No persisted `/think` choice: the restore in effectiveThoughtLevel must
  // not pin a depth the test did not choose.
  readSettingsString: () => undefined,
}));

import {
  applyConfigOption,
  applyThoughtLevel,
  buildConfigOptions,
  effectiveThoughtLevel,
  modeState,
  type ApplyConfigOptionDeps,
} from "./configOptions.js";

const models = [
  { index: 0, name: "alpha", provider: "openai" },
  { index: 1, name: "beta", provider: "anthropic" },
];

function deps(
  overrides: Partial<ApplyConfigOptionDeps> = {},
): ApplyConfigOptionDeps {
  return {
    availableModelCount: models.length,
    switchModel: vi.fn(async () => {}),
    switchMode: vi.fn(),
    setThoughtLevel: vi.fn(),
    ...overrides,
  };
}

describe("ACP config options", () => {
  beforeEach(() => {
    setReasoningOverride(null);
    writeSettingsValue.mockClear();
  });

  afterEach(() => {
    setReasoningOverride(null);
  });

  it("returns model, mode and thought_level with their current values", () => {
    const options = buildConfigOptions({
      models,
      currentModelIndex: 1,
      mode: "plan",
      thoughtLevel: "high",
    });

    expect(options.map((option) => option.id)).toEqual([
      "model",
      "mode",
      "thought_level",
    ]);
    expect(options.map((option) => option.category)).toEqual([
      "model",
      "mode",
      "thought_level",
    ]);
    // Model values stay the chat-model index, as before mode and thought
    // level joined the list.
    expect(options[0]).toMatchObject({
      type: "select",
      currentValue: "1",
      options: [
        { value: "0", name: "alpha (openai)" },
        { value: "1", name: "beta (anthropic)" },
      ],
    });
    expect(options[1]).toMatchObject({ type: "select", currentValue: "plan" });
    expect(
      options[1].type === "select" &&
        options[1].options.map((option) => "value" in option && option.value),
    ).toEqual(["default", "acceptEdits", "plan", "auto", "bypassPermissions"]);
    expect(options[2]).toMatchObject({
      type: "select",
      currentValue: "high",
    });
    expect(
      options[2].type === "select" &&
        options[2].options.map((option) => "value" in option && option.value),
    ).toEqual(["default", "off", "low", "medium", "high", "xhigh", "max"]);
  });

  it("keeps mode and thought_level when no chat model is configured", () => {
    const options = buildConfigOptions({
      models: [],
      currentModelIndex: -1,
      mode: "auto",
      thoughtLevel: "default",
    });

    expect(options.map((option) => option.id)).toEqual([
      "mode",
      "thought_level",
    ]);
    expect(options[0]).toMatchObject({ currentValue: "auto" });
    expect(options[1]).toMatchObject({ currentValue: "default" });
  });

  it("falls back to the default mode for an unknown current mode", () => {
    const options = buildConfigOptions({
      models,
      currentModelIndex: -1,
      mode: "yolo" as never,
      thoughtLevel: "low",
    });

    expect(options[0]).toMatchObject({ currentValue: "0" });
    expect(options[1]).toMatchObject({ currentValue: "default" });
    expect(modeState("yolo" as never).currentModeId).toBe("default");
  });

  it("reports the thought level in effect, like /think does", () => {
    const model = (defaultCompletionOptions: object) =>
      ({ defaultCompletionOptions }) as never;

    expect(effectiveThoughtLevel(model({ reasoningEffort: "medium" }))).toBe(
      "medium",
    );
    expect(effectiveThoughtLevel(model({ reasoning: false }))).toBe("off");
    expect(effectiveThoughtLevel(model({}))).toBe("default");
    expect(effectiveThoughtLevel(null)).toBe("default");

    setReasoningOverride("xhigh");
    expect(effectiveThoughtLevel(model({ reasoningEffort: "medium" }))).toBe(
      "xhigh",
    );

    setReasoningOverride("off");
    expect(effectiveThoughtLevel(model({ reasoningEffort: "medium" }))).toBe(
      "off",
    );

    // `default` is a pin back to the model's own setting, so the level in
    // effect is the model's again.
    setReasoningOverride("default");
    expect(effectiveThoughtLevel(model({ reasoningEffort: "medium" }))).toBe(
      "medium",
    );
    expect(effectiveThoughtLevel(model({}))).toBe("default");
  });

  it("pins a thought level live and in project settings, like /think", () => {
    applyThoughtLevel("low");

    expect(getReasoningOverride()).toBe("low");
    expect(writeSettingsValue).toHaveBeenCalledWith(
      "/tmp/project/.tnt/settings.json",
      "reasoningEffort",
      "low",
    );
  });

  it("applies a model, mode and thought_level change", async () => {
    const applied = deps();

    await expect(applyConfigOption("model", "1", applied)).resolves.toEqual({
      configId: "model",
      modelIndex: 1,
    });
    expect(applied.switchModel).toHaveBeenCalledWith(1);

    await expect(
      applyConfigOption("mode", "acceptEdits", applied),
    ).resolves.toEqual({ configId: "mode", mode: "acceptEdits" });
    expect(applied.switchMode).toHaveBeenCalledWith("acceptEdits");

    await expect(
      applyConfigOption("thought_level", "max", applied),
    ).resolves.toEqual({ configId: "thought_level", thoughtLevel: "max" });
    expect(applied.setThoughtLevel).toHaveBeenCalledWith("max");
  });

  it("applies thought_level through the real /think persistence path", async () => {
    await applyConfigOption(
      "thought_level",
      "high",
      deps({ setThoughtLevel: applyThoughtLevel }),
    );

    expect(getReasoningOverride()).toBe("high");
    expect(writeSettingsValue).toHaveBeenCalledWith(
      "/tmp/project/.tnt/settings.json",
      "reasoningEffort",
      "high",
    );
    expect(
      effectiveThoughtLevel({
        defaultCompletionOptions: { reasoningEffort: "medium" },
      } as never),
    ).toBe("high");
  });

  it("rejects unknown ids and values as invalidParams", async () => {
    const applied = deps();
    const invalid: Array<[string, unknown]> = [
      ["temperature", "1"],
      ["model", "2"],
      ["model", "-1"],
      ["model", "1abc"],
      ["model", ""],
      ["model", true],
      ["mode", "yolo"],
      ["mode", true],
      ["thought_level", "super"],
      ["thought_level", "HIGH"],
      ["thought_level", true],
    ];

    for (const [configId, value] of invalid) {
      await expect(
        applyConfigOption(configId, value, applied),
      ).rejects.toMatchObject({ code: -32602 });
    }
    expect(applied.switchModel).not.toHaveBeenCalled();
    expect(applied.switchMode).not.toHaveBeenCalled();
    expect(applied.setThoughtLevel).not.toHaveBeenCalled();
  });
});
