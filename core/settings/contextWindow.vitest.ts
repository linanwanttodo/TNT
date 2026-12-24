import fs from "fs";
import os from "os";
import path from "path";

import { afterEach, describe, expect, it, vi } from "vitest";

import {
  getGlobalContextWindow,
  setGlobalContextWindow,
} from "../llm/contextWindow.js";

import { executeConfigCommand } from "./configCommand";
import {
  contextWindowValueError,
  MAX_CONTEXT_WINDOW_TOKENS,
  MIN_CONTEXT_WINDOW_TOKENS,
} from "./contextWindow";
import { validateSettingsLayer } from "./schema";
import { SettingsService } from "./service";
import {
  assertSettingsWriteAllowed,
  isGuiWritableSettingsKey,
} from "./writePolicy";

afterEach(() => {
  setGlobalContextWindow(undefined);
});

describe("contextWindowValueError", () => {
  it("accepts integers inside the range", () => {
    expect(contextWindowValueError(200_000)).toBeUndefined();
    expect(contextWindowValueError(MIN_CONTEXT_WINDOW_TOKENS)).toBeUndefined();
    expect(contextWindowValueError(MAX_CONTEXT_WINDOW_TOKENS)).toBeUndefined();
  });

  it("rejects zero, negative, fractional, huge and non-number values", () => {
    for (const value of [0, -1, 1.5, 10_000_001, "200000", null, {}]) {
      const message = contextWindowValueError(value);
      expect(message).toBeTruthy();
      expect(message).toContain("must be an integer between");
    }
  });
});

describe("context.contextWindow settings validation", () => {
  it("keeps a valid window and reports invalid ones", () => {
    const { settings, errors } = validateSettingsLayer(
      { context: { contextWindow: 1_000_000 } },
      "user",
    );
    expect(settings.context?.contextWindow).toBe(1_000_000);
    expect(errors).toEqual([]);

    const bad = validateSettingsLayer(
      {
        context: { contextWindow: 0 },
        models: [
          { name: "m", provider: "openai", model: "x", contextLength: "big" },
        ],
      },
      "user",
    );
    expect(bad.settings.context?.contextWindow).toBeUndefined();
    expect(bad.settings.models?.[0]?.contextLength).toBeUndefined();
    expect(bad.errors).toEqual(
      expect.arrayContaining([
        expect.objectContaining({
          key: "context.contextWindow",
          message: expect.stringContaining("must be an integer between"),
        }),
        expect.objectContaining({
          key: "models[m].contextLength",
          message: expect.stringContaining("must be an integer between"),
        }),
      ]),
    );
  });

  it("is writable from the GUI with a validated range", () => {
    expect(isGuiWritableSettingsKey("context.contextWindow", "user")).toBe(
      true,
    );
    expect(isGuiWritableSettingsKey("context.contextWindow", "project")).toBe(
      true,
    );
    expect(isGuiWritableSettingsKey("context.compactRatio", "user")).toBe(
      false,
    );
    expect(() =>
      assertSettingsWriteAllowed({
        key: "context.contextWindow",
        value: 1_000_000,
        layer: "user",
        channel: "gui",
      }),
    ).not.toThrow();
    expect(() =>
      assertSettingsWriteAllowed({
        key: "context.contextWindow",
        value: 0,
        layer: "user",
        channel: "gui",
      }),
    ).toThrow(/context\.contextWindow must be an integer between/);
  });
});

describe("context window registration and /config", () => {
  it("registers the merged window when settings load", () => {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-context-window-"));
    fs.writeFileSync(
      path.join(dir, "settings.json"),
      JSON.stringify({ context: { contextWindow: 777_777 } }),
    );
    try {
      new SettingsService({ globalDir: dir, cwd: dir }).load();
      expect(getGlobalContextWindow()).toBe(777_777);
    } finally {
      fs.rmSync(dir, { recursive: true, force: true });
    }
  });

  it("lists, sets and validates the field through /config", () => {
    const settings: Record<string, unknown> = {};
    const write = vi.fn((key: string, value: unknown) => {
      settings[key] = value;
    });
    const ports = { load: () => ({ settings }), write };
    const listed = executeConfigCommand(["list"], ports).output!;
    expect(listed).toContain("context.contextWindow");
    const set = executeConfigCommand(
      ["set", "context.contextWindow", "500000"],
      ports,
    ).output!;
    expect(set).toContain("context.contextWindow = 500000");
    expect(write).toHaveBeenCalledWith(
      "context.contextWindow",
      500_000,
      "user",
    );
    const bad = executeConfigCommand(
      ["set", "context.contextWindow", "-5"],
      ports,
    ).output!;
    expect(bad).toContain("must be an integer between");
    expect(write).toHaveBeenCalledTimes(1);
  });
});
