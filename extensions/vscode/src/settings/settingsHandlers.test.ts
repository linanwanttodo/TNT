import { describe, expect, it, vi } from "vitest";

import {
  createSecretStoreAdapter,
  createSettingsHandlers,
  type SettingsServiceLike,
} from "./settingsHandlers";

function mockService(
  overrides: Partial<SettingsServiceLike> = {},
): SettingsServiceLike & {
  writeValue: ReturnType<typeof vi.fn>;
  load: ReturnType<typeof vi.fn>;
} {
  const state: Record<string, unknown> = { language: "zh-CN" };
  return {
    load: vi.fn(() => ({ settings: { ...state }, errors: [] })),
    get: vi.fn(() => ({ ...state })),
    writeValue: vi.fn((key: string, value: unknown) => {
      state[key] = value;
    }),
    watch: vi.fn(() => () => undefined),
    ...overrides,
  } as SettingsServiceLike & {
    writeValue: ReturnType<typeof vi.fn>;
    load: ReturnType<typeof vi.fn>;
  };
}

describe("createSettingsHandlers", () => {
  it("getSettings returns merged settings and omits empty errors", async () => {
    const handlers = createSettingsHandlers({
      service: mockService(),
      globalDir: "/home/user/.tnt",
      mergeGuiLocalStoragePrefs: vi.fn(),
    });

    await expect(handlers.getSettings()).resolves.toEqual({
      settings: { language: "zh-CN" },
      sources: undefined,
      layers: undefined,
    });
  });

  it("getSettings formats structured load errors as strings", async () => {
    const handlers = createSettingsHandlers({
      service: mockService({
        load: () => ({
          settings: {},
          errors: [
            {
              path: "/home/user/.tnt/settings.json",
              key: "ui.fontSize",
              message: "expected number",
            },
            "plain error",
          ],
        }),
      }),
      globalDir: "/home/user/.tnt",
      mergeGuiLocalStoragePrefs: vi.fn(),
    });

    const result = await handlers.getSettings();
    expect(result.errors).toEqual([
      "/home/user/.tnt/settings.json ui.fontSize: expected number",
      "plain error",
    ]);
  });

  it("updateSettings writes with the requested layer, broadcasts, returns mirror", async () => {
    const service = mockService();
    const broadcast = vi.fn();
    const handlers = createSettingsHandlers({
      service,
      globalDir: "/home/user/.tnt",
      mergeGuiLocalStoragePrefs: vi.fn(),
      broadcast,
    });

    const result = await handlers.updateSettings({
      key: "ui.fontSize",
      value: 14,
      layer: "local",
    });

    expect(service.writeValue).toHaveBeenCalledWith("ui.fontSize", 14, {
      layer: "local",
    });
    expect(result.settings).toEqual({
      language: "zh-CN",
      "ui.fontSize": 14,
    });
    expect(broadcast).toHaveBeenCalledWith(
      result.settings,
      ["ui.fontSize"],
      undefined,
      undefined,
    );
  });

  it("updateSettings defaults to the service's default layer", async () => {
    const service = mockService();
    const handlers = createSettingsHandlers({
      service,
      globalDir: "/home/user/.tnt",
      mergeGuiLocalStoragePrefs: vi.fn(),
    });

    await handlers.updateSettings({ key: "language", value: "en" });

    expect(service.writeValue).toHaveBeenCalledWith(
      "language",
      "en",
      undefined,
    );
  });

  it("reportLocalStorage merges, reloads, broadcasts applied keys", async () => {
    const service = mockService();
    const broadcast = vi.fn();
    const mergeGuiLocalStoragePrefs = vi.fn(() => ({
      applied: ["language", "ui.fontSize"],
      ignored: ["agentSettingsPrefs.webSearchTool"],
    }));
    const handlers = createSettingsHandlers({
      service,
      globalDir: "/home/user/.tnt",
      mergeGuiLocalStoragePrefs,
      broadcast,
    });

    const prefs = {
      language: "zh",
      fontSize: 13,
      agentSettingsPrefs: { webSearchTool: true },
    };
    const result = await handlers.reportLocalStorage(prefs);

    expect(mergeGuiLocalStoragePrefs).toHaveBeenCalledWith({
      globalDir: "/home/user/.tnt",
      prefs,
    });
    expect(service.load).toHaveBeenCalled();
    expect(result).toEqual({
      applied: ["language", "ui.fontSize"],
      ignored: ["agentSettingsPrefs.webSearchTool"],
    });
    expect(broadcast).toHaveBeenCalledWith(
      { language: "zh-CN" },
      ["language", "ui.fontSize"],
      undefined,
      undefined,
    );
  });

  it("reportLocalStorage does not broadcast when nothing applied", async () => {
    const broadcast = vi.fn();
    const handlers = createSettingsHandlers({
      service: mockService(),
      globalDir: "/home/user/.tnt",
      mergeGuiLocalStoragePrefs: () => ({ applied: [], ignored: ["language"] }),
      broadcast,
    });

    await handlers.reportLocalStorage({ language: "zh" });

    expect(broadcast).not.toHaveBeenCalled();
  });

  it("handlers await migration readiness and survive its failure", async () => {
    const order: string[] = [];
    const service = mockService({
      load: () => {
        order.push("load");
        return { settings: {}, errors: [] };
      },
    });
    const handlers = createSettingsHandlers({
      service,
      globalDir: "/home/user/.tnt",
      mergeGuiLocalStoragePrefs: vi.fn(),
      ready: (async () => {
        await Promise.resolve();
        order.push("ready-failed");
        throw new Error("migration boom");
      })(),
      log: vi.fn(),
    });

    await expect(handlers.getSettings()).resolves.toEqual({ settings: {} });
    expect(order).toEqual(["ready-failed", "load"]);
  });
});

describe("createSecretStoreAdapter", () => {
  it("prefixes keys with tnt.secret.", async () => {
    const storage = {
      get: vi.fn(async () => "sk-value"),
      store: vi.fn(async () => undefined),
      delete: vi.fn(async () => undefined),
    };
    const adapter = createSecretStoreAdapter(storage);

    await expect(adapter.get("deepseek")).resolves.toBe("sk-value");
    expect(storage.get).toHaveBeenCalledWith("tnt.secret.deepseek");

    await adapter.store("deepseek", "sk-new");
    await adapter.set("openai", "sk-other");
    await adapter.delete("deepseek");
    expect(storage.store).toHaveBeenCalledWith("tnt.secret.deepseek", "sk-new");
    expect(storage.store).toHaveBeenCalledWith("tnt.secret.openai", "sk-other");
    expect(storage.delete).toHaveBeenCalledWith("tnt.secret.deepseek");
  });
});

describe("setSecret + masking", () => {
  it("stores via port and never echoes the value", async () => {
    const setSecret = vi.fn();
    const handlers = createSettingsHandlers({
      service: mockService(),
      globalDir: "/home/user/.tnt",
      mergeGuiLocalStoragePrefs: vi.fn(),
      setSecret,
    });
    const result = await handlers.setSecret({
      name: "deepseek",
      value: "sk-x",
    });
    expect(setSecret).toHaveBeenCalledWith("deepseek", "sk-x");
    expect(result).toEqual({ stored: true });
    expect(JSON.stringify(result)).not.toContain("sk-x");
  });

  it("masks plaintext apiKeys in get payloads", async () => {
    const handlers = createSettingsHandlers({
      service: mockService({
        load: () => ({
          settings: {
            models: [{ name: "m", apiKey: "sk-plain" }],
            providers: { p: { apiKey: { $secret: "p" } } },
          },
          errors: [],
        }),
      }),
      globalDir: "/home/user/.tnt",
      mergeGuiLocalStoragePrefs: vi.fn(),
    });
    const result = await handlers.getSettings();
    expect(JSON.stringify(result)).not.toContain("sk-plain");
    expect((result.settings.models as any[])[0].apiKey).toEqual({
      $plaintext: true,
    });
    expect((result.settings.providers as any).p.apiKey).toEqual({
      $secret: "p",
    });
  });
});
