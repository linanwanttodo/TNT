import fs from "fs";
import os from "os";
import path from "path";

import { describe, expect, it, vi } from "vitest";

import {
  createSecretStoreAdapter,
  createSettingsHandlers,
  createSharedSecretAdapter,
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
      sources: undefined,
      layers: undefined,
    });
  });

  it("getSettings lists models defined only in the CLI config.yaml", async () => {
    const globalDir = fs.mkdtempSync(
      path.join(os.tmpdir(), "tnt-vscode-legacy-models-"),
    );
    fs.writeFileSync(
      path.join(globalDir, "config.yaml"),
      `name: TNT
models:
  - name: DeepSeek Coder
    provider: deepseek
    model: deepseek-flash
`,
    );
    const handlers = createSettingsHandlers({
      service: mockService(),
      globalDir,
      mergeGuiLocalStoragePrefs: vi.fn(),
    });

    const result = await handlers.getSettings();
    expect(
      (result.settings.models as Array<{ name: string }>).map((m) => m.name),
    ).toContain("DeepSeek Coder");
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
    expect(broadcast).toHaveBeenCalledWith(
      result.settings,
      ["ui.fontSize"],
      undefined,
      undefined,
      undefined,
    );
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
    expect(broadcast).toHaveBeenCalledWith(
      { language: "zh-CN" },
      ["language", "ui.fontSize"],
      undefined,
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
    // Plaintext apiKey -> typed marker (no value, not a fake key).
    expect(models[0].apiKey).toEqual({ $plaintext: true });
    expect(models[1].apiKey).toEqual({ $env: "B_KEY" });
    expect(models[2].apiKey).toEqual({ $secret: "c-key" });
    expect(
      (settings.providers as Record<string, { apiKey: unknown }>).p.apiKey,
    ).toEqual({ $plaintext: true });
    expect(settings.env).toEqual({ TOKEN: "********", EMPTY: "" });
    expect(settings.language).toBe("en");
    expect(JSON.stringify(settings)).not.toContain("sk-plain");
    expect(JSON.stringify(settings)).not.toContain("sk-provider");
    expect(JSON.stringify(settings)).not.toContain("env-secret");
  });

  it("redactSettingsForWebview masks env values at any depth", () => {
    const out = redactSettingsForWebview({
      env: { MY_CUSTOM: "custom-secret", NESTED: { leaf: "deep-secret" } },
      mcpServers: { x: { env: { PLAIN_NAME: "nested-secret" } } },
      environment: "not-a-secret-table",
    });
    const serialized = JSON.stringify(out);
    expect(serialized).not.toContain("custom-secret");
    expect(serialized).not.toContain("deep-secret");
    expect(serialized).not.toContain("nested-secret");
    expect(out.environment).toBe("not-a-secret-table");
  });

  it("broadcasts carry load errors so a malformed file is visible in the UI", async () => {
    const broadcast = vi.fn();
    const handlers = createSettingsHandlers({
      service: mockService({
        load: () => ({
          settings: { language: "en" },
          errors: [
            {
              path: "/home/user/.tnt/settings.json",
              message: "invalid JSON: Unexpected token",
            },
          ],
        }),
      }),
      globalDir: "/home/user/.tnt",
      mergeGuiLocalStoragePrefs: vi.fn(),
      broadcast,
    });
    const result = await handlers.updateSettings({
      key: "language",
      value: "en",
    });
    expect(result.errors).toEqual([
      "/home/user/.tnt/settings.json: invalid JSON: Unexpected token",
    ]);
    expect(broadcast).toHaveBeenCalledWith(
      expect.anything(),
      ["language"],
      undefined,
      undefined,
      ["/home/user/.tnt/settings.json: invalid JSON: Unexpected token"],
    );
  });

  it("a refused write to a malformed file propagates the reason", async () => {
    const handlers = createSettingsHandlers({
      service: mockService({
        writeValue: vi.fn(() => {
          throw new Error(
            "Refusing to overwrite malformed settings file: /home/user/.tnt/settings.json",
          );
        }),
      }),
      globalDir: "/home/user/.tnt",
      mergeGuiLocalStoragePrefs: vi.fn(),
    });
    // The webview protocol turns this throw into result.error, which
    // the settings page renders; it must not be swallowed host-side.
    await expect(
      handlers.updateSettings({ key: "language", value: "en" }),
    ).rejects.toThrow("Refusing to overwrite malformed settings file");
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
    expect((out.models as { apiKey: unknown }[])[0].apiKey).toEqual({
      $plaintext: true,
    });
  });
});

describe("dedicated model channels (audit #20)", () => {
  function modelService(overrides: Partial<SettingsServiceLike> = {}) {
    return mockService({
      prepareModelSecret: vi.fn(() => ({
        secretName: "model:a",
        layer: "user" as const,
        alreadySecretRef: false,
      })),
      commitModelSecret: vi.fn(),
      prepareAddModel: vi.fn((model: { name: string }) => ({
        entry: { ...model },
        secretName: `model:${model.name}`,
      })),
      commitAddModel: vi.fn(),
      ...overrides,
    } as Partial<SettingsServiceLike>);
  }

  it("saveModelSecret stores then commits, never echoes the value", async () => {
    const service = modelService();
    const setSecret = vi.fn(async () => undefined);
    const handlers = createSettingsHandlers({
      service,
      globalDir: "/home/user/.tnt",
      mergeGuiLocalStoragePrefs: vi.fn(),
      setSecret,
    });
    const result = await handlers.saveModelSecret({
      modelName: "a",
      value: "sk-value",
    });
    expect(setSecret).toHaveBeenCalledWith("model:a", "sk-value");
    expect(service.commitModelSecret).toHaveBeenCalledWith("a", "model:a");
    expect(result.secretName).toBe("model:a");
    expect(JSON.stringify(result)).not.toContain("sk-value");
  });

  it("saveModelSecret rolls back and reports when commit fails", async () => {
    const service = modelService({
      commitModelSecret: vi.fn(() => {
        throw new Error("disk full");
      }),
    } as Partial<SettingsServiceLike>);
    const deleteSecret = vi.fn(async () => undefined);
    const handlers = createSettingsHandlers({
      service,
      globalDir: "/home/user/.tnt",
      mergeGuiLocalStoragePrefs: vi.fn(),
      setSecret: vi.fn(async () => undefined),
      deleteSecret,
    });
    await expect(
      handlers.saveModelSecret({ modelName: "a", value: "sk-value" }),
    ).rejects.toThrow(/not saved.*disk full.*rolled back/);
    expect(deleteSecret).toHaveBeenCalledWith("model:a");
  });

  it("saveModelSecret validates before storing anything", async () => {
    const service = modelService({
      prepareModelSecret: vi.fn(() => {
        throw new Error("model not found in settings: ghost");
      }),
    } as Partial<SettingsServiceLike>);
    const setSecret = vi.fn(async () => undefined);
    const handlers = createSettingsHandlers({
      service,
      globalDir: "/home/user/.tnt",
      mergeGuiLocalStoragePrefs: vi.fn(),
      setSecret,
    });
    await expect(
      handlers.saveModelSecret({ modelName: "ghost", value: "sk" }),
    ).rejects.toThrow(/not found/);
    expect(setSecret).not.toHaveBeenCalled();
  });

  it("addModel stores secret, commits, rolls back on failure", async () => {
    const service = modelService();
    const setSecret = vi.fn(async () => undefined);
    const handlers = createSettingsHandlers({
      service,
      globalDir: "/home/user/.tnt",
      mergeGuiLocalStoragePrefs: vi.fn(),
      setSecret,
    });
    const result = await handlers.addModel({
      model: { name: "m1", provider: "deepseek", model: "deepseek-chat" },
      apiKey: "sk-new",
    });
    expect(setSecret).toHaveBeenCalledWith("model:m1", "sk-new");
    expect(service.commitAddModel).toHaveBeenCalledWith(
      { name: "m1", provider: "deepseek", model: "deepseek-chat" },
      "model:m1",
    );
    expect(result.modelName).toBe("m1");
    expect(JSON.stringify(result)).not.toContain("sk-new");

    const failing = modelService({
      commitAddModel: vi.fn(() => {
        throw new Error("malformed settings file");
      }),
    } as Partial<SettingsServiceLike>);
    const deleteSecret = vi.fn(async () => undefined);
    const handlers2 = createSettingsHandlers({
      service: failing,
      globalDir: "/home/user/.tnt",
      mergeGuiLocalStoragePrefs: vi.fn(),
      setSecret: vi.fn(async () => undefined),
      deleteSecret,
    });
    await expect(
      handlers2.addModel({
        model: { name: "m2", provider: "p", model: "m" },
        apiKey: "sk-x",
      }),
    ).rejects.toThrow(/not added.*malformed.*rolled back/);
    expect(deleteSecret).toHaveBeenCalledWith("model:m2");
  });

  it("updateSettings rejects env in every layer incl. project", async () => {
    const service = mockService();
    const handlers = createSettingsHandlers({
      service,
      globalDir: "/home/user/.tnt",
      mergeGuiLocalStoragePrefs: vi.fn(),
    });
    for (const layer of ["user", "project", "local"] as const) {
      await expect(
        handlers.updateSettings({
          key: "env",
          value: { TOKEN: "x" },
          layer,
        }),
      ).rejects.toThrow();
      await expect(
        handlers.updateSettings({
          key: "env.TOKEN",
          value: "x",
          layer,
        }),
      ).rejects.toThrow();
    }
    expect(service.writeValue).not.toHaveBeenCalled();
  });
});

describe("createSharedSecretAdapter", () => {
  it("writes only to the shared store and migrates legacy on read", async () => {
    const sharedValues = new Map<string, string>();
    const shared = {
      get: (name: string) => sharedValues.get(name),
      store: vi.fn((name: string, value: string) => {
        sharedValues.set(name, value);
      }),
      delete: vi.fn((name: string) => {
        sharedValues.delete(name);
      }),
    };
    const legacy = {
      get: vi.fn(async (name: string) =>
        name === "model:old" ? "sk-legacy" : undefined,
      ),
      delete: vi.fn(async () => undefined),
    };
    const adapter = createSharedSecretAdapter(shared, legacy);

    // Legacy value resolves and lands in the shared store for the CLI.
    await expect(adapter.get("model:old")).resolves.toBe("sk-legacy");
    expect(sharedValues.get("model:old")).toBe("sk-legacy");
    // Second read is served by the shared store.
    legacy.get.mockClear();
    await expect(adapter.get("model:old")).resolves.toBe("sk-legacy");
    expect(legacy.get).not.toHaveBeenCalled();

    await adapter.store("model:new", "sk-new");
    expect(sharedValues.get("model:new")).toBe("sk-new");

    await adapter.delete("model:old");
    expect(sharedValues.has("model:old")).toBe(false);
    expect(legacy.delete).toHaveBeenCalledWith("model:old");
  });
});

describe("deleteModel handler", () => {
  it("removes the model and its stored secret without echoing it", async () => {
    const deleteSecret = vi.fn(async () => undefined);
    const handlers = createSettingsHandlers({
      service: mockService({
        removeModel: vi.fn(() => ({ secretName: "model:gone" })),
      }),
      globalDir: "/home/user/.tnt",
      mergeGuiLocalStoragePrefs: vi.fn(),
      deleteSecret,
    });
    const result = await handlers.deleteModel({ modelName: "gone" });
    expect(deleteSecret).toHaveBeenCalledWith("model:gone");
    expect(result.modelName).toBe("gone");
    expect(JSON.stringify(result)).not.toContain("sk-");
  });
});
