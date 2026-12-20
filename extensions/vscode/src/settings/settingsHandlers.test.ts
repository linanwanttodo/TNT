import { describe, expect, it, vi } from "vitest";

import {
  createSecretStoreAdapter,
  createSettingsHandlers,
  redactSettingsForWebview,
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
      channel: "gui",
    });
    expect(result.settings).toEqual({
      language: "zh-CN",
      "ui.fontSize": 14,
    });
    expect(broadcast).toHaveBeenCalledWith(result.settings, ["ui.fontSize"]);
  });

  it("updateSettings defaults to the user layer", async () => {
    const service = mockService();
    const handlers = createSettingsHandlers({
      service,
      globalDir: "/home/user/.tnt",
      mergeGuiLocalStoragePrefs: vi.fn(),
    });

    await handlers.updateSettings({ key: "language", value: "en" });

    expect(service.writeValue).toHaveBeenCalledWith("language", "en", {
      layer: "user",
      channel: "gui",
    });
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
    expect(broadcast).toHaveBeenCalledWith({ language: "zh-CN" }, [
      "language",
      "ui.fontSize",
    ]);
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

describe("settingsHandlers audit #15 regressions", () => {
  it("updateSettings rejects prototype pollution and sensitive keys", async () => {
    const service = mockService();
    const handlers = createSettingsHandlers({
      service,
      globalDir: "/home/user/.tnt",
      mergeGuiLocalStoragePrefs: vi.fn(),
    });
    for (const key of [
      "__proto__.polluted",
      "permissions.allow",
      "hooks",
      "env",
      "models",
      "providers.p.apiKey",
      "enabledPlugins",
    ]) {
      await expect(
        handlers.updateSettings({ key, value: ["Bash(*)"] }),
        key,
      ).rejects.toThrow();
    }
    expect(service.writeValue).not.toHaveBeenCalled();
    expect(({} as Record<string, unknown>).polluted).toBeUndefined();
  });

  it("getSettings redacts plaintext keys and env values, keeps refs", async () => {
    const handlers = createSettingsHandlers({
      service: mockService({
        load: () => ({
          settings: {
            models: [
              { name: "a", apiKey: "sk-plain" },
              { name: "b", apiKey: { $env: "B_KEY" } },
              { name: "c", apiKey: { $secret: "c-key" } },
            ],
            providers: { p: { apiKey: "sk-provider" } },
            env: { TOKEN: "env-secret", EMPTY: "" },
            language: "en",
          },
          errors: [],
        }),
      }),
      globalDir: "/home/user/.tnt",
      mergeGuiLocalStoragePrefs: vi.fn(),
    });
    const { settings } = await handlers.getSettings();
    const models = settings.models as { apiKey: unknown }[];
    expect(models[0].apiKey).toBe("********");
    expect(models[1].apiKey).toEqual({ $env: "B_KEY" });
    expect(models[2].apiKey).toEqual({ $secret: "c-key" });
    expect(
      (settings.providers as Record<string, { apiKey: string }>).p.apiKey,
    ).toBe("********");
    expect(settings.env).toEqual({ TOKEN: "********", EMPTY: "" });
    expect(settings.language).toBe("en");
    expect(JSON.stringify(settings)).not.toContain("sk-plain");
    expect(JSON.stringify(settings)).not.toContain("env-secret");
  });

  it("updateSettings rejects GUI writes of defaultMode=bypassPermissions", async () => {
    const service = mockService();
    const handlers = createSettingsHandlers({
      service,
      globalDir: "/home/user/.tnt",
      mergeGuiLocalStoragePrefs: vi.fn(),
    });
    for (const key of ["permissions.defaultMode", "defaultMode"]) {
      await expect(
        handlers.updateSettings({ key, value: "bypassPermissions" }),
        key,
      ).rejects.toThrow(/bypassPermissions/);
      await expect(
        handlers.updateSettings({
          key,
          value: "bypassPermissions",
          layer: "local",
        }),
        `${key} (local)`,
      ).rejects.toThrow(/bypassPermissions/);
    }
    expect(service.writeValue).not.toHaveBeenCalled();
    // Non-bypass modes remain writable from the GUI.
    await handlers.updateSettings({
      key: "permissions.defaultMode",
      value: "plan",
    });
    expect(service.writeValue).toHaveBeenCalledWith(
      "permissions.defaultMode",
      "plan",
      { layer: "user", channel: "gui" },
    );
  });

  it("redaction covers accessToken / X-Api-Key / URL credentials and more", () => {
    const out = redactSettingsForWebview({
      models: [
        {
          name: "a",
          accessToken: "at-plain",
          refresh_token: "rt-plain",
          clientSecret: "cs-plain",
          apiBase: "https://api.example.com/v1?key=sk-url&model=x",
          headers: {
            "X-Api-Key": "hdr-key",
            Authorization: "Bearer hdr-token",
            "X-Custom-Auth": "hdr-custom",
            "Content-Type": "application/json",
          },
        },
        {
          name: "b",
          apiBase: "https://user:hunter2@api.example.com/v1",
          proxy: "https://proxy.example.com/?access_token=at-url&region=us",
          homepage: "https://example.com/docs?page=2",
        },
      ],
      providers: {
        p: {
          openaiApiKey: "sk-compound",
          githubToken: "gh-plain",
          credentials: { value: "nested-plain" },
          note: "Bearer loose-token",
        },
      },
      env: { NESTED: { deep: "env-nested" } },
      // Innocent lookalikes must keep flowing to the GUI.
      author: "someone",
      maxTokens: "4096",
      monkey: "banana",
      language: "en",
    });
    const serialized = JSON.stringify(out);
    for (const secret of [
      "at-plain",
      "rt-plain",
      "cs-plain",
      "sk-url",
      "hdr-key",
      "hdr-token",
      "hdr-custom",
      "hunter2",
      "at-url",
      "sk-compound",
      "gh-plain",
      "nested-plain",
      "loose-token",
      "env-nested",
    ]) {
      expect(serialized, secret).not.toContain(secret);
    }
    const models = out.models as Record<string, unknown>[];
    expect(models[0].accessToken).toBe("********");
    expect(models[0].apiBase).toContain("key=********");
    expect(models[0].apiBase).toContain("model=x");
    expect((models[0].headers as Record<string, string>)["Content-Type"]).toBe(
      "application/json",
    );
    expect(models[1].homepage).toBe("https://example.com/docs?page=2");
    expect(out.author).toBe("someone");
    expect(out.maxTokens).toBe("4096");
    expect(out.monkey).toBe("banana");
  });

  it("redactSettingsForWebview does not mutate the input", () => {
    const input = { models: [{ name: "a", apiKey: "sk" }] };
    const out = redactSettingsForWebview(input);
    expect(input.models[0].apiKey).toBe("sk");
    expect((out.models as { apiKey: string }[])[0].apiKey).toBe("********");
  });
});
